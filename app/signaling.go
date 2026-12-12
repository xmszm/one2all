package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"one2all/core/online"
)

// This is an invitation preference, never a route override for a paired node.
// Keep only public metadata here. Account secrets are scoped to address + user.
type signalDefault struct {
	Custom  bool   `json:"custom"`
	MQTT    bool   `json:"mqtt"`
	Address string `json:"address"`
	User    string `json:"user,omitempty"`
}

const (
	signalPref   = "signalDefaultV1"
	fixedBroker  = "mqtt.xmszm.top:8883"
	fixedUser    = "phone"
	flespiBroker = "mqtt.flespi.io:8883"
)

// A token key must never be used as the flespi username. Only numeric IDs
// may reach ordinary preferences; full token keys go into the system vault.
var tokenID = regexp.MustCompile(`^[0-9]{1,20}$`)

func isFixed(addr, user string) bool { return addr == fixedBroker && user == fixedUser }

func (d signalDefault) mode() int {
	if !d.Custom {
		return 0
	}
	if d.MQTT {
		return 2
	}
	return 1
}
func (d signalDefault) label() string {
	switch d.mode() {
	case 1:
		return "自定义 Hub"
	case 2:
		if isFixed(d.Address, d.User) {
			return "one2all"
		}
		if d.Address == flespiBroker {
			return "flespi"
		}
		return "自定义 MQTT"
	}
	return "原有设置"
}
func (d signalDefault) normalized() (signalDefault, error) {
	if d.Address == "" && !d.Custom {
		return signalDefault{}, nil
	}
	var err error
	if d.MQTT {
		d.Address, err = online.BrokerAddress(d.Address)
		d.User = strings.TrimSpace(d.User)
		if d.Address == flespiBroker && !tokenID.MatchString(d.User) {
			return signalDefault{}, errTokenID
		}
		if err == nil && (d.User == "" || len(d.User) > 256 || strings.ContainsAny(d.User, "\x00\r\n")) {
			err = errors.New("请填写手机端客户端用户名")
		}
	} else {
		d.Address, err = online.URL(d.Address)
		d.User = ""
	}
	return d, err
}
func (n *networkUI) loadDefaults() {
	preferences.Get("networkHub", &n.saved)
	preferences.Get("mqttProfile", &n.savedBroker)
	var d signalDefault
	if preferences.Get(signalPref, &d) {
		if cfg, e := d.normalized(); e == nil {
			n.preferred.Set(cfg)
		}
	}
	n.prefill(2)
}
func (n *networkUI) prefill(mode int) {
	d := n.preferred.Peek()
	switch mode {
	case 1:
		addr := n.saved
		if d.mode() == 1 {
			addr = d.Address
		}
		n.address.Set(addr)
	case 2:
		addr, user := n.savedBroker[0], n.savedBroker[1]
		if addr == "" && user == "" {
			addr, user = fixedBroker, fixedUser
		}
		if d.mode() == 2 {
			addr, user = d.Address, d.User
		}
		n.mqtt.password.Set("")
		n.mqtt.address.Set(addr)
		n.mqtt.user.Set(user)
	}
}
func (a *app) saveDefault(d signalDefault) error {
	cfg, e := d.normalized()
	if e != nil {
		return e
	}
	if a.live {
		if err := preferences.Set(signalPref, cfg); err != nil {
			return errors.New("无法保存信令设置")
		}
	}
	a.network.preferred.Set(cfg)
	return nil
}
func checkSignal(ctx context.Context, d signalDefault, pwd string) (online.Broker, error) {
	if d.MQTT {
		b, e := mqttConfig(d.Address, d.User, pwd)
		if e != nil {
			return b, e
		}
		return b, b.CheckPhone(ctx)
	}
	key, e := clientSigner()
	if e != nil {
		return online.Broker{}, e
	}
	_, e = (online.Client{Hub: d.Address, Key: key}).List(ctx)
	return online.Broker{}, e
}
func (a *app) signalPage() {
	n := a.network
	initial := n.preferred.Peek()
	var choice, protocol int
	if initial.Custom {
		choice = 1
	}
	if initial.Address != "" && !initial.MQTT {
		protocol = 1
	}
	if initial.MQTT && initial.Address == flespiBroker {
		protocol = 2
	}
	if initial.Custom && initial.MQTT && isFixed(initial.Address, initial.User) {
		choice = 2
	}
	custom, kind := ui.NewSignal(choice), ui.NewSignal(protocol)
	mqttAddr, hubAddr := "", ""
	var account, flespiID string
	if initial.MQTT {
		switch {
		case initial.Address == flespiBroker:
			flespiID = initial.User
		case !isFixed(initial.Address, initial.User):
			mqttAddr, account = initial.Address, initial.User
		}
	} else {
		hubAddr = initial.Address
	}
	addr, hub := ui.NewSignal(mqttAddr), ui.NewSignal(hubAddr)
	user, pwd, id := ui.NewSignal(account), ui.NewSignal(""), ui.NewSignal(flespiID)
	busy := ui.NewSignal(false)
	issue := ui.NewSignal("")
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
			pwd.Set("")
		}
	})
	clearSecret := func() { pwd.Set(""); issue.Set("") }
	ui.Watch(custom.Get, func(_, _ int) { clearSecret() })
	ui.Watch(kind.Get, func(_, _ int) { clearSecret() })
	save := func(d signalDefault) {
		if e := a.saveDefault(d); e != nil {
			issue.Set(e.Error())
			return
		}
		pwd.Set("")
		a.router.Back()
		a.ctx.Toast("已保存，仅用于新邀请")
	}
	apply := func() {
		if busy.Peek() {
			return
		}
		issue.Set("")
		if custom.Peek() == 0 {
			d := initial
			d.Custom = false
			save(d)
			return
		}
		d := signalDefault{Custom: true, MQTT: true}
		switch {
		case custom.Peek() == 2:
			d.Address, d.User = fixedBroker, fixedUser
		case kind.Peek() == 2:
			d.Address, d.User = flespiBroker, id.Peek()
		case kind.Peek() == 1:
			d.MQTT, d.Address = false, hub.Peek()
		default:
			d.Address, d.User = addr.Peek(), user.Peek()
		}
		d, err := d.normalized()
		if err != nil {
			issue.Set(err.Error())
			return
		}
		secret := pwd.Peek()
		ctx, end := context.WithCancel(context.Background())
		cancel = end
		busy.Set(true)
		go func() {
			test, finish := context.WithTimeout(ctx, 15*time.Second)
			defer finish()
			b, e := n.check(test, d, secret)
			a.ctx.Post(func() {
				if ctx.Err() != nil || a.router.Path() != "/signaling" {
					return
				}
				stop()
				busy.Set(false)
				if e != nil {
					issue.Set(e.Error())
					return
				}
				if a.live && d.MQTT && secret != "" {
					if err := mygo.Secrets.Set(mqttAccount(b.Address, b.User), []byte(b.Password)); err != nil {
						issue.Set("密钥库写入失败，未切换信令")
						return
					}
				}
				save(d)
			})
		}()
	}
	secretField := func(placeholder, label string) {
		ui.TextInput(pwd).Password(true).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder(placeholder).Label(label).Style(inputStyle)
	}
	ui.Row().Style(s.Padding(4, 8), s.Gap(8), s.NoShrink(true)).Children(func() { iconButton("返回设置", backIcon, a.router.Back); ui.Text("信令服务").Style(title) })
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(body).Children(func() {
			ui.Text("添加电脑时默认使用").Style(sectionTitle)
			ui.Column().Style(s.Gap(14)).Disabled(busy).IgnoreInput(busy).Children(func() {
				segmented(custom, "信令来源", "原有设置", "自定义", "one2all")
				ui.Dynamic(func() {
					switch custom.Get() {
					case 0:
						ui.Column().Style(section).Children(func() {
							ui.Text("优先打开局域网").Style(sectionTitle)
							ui.Text("局域网无需信令。选择跨网络或 MQTT 时，仍使用原先保存的地址。").Style(secondary)
						})
					case 2:
						ui.Column().Style(section).Children(func() {
							ui.Text("固定域名 · MQTT 常驻").Style(sectionTitle)
							ui.Text(fixedBroker).Style(s.Font("monospace"), s.FontSize(15))
							ui.Text("手机账号：" + fixedUser).Style(secondary)
						})
						ui.Text("手机端密码").Style(sectionTitle)
						secretField("首次填写，已保存可留空", "固定域名密码")
						ui.Text("使用部署时为 phone 设置的密码。电脑使用独立账号，例如 pc01。此入口不提供公共账号。").Style(secondary)
					case 1:
						segmented(kind, "自定义协议", "MQTT 常驻", "Hub 临时", "flespi")
						ui.Dynamic(func() {
							switch kind.Get() {
							case 0:
								ui.Text("MQTT 5 · TLS").Style(sectionTitle)
								ui.TextInput(addr).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).OnChange(clearSecret).Placeholder("服务商域名，默认端口 8883").Label("自定义 MQTT 地址").Style(inputStyle)
								ui.TextInput(user).Capitalize(ui.CapitalizeNone).Autocorrect(false).OnChange(clearSecret).Placeholder("手机客户端用户名").Label("自定义 MQTT 用户名").Style(inputStyle)
								secretField("密码，已保存可留空", "自定义 MQTT 密码")
								ui.Text("适用于 EMQX 或自建服务。使用服务商提供的 TLS 域名，不要填写控制台网址。").Style(secondary)
							case 1:
								ui.Text("one2all Hub v2").Style(sectionTitle)
								ui.TextInput(hub).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("https://hub.example.com").Label("自定义 Hub 地址").Style(inputStyle)
								ui.Text("测试管理员身份和 WSS 连接。仅使用你信任的 Hub，电脑端关闭共享窗口后即断开。").Style(secondary)
							case 2:
								ui.Text(flespiBroker).Style(sectionTitle)
								ui.Text("手机专用 ACL Token").Style(secondary)
								ui.TextInput(id).Keyboard(ui.KeyboardNumber).MaxLength(20).OnChange(clearSecret).Placeholder("Token ID（数字）").Label("flespi Token ID").Style(inputStyle)
								secretField("Token Key，已保存可留空", "flespi Token Key")
								ui.Text("在同一个 flespi 账户中为手机和电脑分别创建 ACL Token。只授权 one2all 主题，不要用 Master Token。").Style(secondary)
								ui.Button("查看第三方配置步骤").Style(s.Width(s.Fill), s.Height(48)).OnClick(func() { a.ctx.OpenURL("https://github.com/xmszm/one2all/blob/master/docs/mqtt.md#flespi") })
							}
						})
					}
				})
				ui.Show(func() bool { return custom.Get() == 2 || custom.Get() == 1 && kind.Get() != 1 }, func() {
					ui.Text("测试登录和订阅。密码存入系统密钥库，同一账号重连时使用最新密码。").Style(secondary)
				})
			})
			ui.Text("仅用于新邀请，不更改已有电脑的地址、授权或会话。跨网只走 P2P 直连。").Style(secondary)
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(paper), s.Padding(12, 18), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return issue.Get() != "" }, func() { ui.Text(issue).Style(errStyle, s.BreakAll(true), s.MaxLines(4)) })
		ui.Show(busy, func() {
			ui.Button("取消测试").Style(s.Width(s.Fill), s.Height(48)).OnClick(func() { stop(); busy.Set(false) })
		}, func() {
			ui.PrimaryButton(func() string {
				if custom.Get() != 0 {
					return "测试并保存"
				}
				return "保存设置"
			}).Style(action).OnClick(apply)
		})
	})
}
