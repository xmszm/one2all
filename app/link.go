package main

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"one2all/core/link"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// linkTTL 是一条命令的有效期，过了手机就不再等。
const linkTTL = link.Lifetime

// phoneName 写进电脑的 authorized_keys 备注。
const phoneName = "手机"

// startLink 生成一条新命令，在后台等电脑执行它后连回来。在主线程调。
func (a *app) startLink() {
	a.stopLink()
	a.gen++
	gen := a.gen
	ctx, cancel := context.WithTimeout(context.Background(), linkTTL)
	a.cancelLink = cancel
	a.linkCmd.Set("")
	a.linkErr.Set("")
	a.copied.Set(-1)
	c := a.ctx
	post := func(fn func()) {
		c.Post(func() {
			if a.gen == gen {
				fn()
			}
		})
	}
	go func() {
		ans, from, err := waitLink(ctx, func(cmd string) { post(func() { a.linkCmd.Set(cmd) }) })
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			msg := err.Error()
			if errors.Is(err, context.DeadlineExceeded) {
				msg = "命令已过期"
			}
			post(func() {
				a.linkCmd.Set("")
				a.linkErr.Set(msg)
			})
			return
		}
		post(func() { a.linked(ans, from) })
	}()
}

// linked 是电脑执行完命令、连回手机之后：马上把它记进列表（不等 SSH 连上），
// 关掉面板。点列表里的它就进终端。在主线程调。
func (a *app) linked(ans link.Answer, from netip.Addr) {
	a.stopLink()
	name := ans.Name
	if name == "" {
		name = from.String()
	}
	a.query.Set("")
	a.remember(node{Name: name, Host: from.String(), Port: ans.Port, HostKey: ans.HostKey})
	a.adding.Set(false)
}

func (a *app) stopLink() {
	if a.cancelLink != nil {
		a.cancelLink()
		a.cancelLink = nil
	}
}

// waitLink 开一个临时端口，做出命令交给 ready，再等电脑连回来。
// 返回电脑的回复和它的地址（连回来的源地址，这条路一定通）。
func waitLink(ctx context.Context, ready func(cmd string)) (link.Answer, netip.Addr, error) {
	signer, err := clientSigner()
	if err != nil {
		return link.Answer{}, netip.Addr{}, err
	}
	ln, err := net.Listen("tcp4", ":0")
	if err != nil {
		return link.Answer{}, netip.Addr{}, err
	}
	o, err := link.NewOffer(signer.PublicKey(), phoneName, ln.Addr().(*net.TCPAddr).Port, link.LANAddrs())
	if err != nil {
		ln.Close()
		return link.Answer{}, netip.Addr{}, err
	}
	ready(o.Command())
	return link.Wait(ctx, ln, o, signer)
}

func (a *app) copyCmd() {
	a.copyFor(a.platform.Peek())
}
func (a *app) copyFor(platform int) {
	cmd := installCommand(a.linkCmd.Peek(), platform)
	if cmd == "" {
		a.ctx.Toast("请重新生成命令")
		return
	}
	a.ctx.Clipboard().SetText(cmd)
	a.copied.Set(platform)
	if platform == 2 {
		a.ctx.Toast("已复制，需电脑能直接运行本版 one2all")
	}
}

// The copy action says what goes to the clipboard. Do not render the
// bearer token, or send it to a URL shortening service.
func (a *app) commandActions() {
	ui.PrimaryButton(func() string {
		if a.copied.Get() == 2 {
			return "再次复制短命令"
		}
		return "复制短命令"
	}).Style(action).OnClick(func() { a.copyFor(2) })
	ui.Text("适用于终端里能直接运行 one2all 的电脑。").Style(secondary)
	ui.Text("首次安装或找不到命令？").Style(sectionTitle)
	a.platformPicker()
	ui.Button(func() string {
		if a.copied.Get() == a.platform.Get() {
			return "再次复制安装命令"
		}
		return "复制安装并配对命令"
	}).Style(s.Height(48), s.Width(s.Fill)).OnClick(a.copyCmd)
}
func (a *app) platformPicker() {
	segmented(a.platform, "电脑环境", "Windows", "Mac / Linux")
	ui.Text(func() string {
		switch a.platform.Get() {
		case 0:
			return "在 CMD 或 PowerShell 粘贴。长命令含 GitHub 下载和校验。"
		case 1:
			return "在终端粘贴。长命令用 curl 从 GitHub 下载并校验。"
		}
		return "适用于终端中已经能运行 one2all 的电脑。"
	}).Style(secondary)
}

// 邀请只进入剪贴板，页面显示用于核对的手机公钥指纹。
func (a *app) addForm() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 20, 24, 20), s.Gap(16)).Children(func() {
			ui.Row().Children(func() {
				ui.Text("添加电脑").Style(title, s.Grow(1))
				ui.ButtonBase().Style(s.Height(44), s.Padding(0, 8), s.TextColor(brand)).OnClick(func() { a.adding.Set(false) }).Children(func() { ui.Text("取消") })
			})
			segmented(a.network.mode, "连接方式", "局域网", "跨网络")
			ui.Show(func() bool { return a.network.mode.Get() != 0 }, a.onlineForm, a.lanForm)
		})
	})
}
func (a *app) lanForm() {
	ui.Show(a.manual, func() {
		a.manualForm()
		ui.Button("改用连接命令").Style(s.Height(44)).OnClick(func() { a.manual.Set(false); a.startLink() })
	}, func() {
		ui.Show(func() bool { return a.linkCmd.Get() == "" && a.linkErr.Get() == "" }, func() { ui.Text("正在生成命令…").Style(secondary) })
		ui.Show(func() bool { return a.linkCmd.Get() != "" }, func() {
			ui.Text("同一局域网内，核对手机指纹后输入 yes。授权包含终端和文件，节点将在后台运行，登录后自启（Linux 需桌面支持）。").Style(s.FontSize(14))
			ui.Text(func() string {
				offer, err := link.ParseOffer(a.linkCmd.Get())
				if err != nil {
					return ""
				}
				return ssh.FingerprintSHA256(offer.Key)
			}).Style(s.Font("monospace"), s.FontSize(14), s.BreakAll(true))
			a.commandActions()
			ui.Text(func() string {
				if a.copied.Get() >= 0 {
					return "已复制。请保持此页打开，连接后电脑会出现在列表中。"
				}
				return "邀请 10 分钟内有效，请保持此页打开，勿转发命令。"
			}).Style(secondary)
		})
		ui.Show(func() bool { return a.linkErr.Get() != "" }, func() {
			ui.Text(a.linkErr).Style(errStyle)
			ui.Button("重新生成").Style(s.Height(44)).OnClick(a.startLink)
		})
		ui.ButtonBase().Style(s.Height(44), s.TextColor(brand)).OnClick(func() { a.gen++; a.stopLink(); a.linkCmd.Set(""); a.manual.Set(true) }).Children(func() { ui.Text("改用地址和配对码") })
	})
}
