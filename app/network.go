package main

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

type networkUI struct {
	mqtt                    brokerForm
	preferred               *ui.Signal[signalDefault]
	savedBroker             [2]string
	check                   func(context.Context, signalDefault, string) (online.Broker, error)
	mode                    *ui.Signal[int]
	address, admin, message *ui.Signal[string]
	pending                 *ui.Signal[online.Grant]
	busy                    *ui.Signal[bool]
	saved                   string
	answer                  chan bool
	cancel                  context.CancelFunc
	generation              int
}

func newNetworkUI() *networkUI {
	return &networkUI{mqtt: newBrokerForm(), preferred: ui.NewSignal(signalDefault{}), check: checkSignal, mode: ui.NewSignal(0), address: ui.NewSignal(""), admin: ui.NewSignal(""), message: ui.NewSignal(""), pending: ui.NewSignal(online.Grant{}), busy: ui.NewSignal(false)}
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
	n.mqtt.password.Set("")
	n.cancelPending()
	a.stopLink()
	a.gen++
	a.manual.Set(false)
	a.linkCmd.Set("")
	a.linkErr.Set("")
	a.copied.Set(false)
	n.busy.Set(false)
	n.message.Set("")
	n.pending.Set(online.Grant{})
	if mode == 0 {
		a.startLink()
		return
	}
	n.prefill(mode)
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
	var broker online.Broker
	addr, err := online.URL(n.address.Peek())
	if mode == 2 {
		broker, err = mqttConfig(n.mqtt.address.Peek(), n.mqtt.user.Peek(), n.mqtt.password.Peek())
		addr = "mqtts://" + broker.Address
	}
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
	a.linkErr.Set("")
	a.copied.Set(false)
	expected := n.admin.Peek()
	post := func(fn func()) {
		a.ctx.Post(func() {
			if n.generation == gen && a.adding.Peek() && n.mode.Peek() == mode {
				fn()
			}
		})
	}
	ready := func(cmd string) {
		post(func() {
			if mode == 2 {
				n.mqtt.password.Set("")
				n.mqtt.address.Set(broker.Address)
				n.mqtt.user.Set(broker.User)
				if !n.preferred.Peek().Custom {
					n.savedBroker = [2]string{broker.Address, broker.User}
					if e := preferences.Set("mqttProfile", n.savedBroker); e != nil {
						a.ctx.Toast("未能保存 MQTT 地址")
					}
				}
				n.message.Set("电脑端使用另一组 MQTT 凭据。请核对指纹后输入 yes，邀请 10 分钟内有效。")
				a.linkCmd.Set(cmd)
				return
			}
			if !n.preferred.Peek().Custom {
				n.saved = addr
				if err := preferences.Set("networkHub", addr); err != nil {
					a.ctx.Toast("未能保存 Hub 地址")
				}
			}
			n.message.Set("请在电脑上执行命令，核对手机指纹后输入 yes。邀请 10 分钟内有效，请保持此页打开。")
			a.linkCmd.Set(cmd)
		})
	}
	approve := func(wait context.Context, g online.Grant) bool {
		answer := make(chan bool, 1)
		post(func() {
			a.linkCmd.Set("")
			n.pending.Set(g)
			n.answer = answer
			if mode == 2 {
				n.message.Set("请核对电脑指纹。批准后长期允许访问终端和文件。可在电脑上用 one2all mqtt off 撤销。")
			} else {
				n.message.Set("请核对电脑窗口中的主机指纹。批准后，这部手机可访问终端和文件。")
			}
		})
		select {
		case <-wait.Done():
			return false
		case decision := <-answer:
			return decision
		}
	}
	go func() {
		defer cancel()
		var grant online.Grant
		key, err := clientSigner()
		if err == nil && ssh.FingerprintSHA256(key.PublicKey()) != expected {
			err = errors.New("手机身份已更改，请重新打开添加页")
		}
		if err == nil && mode == 2 {
			var binding online.Binding
			ctxInvite, end := context.WithCancel(ctx)
			defer end()
			var saveErr error
			binding, err = (online.MQTT{Broker: broker, Key: key}).Invite(ctxInvite, func(cmd string) {
				if saveErr = mygo.Secrets.Set(mqttAccount(broker.Address, broker.User), []byte(broker.Password)); saveErr != nil {
					end()
					return
				}
				ready(cmd)
			}, approve)
			if saveErr != nil {
				err = errors.New("系统密钥库无法保存 MQTT 密码")
			}
			if err == nil {
				grant = binding.Grant
				err = storePeer(broker, binding)
			}
		} else if err == nil {
			grant, err = (online.Client{Hub: addr, Key: key}).Invite(ctx, ready, approve)
		}
		post(func() {
			n.cancelPending()
			n.busy.Set(false)
			n.pending.Set(online.Grant{})
			n.message.Set("")
			a.linkCmd.Set("")
			if err != nil {
				msg := err.Error()
				if errors.Is(err, context.DeadlineExceeded) {
					msg = "邀请已过期，请重新生成"
				}
				a.linkErr.Set(msg)
				return
			}
			a.query.Set("")
			a.remember(node{Name: grant.Name, HostKey: grant.HostID(), Hub: addr, P2P: true})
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
	if n.mode.Peek() == 2 {
		n.generation++
		n.cancel = nil
	} else {
		n.cancelPending()
	}
	n.busy.Set(false)
	n.message.Set("已拒绝，本次邀请已失效。")
}
func (a *app) onlineForm() {
	n := a.network
	ui.Show(func() bool { return !n.busy.Get() }, func() {
		ui.Show(func() bool { return n.mode.Get() == 2 }, n.invitationFields, func() {
			ui.Text("Hub 只交换连接信息。优先使用已配对的局域网地址，跨网只走 P2P，不中继。").Style(secondary)
			ui.TextInput(n.address).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("https://hub.example.com").Label("Hub 地址").Style(s.Width(s.Fill), s.Height(48))
			ui.Text("双方会通过 Hub 交换网络地址，使用 Cloudflare STUN。请保持电脑共享窗口打开。").Style(secondary)
		})
		ui.PrimaryButton("生成在线邀请").Style(action).Disabled(func() bool { return n.admin.Get() == "" }).OnClick(a.inviteOnline)
	})
	ui.Show(func() bool { return a.linkErr.Get() != "" }, func() { ui.Text(a.linkErr).Style(errStyle, s.BreakAll(true)) })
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
			a.platformPicker()
			ui.PrimaryButton(func() string {
				if a.copied.Get() {
					return "再次复制邀请命令"
				}
				return "复制邀请命令"
			}).Style(action).OnClick(a.copyCmd)
			a.shortCommand()
			ui.Text("邀请仅限一次，请勿转发。关闭面板即取消等待。").Style(secondary)
		})
		ui.Show(func() bool { return n.admin.Get() != "" && (n.mode.Get() != 2 || a.linkCmd.Get() != "") }, func() {
			ui.Text("管理员手机指纹").Style(sectionTitle)
			ui.Text(n.admin).Style(s.Font("monospace"), s.FontSize(14), s.BreakAll(true))
			ui.Button("复制手机指纹").Style(s.Height(48)).OnClick(func() { a.ctx.Clipboard().SetText(n.admin.Peek()); a.ctx.Toast("已复制手机指纹") })
		})
	})
}
