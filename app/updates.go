package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"app/modules/apkupdate"
	"app/update"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

type updatePrefs struct {
	Auto, Preview, Accelerate bool
	Skipped                   string
	Last                      int64
}
type updateState struct {
	auto, preview, accelerate *ui.Signal[bool]
	busy, download            *ui.Signal[bool]
	status, path              *ui.Signal[string]
	latest                    *ui.Signal[update.Release]
	progress                  *ui.Signal[float64]
	prefs                     updatePrefs
	cancel                    context.CancelFunc
	check                     func(context.Context, string, bool) (update.Release, error)
	installer                 apkupdate.Installer
}

func newUpdates() *updateState {
	return &updateState{prefs: updatePrefs{Preview: true}, auto: ui.NewSignal(false), preview: ui.NewSignal(true), accelerate: ui.NewSignal(false), busy: ui.NewSignal(false), download: ui.NewSignal(false), status: ui.NewSignal(""), path: ui.NewSignal(""), latest: ui.NewSignal(update.Release{}), progress: ui.NewSignal(0.0), check: update.Check}
}
func (u *updateState) load() {
	u.prefs.Preview = true
	preferences.Get("updates", &u.prefs)
	u.auto.Set(u.prefs.Auto)
	u.preview.Set(u.prefs.Preview)
	u.accelerate.Set(u.prefs.Accelerate)
	if runtime.GOOS == "android" {
		u.installer, _ = apkupdate.NewInstaller()
	}
}
func (a *app) saveUpdates() {
	u := a.updates
	u.prefs.Auto = u.auto.Peek()
	u.prefs.Preview = u.preview.Peek()
	u.prefs.Accelerate = u.accelerate.Peek()
	if a.live && preferences.Set("updates", u.prefs) != nil {
		a.ctx.Toast("更新偏好保存失败")
	}
}
func (u *updateState) stop() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
}
func (u *updateState) reset() {
	u.stop()
	u.latest.Set(update.Release{})
	u.busy.Set(false)
	u.download.Set(false)
	u.status.Set("")
	if path := u.path.Peek(); path != "" {
		os.Remove(path)
	}
	u.path.Set("")
	u.progress.Set(0)
}
func (a *app) setupUpdates() {
	u := a.updates
	if a.live && u.auto.Peek() && time.Since(time.Unix(u.prefs.Last, 0)) >= 24*time.Hour {
		ui.OnCleanup(a.ctx.After(4*time.Second, func() {
			if u.auto.Peek() && !u.busy.Peek() && u.latest.Peek().Tag == "" && time.Since(time.Unix(u.prefs.Last, 0)) >= 24*time.Hour {
				a.checkUpdates(true)
			}
		}))
	}
	ui.Watch(func() updatePrefs {
		return updatePrefs{Auto: u.auto.Get(), Preview: u.preview.Get(), Accelerate: u.accelerate.Get()}
	}, func(v, old updatePrefs) {
		if v.Auto == u.prefs.Auto && v.Preview == u.prefs.Preview && v.Accelerate == u.prefs.Accelerate {
			return
		}
		if v.Preview != u.prefs.Preview {
			u.reset()
			u.prefs.Last = 0
		}
		changed := v.Preview != u.prefs.Preview
		a.saveUpdates()
		if changed && a.live && a.router.Path() == "/updates" {
			a.checkUpdates(false)
		}
	})
	ui.OnCleanup(u.stop)
}
func (a *app) checkUpdates(background bool) {
	u := a.updates
	if u.busy.Peek() {
		return
	}
	u.reset()

	u.busy.Set(true)
	u.status.Set("正在检查更新…")
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	preview := u.preview.Peek()
	check := u.check
	go func() {
		r, err := check(ctx, releaseTag, preview)
		a.ctx.Post(func() {
			if ctx.Err() != nil {
				return
			}
			u.stop()
			u.busy.Set(false)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					u.status.Set("检查更新超时，请检查网络后重试")
				} else {
					u.status.Set(err.Error())
				}
				return
			}
			u.prefs.Last = time.Now().Unix()
			a.saveUpdates()
			if r.Tag == "" {
				if u.preview.Peek() {
					u.status.Set("已是最新版本")
				} else {
					u.status.Set("没有更新的正式版")
				}
				return
			}
			if background && r.Tag == u.prefs.Skipped {
				u.status.Set("已忽略 " + r.Tag)
				return
			}
			u.latest.Set(r)
			u.status.Set("")
			if background {
				a.ctx.Toast("发现新版本 " + r.Tag + "，请到设置查看")
			}
		})
	}()
}
func (a *app) downloadUpdate() {
	u := a.updates
	r := u.latest.Peek()
	if u.installer == nil {
		u.status.Set("此设备无法使用 Android 安装器")
		return
	}
	if r.Tag == "" || u.busy.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	u.busy.Set(true)
	u.download.Set(true)
	u.progress.Set(0)
	u.status.Set("")
	accelerate := u.accelerate.Peek()
	ins := u.installer
	go func() {
		dir, err := ins.Cache()
		var path string
		if err == nil {
			update.Prune(dir, time.Now())
			path, err = update.DownloadVia(ctx, r, dir, accelerate, func(f float64) {
				a.ctx.Post(func() {
					if ctx.Err() == nil {
						u.progress.Set(f)
					}
				})
			})
		}
		if err == nil && ctx.Err() == nil {
			if ins.Verify(path, r.Tag) != nil {
				os.Remove(path)
				err = errors.New("APK 包名、版本或签名不匹配，已拒绝安装")
			}
		}
		a.ctx.Post(func() {
			if ctx.Err() != nil {
				if path != "" {
					os.Remove(path)
				}
				return
			}
			u.stop()
			u.busy.Set(false)
			u.download.Set(false)
			if err != nil {
				msg := err.Error()
				var pe *os.PathError
				if errors.As(err, &pe) {
					msg = "无法保存 APK，请检查存储空间"
				}
				u.status.Set(msg)
				return
			}
			u.path.Set(path)
			u.status.Set("已校验 SHA-256、包名、版本和签名。安装前请保存工作。")
		})
	}()
}
func (a *app) presentUpdate() {
	u := a.updates
	if u.installer == nil || u.path.Peek() == "" {
		return
	}
	opened, err := u.installer.Present(u.path.Peek())
	switch {
	case err != nil:
		os.Remove(u.path.Peek())
		u.path.Set("")
		u.status.Set("未能打开系统安装器，请重新下载并检查系统设置")
	case !opened:
		u.status.Set("如需继续，请在系统里允许此应用安装 APK，返回后再点「安装更新」。")
	default:
		u.status.Set("请在 Android 安装界面确认。取消后可再次安装。")
	}
}
func releaseSummary(body string) string {
	// Only render the release notes, never the download links, artifacts or footer.
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var notes []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "**[") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "---") {
			break
		}
		if strings.HasPrefix(line, "- ") {
			line = "•  " + line[2:]
		}
		notes = append(notes, strings.ReplaceAll(line, "`", ""))
	}
	return strings.Join(notes, "\n")
}
func (a *app) updatePage() {
	u := a.updates
	ui.Column().Style(fill).Children(func() {
		ui.Row().Style(s.Padding(4, 8), s.Gap(8)).Children(func() { iconButton("返回设置", backIcon, a.router.Back); ui.Text("版本更新").Style(title) })
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Column().Style(section).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						brandMark()
						ui.Text("one2all").Style(sectionTitle)
						ui.Text("当前版本 " + releaseTag).Style(secondary)
					})

				})
				ui.Show(func() bool { return u.latest.Get().Tag != "" }, func() {
					ui.Column().Style(section).Children(func() {
						ui.Text(func() string {
							r := u.latest.Get()
							label := "新版本 " + r.Tag
							if r.Preview {
								label += " 预览版"
							}
							return fmt.Sprintf("%s · %.1f MB", label, float64(r.Size)/(1<<20))
						}).Style(sectionTitle)
						ui.Text(func() string { return releaseSummary(u.latest.Get().Notes) }).Style(s.FontSize(15), s.BreakAll(true))
					})
				})
				ui.Column().Style(group).Children(func() {
					mobile.ListRow(mobile.RowOptions{Title: "启动时检查更新", Subtitle: "每天最多一次，不自动下载", Trailing: func() { mobile.Switch(u.auto, "启动时检查更新") }}).OnClick(func() { u.auto.Set(!u.auto.Peek()) })
					mobile.ListRow(mobile.RowOptions{Title: "下载加速", Subtitle: "优先使用第三方 gh-proxy.com", Trailing: func() { mobile.Switch(u.accelerate, "下载加速") }}).OnClick(func() { u.accelerate.Set(!u.accelerate.Peek()) })
					mobile.ListRow(mobile.RowOptions{Title: "接收预览版", Subtitle: "关闭后只检查正式版", Trailing: func() { mobile.Switch(u.preview, "接收预览版") }}).OnClick(func() { u.preview.Set(!u.preview.Peek()) })
				})

			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 18), s.Gap(8), s.Background(paper), s.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return u.status.Get() != "" }, func() { ui.Text(u.status).Style(secondary, s.BreakAll(true), s.MaxLines(4)) })
			ui.Show(u.busy, func() {
				ui.Show(u.download, func() {
					ui.Text(func() string {
						if u.progress.Get() >= 1 {
							return "正在验证安装包…"
						}
						return fmt.Sprintf("下载中 · %.0f%%", 100*u.progress.Get())
					}).Style(secondary)
					ui.ProgressBar(u.progress).Label("下载进度").Style(s.Height(5), s.Width(s.Fill))
				}, func() { ui.Spinner() })
				ui.Button("取消").Style(s.Width(s.Fill), s.Height(48)).OnClick(func() { u.stop(); u.busy.Set(false); u.download.Set(false); u.status.Set("已取消") })
			}, func() {
				ui.Show(func() bool { return u.latest.Get().Tag != "" }, func() {
					ui.Show(func() bool { return u.path.Get() != "" }, func() {
						ui.PrimaryButton("安装更新").Style(action).OnClick(a.presentUpdate)
					}, func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							ui.Button("忽略此版").Style(s.Height(48)).OnClick(func() {
								u.prefs.Skipped = u.latest.Peek().Tag
								a.saveUpdates()
								u.reset()
								u.status.Set("已忽略 " + u.prefs.Skipped)
							})
							ui.PrimaryButton("下载更新").Style(s.Grow(1), s.Height(48)).OnClick(a.downloadUpdate)
						})
					})
				}, func() { ui.PrimaryButton("检查更新").Style(action).OnClick(func() { a.checkUpdates(false) }) })
			})
		})
	})
}
