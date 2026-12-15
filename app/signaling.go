package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

// The invitation default is separate from every already paired device.
type signalDefault struct {
	Custom  bool
	Address string
}

var errMissingBinding = fmt.Errorf("%w：本机配对记录不可用", online.ErrDenied)
var errStoreBinding = errors.New("手机未能保存授权，请先在电脑上检查 one2all signal status")

const signalPref = "signalDefaultV3"

func (d signalDefault) endpoint() string {
	if d.Custom {
		return d.Address
	}
	return online.DefaultHub
}
func (d signalDefault) normalized() signalDefault {
	if addr, e := online.URL(d.Address); e == nil && (addr == online.DefaultHub || addr == online.DefaultHub+":443") {
		return signalDefault{}
	}
	return d
}
func (d signalDefault) label() string {
	if d.Custom {
		return "自定义"
	}
	return "默认"
}
func (n *networkUI) loadDefaults() {
	var d signalDefault
	if preferences.Get(signalPref, &d) {
		if addr, e := online.URL(d.endpoint()); e == nil && addr == d.endpoint() {
			n.preferred.Set(d.normalized())
		}
	}
}
func (a *app) saveDefault(d signalDefault) error {
	if d.Custom {
		addr, e := online.URL(d.Address)
		if e != nil {
			return e
		}
		d.Address = addr
	}
	d = d.normalized()
	if a.live && preferences.Set(signalPref, d) != nil {
		return errors.New("无法保存连接设置")
	}
	a.network.preferred.Set(d)
	return nil
}
func (a *app) moveSignal(id string) {
	for _, n := range a.nodes.Peek() {
		if n.id() == id && n.V3 {
			n.Hub = a.network.preferred.Peek().endpoint()
			a.remember(n)
			return
		}
	}
}
func bindingName(host string) string { return fmt.Sprintf("signal-v3-%x", sha256.Sum256([]byte(host))) }
func storeBinding(b online.Binding) error {
	if !b.Valid() {
		return online.ErrDenied
	}
	data, e := json.Marshal(b)
	if e != nil {
		return e
	}
	return mygo.Secrets.Set(bindingName(b.Grant.HostID()), data)
}
func forgetBinding(id string) { _ = mygo.Secrets.Delete(bindingName(id)) }
func (n node) provider(key ssh.Signer) (online.Exchanger, error) {
	client := online.Client{Hub: n.Hub, Key: key}
	if !n.V3 {
		if !strings.HasPrefix(n.Hub, "https://") {
			return nil, online.ErrInvalid
		}
		return client, nil
	}
	data, err := mygo.Secrets.Get(bindingName(n.HostKey))
	var b online.Binding
	if err != nil || json.Unmarshal(data, &b) != nil || !b.Valid() || b.Grant.HostID() != n.HostKey || key == nil || b.Grant.AdminID() != ssh.FingerprintSHA256(key.PublicKey()) {
		return nil, errMissingBinding
	}
	return online.Direct{Client: client, Binding: b}, nil
}
func checkSignal(ctx context.Context, addr string) error {
	return (online.Client{Hub: addr}).CheckV3(ctx)
}
func (a *app) signalPage() {
	n := a.network
	initial := n.preferred.Peek().normalized()
	choice := 0
	if initial.Custom {
		choice = 1
	}
	custom, addr := ui.NewSignal(choice), ui.NewSignal(initial.Address)
	busy, issue := ui.NewSignal(false), ui.NewSignal("")
	result := ui.NewSignal("")
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(a.router.Path, func(path, _ string) {
		if path != "/signaling" {
			stop()
		}
	})
	ui.Watch(custom.Get, func(_, _ int) { issue.Set(""); result.Set("") })
	save := func(d signalDefault) {
		if e := a.saveDefault(d); e != nil {
			issue.Set(e.Error())
			return
		}
		a.router.Back()
		a.ctx.Toast("已保存，仅用于新邀请")
	}
	apply := func(testOnly bool) {
		if busy.Peek() {
			return
		}
		issue.Set("")
		if !testOnly && custom.Peek() == 0 {
			save(signalDefault{Address: initial.Address})
			return
		}
		result.Set("")
		target := online.DefaultHub
		var e error
		if custom.Peek() == 1 {
			target, e = online.URL(addr.Peek())
		}
		if e != nil {
			issue.Set(e.Error())
			return
		}
		ctx, end := context.WithCancel(context.Background())
		cancel = end
		busy.Set(true)
		go func() {
			test, finish := context.WithTimeout(ctx, 80*time.Second)
			defer finish()
			start := time.Now()
			err := withWakeRetry(test, func() error { return n.check(test, target) }, func() bool { return true }, func() {})
			elapsed := time.Since(start).Round(time.Millisecond)
			a.ctx.Post(func() {
				if ctx.Err() != nil || a.router.Path() != "/signaling" {
					return
				}
				stop()
				busy.Set(false)
				if err != nil {
					issue.Set(signalError(err, stageConnect))
					return
				}
				if testOnly {
					result.Set("连接正常 · 检查耗时 " + elapsed.String())
					return
				}
				save(signalDefault{Custom: true, Address: target})
			})
		}()
	}
	ui.Row().Style(s.Padding(4, 8), s.Gap(8), s.NoShrink(true)).Children(func() { iconButton("返回设置", backIcon, a.router.Back); ui.Text("连接设置").Style(title) })
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(body).Children(func() {
			ui.Column().Style(s.Gap(14)).Disabled(busy).IgnoreInput(busy).Children(func() {
				segmented(custom, "连接方式", "默认", "自定义")
				ui.Show(func() bool { return custom.Get() == 0 }, func() {
					ui.Column().Style(section).Children(func() {
						ui.Text("无需账号或额外配置。终端和文件只在设备间直传。").Style(secondary)
						ui.Button("测试连接").Style(s.Width(s.Fill), s.Height(48)).OnClick(func() { apply(true) })
						ui.Show(func() bool { return result.Get() != "" }, func() { ui.Text(result).Style(s.TextColor(okInk)) })
					})
				}, func() {
					ui.Text("Signal v3 地址").Style(sectionTitle)
					ui.TextInput(addr).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("https://signal.example.com").Label("自定义地址").Style(inputStyle)
					ui.Text("使用兼容 Signal v3 的 HTTPS 服务。测试时不会上传设备列表或创建邀请。").Style(secondary)
				})
			})
			ui.Text("仅用于新邀请。已有电脑可在设备管理中切换。").Style(secondary)
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(paper), s.Padding(12, 18), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return issue.Get() != "" }, func() { ui.Text(issue).Style(errStyle, s.BreakAll(true)) })
		ui.Show(busy, func() {
			ui.Text("正在检查网络连接…").Style(secondary)
			ui.Button("取消测试").Style(action).OnClick(func() { stop(); busy.Set(false) })
		}, func() {
			ui.PrimaryButton(func() string {
				if custom.Get() == 1 {
					return "测试并保存"
				}
				return "保存设置"
			}).Style(action).OnClick(func() { apply(false) })
		})
	})
}
