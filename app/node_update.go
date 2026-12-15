package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"one2all/core/status"
	"one2all/core/version"
)

// Fixed management operations only. No shell fallback, download URL, user
// command or installer argument is accepted from the remote metadata.
func desktopUpdate(ctx context.Context, n node, tag string) (version.Upgrade, error) {
	var result version.Upgrade
	if !n.V3 || n.HostKey == "" || tag != "" && version.Number(tag) <= 0 {
		return result, errors.New("unsupported")
	}
	key, e := clientSigner()
	if e != nil {
		return result, e
	}
	cl, _, release, e := connections.acquire(ctx, n, "", key)
	if e != nil {
		return result, e
	}
	defer release()
	sess, closeSession, e := sessionWithContext(ctx, cl)
	if e != nil {
		return result, e
	}
	defer closeSession()
	out, e := sess.StdoutPipe()
	if e != nil {
		return result, e
	}
	cmd := "one2all upgrade check"
	if tag != "" {
		cmd = "one2all upgrade apply " + tag
	}
	if e = sess.Start(cmd); e != nil {
		return result, e
	}
	b, e := io.ReadAll(io.LimitReader(out, 1025))
	if e != nil || len(b) > 1024 || json.Unmarshal(b, &result) != nil || sess.Wait() != nil {
		return version.Upgrade{}, errors.New("invalid reply")
	}
	return result, nil
}

func updateResult(r version.Upgrade) string {
	switch r.Result {
	case "current":
		return "电脑端已是最新版本"
	case "tasks":
		return "电脑有未完成的命令或传输，请等待任务结束后重试。"
	case "busy":
		return "电脑正在处理另一次更新，请稍后重试。"
	case "metadata":
		return "电脑无法获取更新信息，请检查电脑网络。"
	case "changed":
		return "可用版本已变化，请重新检查。"
	case "integrity":
		return "安装包校验失败，已拒绝更新。"
	case "unsupported":
		return "请确认这是管理员手机，且电脑已通过 one2all start 启动。"
	case "install":
		return "下载或安装未完成。请检查电脑网络、磁盘空间和安装目录。"
	}
	return "未能确认更新结果，请检查电脑端运行版本。"
}

func runningVersion(st *status.Status) string {
	if st == nil || version.Number(st.Version) < 0 {
		return ""
	}
	return st.Version
}
func desktopVersions(m *monitor, run func(context.Context, node, string) (version.Upgrade, error)) {
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	busy, confirm := ui.NewSignal(false), ui.NewSignal(false)
	message, target, pending := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	current := func() string { return runningVersion(m.status.Get()) }
	available := func() bool {
		st := m.status.Get()
		return m.online.Get() && st != nil && st.ManagedUpdate && m.node().V3 && current() != ""
	}
	ui.Watch(current, func(now, _ string) {
		target.Set("")
		confirm.Set(false)
		message.Set("")
		if now != "" && now == pending.Peek() {
			message.Set("已升级至 " + now)
			pending.Set("")
		}
	})
	start := func(tag string) {
		st := m.status.Peek()
		from := runningVersion(st)
		n := m.node()
		if busy.Peek() || !m.online.Peek() || from == "" || !st.ManagedUpdate || !n.V3 || tag != "" && (tag != target.Peek() || version.Number(tag) <= version.Number(from)) {
			return
		}
		if tag != "" && !st.PersistentHost && len(st.Sessions) > 0 {
			message.Set("这台电脑尚未启用独立会话。首次迁移前请保存工作并退出终端，断开连接不会结束会话。")
			return
		}
		target.Set("")
		busy.Set(true)
		pending.Set(tag)
		limit := 40 * time.Second
		message.Set("正在检查电脑端更新…")
		if tag != "" {
			limit = 13 * time.Minute
			message.Set("电脑正在下载并校验 " + tag + "，完成后会自动重启节点。")
		}
		go func() {
			request, stop := context.WithTimeout(ctx, limit)
			defer stop()
			res, e := run(request, n, tag)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if m.node().id() != n.id() || m.node().Hub != n.Hub || runningVersion(m.status.Peek()) != from {
					return
				}
				if e != nil || res.Running != from {
					message.Set(updateResult(version.Upgrade{}))
					return
				}
				if tag != "" && res.Result == "restarting" && res.Target == tag {
					message.Set("电脑节点正在重启，等待确认运行版本…")
					c.After(90*time.Second, func() {
						if ctx.Err() == nil && pending.Peek() == tag && runningVersion(m.status.Peek()) != tag {
							message.Set("尚未确认新版本，请检查电脑端运行状态。")
						}
					})
					return
				}
				pending.Set("")
				if tag == "" && res.Result == "available" && version.Number(res.Target) > version.Number(from) {
					target.Set(res.Target)
					message.Set("可升级至 " + res.Target + "（含预览版）")
					return
				}
				message.Set(updateResult(res))
			})
		}()
	}
	ui.Column().Style(section).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("电脑端 one2all").Style(sectionTitle)
				ui.Text(func() string {
					v := current()
					if v == "" {
						return "未报告版本"
					}
					if !m.online.Get() {
						return "上次在线 " + v
					}
					return "运行中 " + v
				}).Style(secondary)
			})
			ui.Show(available, func() {
				ui.Button(func() string {
					if busy.Get() {
						return "请稍候"
					}
					if target.Get() != "" {
						return "升级电脑端"
					}
					return "检查更新"
				}).Style(s.Height(48)).Disabled(busy).OnClick(func() {
					if target.Peek() == "" {
						start("")
					} else {
						confirm.Set(true)
					}
				})
			})
		})
		ui.Show(func() bool {
			st := m.status.Get()
			return m.online.Get() && st != nil && st.PersistentHost && st.ManagedUpdate && message.Get() == ""
		}, func() { ui.Text("升级时保留终端会话").Style(secondary) })
		ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(secondary, s.BreakAll(true)) })
		ui.Show(func() bool { return m.online.Get() && !available() }, func() {
			ui.Text(func() string {
				if version.Number(current()) < version.Number("v0.8.5") {
					return "旧版暂不支持手机升级。请在电脑上保存工作，停止节点后执行 one2all update，再启动新版。"
				}
				return "手机升级需使用管理员授权，并在电脑运行 one2all start。"
			}).Style(secondary, s.BreakAll(true))
		})
	})
	ui.AlertDialog(confirm, "升级电脑端？", func() string {
		note := "当前版本不支持保留终端，升级前请保存并退出会话。"
		if st := m.status.Get(); st != nil && st.PersistentHost {
			note = "终端里的程序会继续运行。连接会短暂中断，文件传输或临时命令运行时不会升级。"
		}
		return m.name + " · " + current() + " → " + target.Get() + "（含预览版）\n" + note + "\n电脑验证安装包后会切换版本并同步原有登录启动项。"
	}, ui.AlertButton{Label: "取消"}, ui.AlertButton{Label: "确认升级", OnClick: func() {
		if tag := target.Peek(); tag != "" {
			start(tag)
		}
	}})
}
