package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"app/update"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

type updatePrefs struct {
	Auto, Preview bool
	Skipped       string
	Last          int64
}
type updateState struct {
	auto, preview *ui.Signal[bool]
	busy          *ui.Signal[bool]
	status        *ui.Signal[string]
	latest        *ui.Signal[update.Release]
	prefs         updatePrefs
	cancel        context.CancelFunc
	check         func(context.Context, string, bool) (update.Release, error)
}

func newUpdates() *updateState {
	return &updateState{
		prefs: updatePrefs{Preview: true}, auto: ui.NewSignal(false), preview: ui.NewSignal(true),
		busy: ui.NewSignal(false), status: ui.NewSignal(""), latest: ui.NewSignal(update.Release{}), check: update.Check,
	}
}
func (u *updateState) load() {
	u.prefs.Preview = true
	preferences.Get("updates", &u.prefs)
	u.auto.Set(u.prefs.Auto)
	u.preview.Set(u.prefs.Preview)
}
func (a *app) saveUpdates() {
	u := a.updates
	u.prefs.Auto = u.auto.Peek()
	u.prefs.Preview = u.preview.Peek()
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
	u.status.Set("")
}
func (a *app) setupUpdates() {
	u := a.updates
	if a.live && u.auto.Peek() && time.Since(time.Unix(u.prefs.Last, 0)) >= 24*time.Hour {
		ui.OnCleanup(a.ctx.After(4*time.Second, func() {
			if u.auto.Peek() && !u.busy.Peek() && time.Since(time.Unix(u.prefs.Last, 0)) >= 24*time.Hour {
				a.checkUpdates(true)
			}
		}))
	}
	ui.Watch(func() updatePrefs { return updatePrefs{Auto: u.auto.Get(), Preview: u.preview.Get()} }, func(v, old updatePrefs) {
		if v.Auto == u.prefs.Auto && v.Preview == u.prefs.Preview {
			return
		}
		if v.Preview != u.prefs.Preview {
			u.reset()
			u.prefs.Last = 0
		}
		a.saveUpdates()
	})
	ui.OnCleanup(u.stop)
}
func (a *app) checkUpdates(background bool) {
	u := a.updates
	if u.busy.Peek() {
		return
	}
	u.reset()
	if background {
		u.prefs.Last = time.Now().Unix()
		a.saveUpdates()
	}
	u.busy.Set(true)
	u.status.Set("正在检查 GitHub…")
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
				u.status.Set(err.Error())
				return
			}
			u.prefs.Last = time.Now().Unix()
			a.saveUpdates()
			if r.Tag == "" {
				u.status.Set("没有发现可用的新版本")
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
func releaseSummary(body string) string {
	// First-party release notes start after the Markdown links; render plain text only.
	if strings.HasPrefix(body, "**[下载 Android") {
		if _, notes, ok := strings.Cut(body, "\n\n"); ok {
			body = notes
		}
	}
	return strings.TrimSpace(body)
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
					ui.Text("本次更新").Style(sectionTitle)
					for _, note := range strings.Split(releaseNotes, "\n") {
						ui.Text("•  " + strings.TrimPrefix(note, "- ")).Style(s.FontSize(14))
					}
				})
				ui.Column().Style(group).Children(func() {
					mobile.ListRow(mobile.RowOptions{Title: "启动时检查更新", Subtitle: "每天最多一次，仅查询 GitHub", Trailing: func() { mobile.Switch(u.auto, "启动时检查更新") }}).OnClick(func() { u.auto.Set(!u.auto.Peek()) })
					mobile.ListRow(mobile.RowOptions{Title: "接收预览版", Subtitle: "关闭后只检查正式版", Trailing: func() { mobile.Switch(u.preview, "接收预览版") }}).OnClick(func() { u.preview.Set(!u.preview.Peek()) })
				})
				ui.Button("GitHub 发布记录").Style(s.Height(48), s.Width(s.Fill)).OnClick(func() { a.ctx.OpenURL(update.Releases) })
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 18), s.Gap(8), s.Background(paper), s.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return u.status.Get() != "" }, func() { ui.Text(u.status).Style(secondary, s.BreakAll(true), s.MaxLines(4)) })
			ui.Show(u.busy, func() {
				ui.Spinner()
				ui.Button("取消").Style(s.Width(s.Fill), s.Height(48)).OnClick(func() { u.stop(); u.busy.Set(false); u.status.Set("已取消") })
			}, func() {
				ui.Show(func() bool { return u.latest.Get().Tag != "" }, func() {
					ui.Row().Style(s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							r := u.latest.Get()
							label := r.Tag
							if r.Preview {
								label += " 预览版"
							}
							return fmt.Sprintf("%s · %.1f MB", label, float64(r.Size)/(1<<20))
						}).Style(sectionTitle, s.Grow(1))
						ui.Button("忽略此版").Style(s.Height(44)).OnClick(func() {
							u.prefs.Skipped = u.latest.Peek().Tag
							a.saveUpdates()
							u.reset()
							u.status.Set("已忽略 " + u.prefs.Skipped)
						})
					})
					ui.Show(func() bool { return u.latest.Get().Notes != "" }, func() {
						ui.ScrollView().Style(s.MaxHeight(108)).Children(func() {
							ui.Text(func() string { return releaseSummary(u.latest.Get().Notes) }).Style(secondary, s.BreakAll(true))
						})
					})
					ui.PrimaryButton("查看 GitHub 发布页").Style(action).OnClick(func() {
						if url := u.latest.Peek().Page(); url != "" {
							a.ctx.OpenURL(url)
						}
					})
				}, func() { ui.PrimaryButton("检查更新").Style(action).OnClick(func() { a.checkUpdates(false) }) })
			})
		})
	})
}
