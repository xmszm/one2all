package main

import (
	"context"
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
	pending                 *ui.Signal[online.Grant]
	busy                    *ui.Signal[bool]

	answer     chan bool
	cancel     context.CancelFunc
	generation int
}

func newNetworkUI() *networkUI {
	return &networkUI{preferred: ui.NewSignal(signalDefault{}), check: checkSignal, mode: ui.NewSignal(0), address: ui.NewSignal(""), admin: ui.NewSignal(""), message: ui.NewSignal(""), pending: ui.NewSignal(online.Grant{}), busy: ui.NewSignal(false)}
}
func (n *networkUI) cancelPending() {
	n.generation++
	if n.cancel != nil {
		n.cancel()
		n.cancel = nil
	}
	n.answer = nil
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
	n.pending.Set(online.Grant{})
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
	ctx, cancel := context.WithTimeout(context.Background(), online.Lifetime+15*time.Second)
	n.cancel = cancel
	n.busy.Set(true)
	n.message.Set("正在连接信令服务…")
	a.linkCmd.Set("")
	a.ctx.After(6*time.Second, func() {
		if n.generation == gen && n.busy.Peek() && a.linkCmd.Peek() == "" && n.pending.Peek().Host == "" && n.message.Peek() == "正在连接信令服务…" {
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
	ready := func(cmd string) {
		stage = stageIssued
		post(func() {
			n.message.Set("在电脑执行命令并核对指纹。保持此页打开，邀请最多 10 分钟有效。")
			a.linkCmd.Set(cmd)
		})
	}
	approve := func(wait context.Context, g online.Grant) bool {
		stage = stageReview
		answer := make(chan bool, 1)
		post(func() {
			a.linkCmd.Set("")
			n.pending.Set(g)
			n.answer = answer
			n.message.Set("请核对电脑指纹。批准后长期允许访问终端和文件。可在电脑上用 one2all signal off 撤销。")
		})
		select {
		case <-wait.Done():
			return false
		case decision := <-answer:
			if decision {
				stage = stageApproved
			}
			return decision
		}
	}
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
			// Limit total time to create a ticket, without shortening its lifetime
			// once it is displayed. The callback and the timer race only on cancellation.
			connectTimer := time.AfterFunc(80*time.Second, cancel)
			defer connectTimer.Stop()
			err = withWakeRetry(ctx, func() error {
				var e error
				binding, e = client.InviteV3(ctx, func(cmd string) {
					if connectTimer.Stop() {
						ready(cmd)
					}
				}, approve)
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
			n.pending.Set(online.Grant{})
			n.message.Set("")
			a.linkCmd.Set("")
			if err != nil {
				msg := signalError(err, stage)
				a.linkErr.Set(msg)
				return
			}
			a.query.Set("")
			a.remember(node{Name: grant.Name, HostKey: grant.HostID(), Hub: addr, P2P: true, V3: true})
			a.adding.Set(false)
		})
	}()
}
func (a *app) decideOnline(allow bool) {
	n := a.network
	if n.answer == nil {
		return
	}
	n.answer <- allow
	n.answer = nil
	n.pending.Set(online.Grant{})
	if allow {
		n.message.Set("等待电脑确认…")
		return
	}
	// Let the bounded denial write finish, ignoring its stale callbacks.
	n.generation++
	n.cancel = nil
	n.busy.Set(false)
	n.message.Set("已拒绝，本次邀请已失效。")
}
func (a *app) onlineForm() {
	n := a.network
	ui.Show(func() bool { return !n.busy.Get() }, func() {
		ui.Text("一次配对，无需账号").Style(sectionTitle)
		ui.Text("在电脑上执行邀请命令，核对双方指纹后长期授权。电脑可在后台运行，终端与文件只走直连，不中继。").Style(secondary)
		ui.Text(func() string { return "信令：" + n.address.Get() + " · Cloudflare STUN" }).Style(secondary, s.BreakAll(true))
		ui.PrimaryButton("生成在线邀请").Style(action).Disabled(func() bool { return n.admin.Get() == "" }).OnClick(a.inviteOnline)
	})
	ui.Show(func() bool { return a.linkErr.Get() != "" }, func() {
		ui.Text(a.linkErr).Style(errStyle, s.BreakAll(true))
		ui.Button("打开信令设置").Style(s.Height(48), s.Width(s.Fill)).OnClick(func() { a.adding.Set(false); a.router.Push("/signaling") })
	})
	ui.Show(func() bool { return n.message.Get() != "" }, func() { ui.Text(n.message).Style(secondary) })
	ui.Show(func() bool { return n.pending.Get().Host != "" }, func() {
		ui.Text(func() string { return n.pending.Get().Name }).Style(sectionTitle, s.BreakAll(true))
		ui.Text(func() string { return n.pending.Get().HostID() }).Style(s.Font("monospace"), s.FontSize(14), s.BreakAll(true))
		ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Button("拒绝").Style(s.Height(48), s.Grow(1)).OnClick(func() { a.decideOnline(false) })
			ui.PrimaryButton("批准加入").Style(s.Height(48), s.Grow(1)).OnClick(func() { a.decideOnline(true) })
		})
	}, func() {
		ui.Show(func() bool { return a.linkCmd.Get() != "" }, func() {
			a.commandActions()
			ui.Text("邀请仅限一次，请勿转发。关闭面板即取消等待。").Style(secondary)
		})
		ui.Show(func() bool { return n.admin.Get() != "" && a.linkCmd.Get() != "" }, func() {
			ui.Text("本机指纹").Style(sectionTitle)
			ui.Text(n.admin).Style(s.Font("monospace"), s.FontSize(14), s.BreakAll(true))
		})
	})
}
