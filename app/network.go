package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

type networkUI struct {
	preferred *ui.Signal[signalDefault]

	check                   func(context.Context, string) error
	mode                    *ui.Signal[int]
	address, admin, message *ui.Signal[string]
	wake                    chan struct{}
	busy                    *ui.Signal[bool]

	cancel     context.CancelFunc
	generation int
}

func newNetworkUI() *networkUI {
	return &networkUI{preferred: ui.NewSignal(signalDefault{}), check: checkSignal, mode: ui.NewSignal(0), address: ui.NewSignal(""), admin: ui.NewSignal(""), message: ui.NewSignal(""), busy: ui.NewSignal(false)}
}
func (n *networkUI) cancelPending() {
	n.generation++
	if n.cancel != nil {
		n.cancel()
		n.cancel = nil
	}
	n.wake = nil
}
func (a *app) switchNetwork(mode int) {
	n := a.network

	n.cancelPending()
	a.stopLink()
	a.gen++
	a.manual.Set(false)
	a.linkCmd.Set("")
	a.linkErr.Set("")
	a.copied.Set(-1)
	n.busy.Set(false)
	n.message.Set("")

	if mode == 0 {
		a.startLink()
		return
	}
	n.address.Set(n.preferred.Peek().endpoint())
	n.admin.Set("")
	gen := n.generation
	if !a.live {
		return
	}
	go func() {
		key, err := clientSigner()
		a.ctx.Post(func() {
			if n.generation != gen || !a.adding.Peek() || n.mode.Peek() != mode {
				return
			}
			if err != nil {
				a.linkErr.Set(err.Error())
				return
			}
			n.admin.Set(ssh.FingerprintSHA256(key.PublicKey()))
		})
	}()
}
func (a *app) inviteOnline() {
	n := a.network
	mode := n.mode.Peek()
	addr, err := online.URL(n.address.Peek())
	if err != nil {
		a.linkErr.Set(err.Error())
		return
	}
	n.cancelPending()
	gen := n.generation
	ctx, cancel := context.WithTimeout(context.Background(), online.ShortLifetime+80*time.Second)
	n.cancel = cancel
	n.busy.Set(true)
	n.message.Set("正在连接信令服务…")
	a.linkCmd.Set("")
	a.ctx.After(6*time.Second, func() {
		if n.generation == gen && n.busy.Peek() && a.linkCmd.Peek() == "" && n.message.Peek() == "正在连接信令服务…" {
			n.message.Set("仍在连接，服务可能正在唤醒。首次启动可能需要约一分钟。")
		}
	})
	a.linkErr.Set("")
	a.copied.Set(-1)
	expected := n.admin.Peek()
	post := func(fn func()) {
		a.ctx.Post(func() {
			if n.generation == gen && a.adding.Peek() && n.mode.Peek() == mode {
				fn()
			}
		})
	}
	stage := stageConnect
	wake := make(chan struct{}, 1)
	n.wake = wake
	var until string
	waiting := func() { n.message.Set("短码有效至 " + until + "。") }
	go func() {
		defer cancel()
		var grant online.Grant
		key, err := clientSigner()
		if err != nil || ssh.FingerprintSHA256(key.PublicKey()) != expected {
			err = errPhoneKey
		}
		if err == nil {
			var binding online.Binding
			client := online.Client{Hub: addr, Key: key}
			// Bound cold-start time separately; the invitation keeps its original deadline.
			connectTimer := time.AfterFunc(80*time.Second, cancel)
			defer connectTimer.Stop()
			err = withWakeRetry(ctx, func() error {
				var e error
				binding, e = client.InviteShort(ctx, online.InviteEvents{
					Wake: wake,
					Ready: func(code online.ShortCode, expires time.Time) {
						if !connectTimer.Stop() {
							return
						}
						stage = stageIssued
						post(func() {
							until = expires.Local().Format("15:04:05")
							a.linkCmd.Set("one2all pair " + code.Token())
							waiting()
						})
					},
					Restoring: func(retry bool) {
						post(func() {
							if retry {
								n.message.Set("正在恢复原邀请，无需重新复制。请稍候…")
							} else {
								waiting()
							}
						})
					},
					Claimed: func() {
						stage = stageReview
						post(func() {
							a.linkCmd.Set("")
							n.message.Set("正在配对。若电脑提示确认，请核对下方手机指纹。")
						})
					},
					Approved: func() { stage = stageApproved; post(func() { n.message.Set("正在等待电脑保存授权…") }) },
				})
				return e
			}, func() bool { return stage == stageConnect }, func() { post(func() { n.message.Set("信令服务可能正在启动，正在重试…") }) })
			if stage == stageConnect && ctx.Err() != nil {
				err = context.DeadlineExceeded
			}
			if err == nil {
				grant = binding.Grant
				if err = storeBinding(binding); err != nil {
					err = errStoreBinding
				}
			}
		}
		post(func() {
			n.cancelPending()
			n.busy.Set(false)

			n.message.Set("")
			a.linkCmd.Set("")
			if err != nil {
				msg := signalError(err, stage)
				a.linkErr.Set(msg)
				return
			}
			a.query.Set("")
			// A fresh binding can replace a previously rejected authorization
			// without changing its fingerprint or endpoint. Restart that monitor.
			if m := a.monitors[grant.HostID()]; m != nil {
				m.stop()
			}
			a.remember(node{Name: grant.Name, HostKey: grant.HostID(), Hub: addr, P2P: true, V3: true})
			a.adding.Set(false)
		})
	}()
}
func (n *networkUI) resume() {
	if n.wake != nil {
		select {
		case n.wake <- struct{}{}:
		default:
		}
	}
}
func (a *app) onlineForm() {
	n := a.network
	ui.Show(func() bool { return !n.busy.Get() }, func() {
		ui.Text("一次配对，无需账号").Style(sectionTitle)
		ui.Text("仅在自己的电脑上配对。授权后手机可访问终端和文件，电脑默认后台运行并登录自启。同一局域网优先直连，跨网不中继。").Style(secondary)
		ui.Text(func() string { return "信令：" + n.address.Get() + " · Cloudflare STUN" }).Style(secondary, s.BreakAll(true))
		ui.PrimaryButton("生成在线邀请").Style(action).Disabled(func() bool { return n.admin.Get() == "" }).OnClick(a.inviteOnline)
	})
	ui.Show(func() bool { return a.linkErr.Get() != "" }, func() {
		ui.Text(a.linkErr).Style(errStyle, s.BreakAll(true))
		ui.Button("打开信令设置").Style(s.Height(48), s.Width(s.Fill)).OnClick(func() { a.adding.Set(false); a.router.Push("/signaling") })
	})
	ui.Show(func() bool { return n.message.Get() != "" }, func() { ui.Text(n.message).Style(secondary) })
	ui.Show(func() bool { return a.linkCmd.Get() != "" }, func() {
		ui.Show(func() bool { return n.address.Get() == online.DefaultHub }, func() {
			ui.Text(func() string { return "one2all " + strings.TrimPrefix(a.linkCmd.Get(), "one2all pair ") }).Style(s.Font("monospace"), s.FontSize(28), s.FontWeight(s.Semibold))
			ui.Text("已安装的电脑直接执行上方命令，核对手机指纹后确认。").Style(secondary)
		})
		a.commandActions()
		ui.Text("可切换应用。勿转发，关闭面板即取消。").Style(secondary)
	})
	ui.Show(func() bool { return n.admin.Get() != "" && n.busy.Get() }, func() {
		ui.Text("手机指纹").Style(sectionTitle)
		ui.Text(n.admin).Style(s.Font("monospace"), s.FontSize(14), s.BreakAll(true))
	})
}
