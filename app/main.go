// one2all 手机端：设备直达终端，监控独立打开。
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// app 是窗口显示的状态。
type app struct {
	updates *updateState
	ai      *assistant
	nodes   *ui.Signal[[]node]
	save    func([]node)

	ctx *ui.Context

	// 每台电脑一个实时监控；live 时才真的去连（测试里不连）。
	monitors       map[string]*monitor
	live           bool
	monitorsPaused bool
	offline        bool

	router             *ui.Router
	tab, appearance    *ui.Signal[int]
	query              *ui.Signal[string]
	fontSize           *ui.Signal[float64]
	autoRetry, haptics *ui.Signal[bool]
	rooms              *ui.Signal[[]*room]
	active             *ui.Signal[*room]

	switching, managing, renaming, removing, moving *ui.Signal[bool]
	selected                                        node
	alias                                           *ui.Signal[string]
	detail                                          *monitor

	// 添加电脑：手机生成命令，电脑执行就连上。
	network    *networkUI
	adding     *ui.Signal[bool]
	platform   *ui.Signal[int]
	linkCmd    *ui.Signal[string]
	linkErr    *ui.Signal[string]
	copied     *ui.Signal[int] // -1: nothing; otherwise copyQuick, copyPinned or copyLocal
	gen        int             // 每生成一条新命令加一，旧命令的结果作废
	cancelLink context.CancelFunc

	// 备用：手动填地址和配对码。
	manual                 *ui.Signal[bool]
	name, host, port, code *ui.Signal[string]
	formErr                *ui.Signal[string]
}

func newApp(nodes []node, save func([]node)) *app {
	nodes = uniqueDevices(nodes)
	a := &app{
		network: newNetworkUI(), updates: newUpdates(),
		ai:    newAssistant(),
		nodes: ui.NewSignalFunc(nodes, slices.Equal), save: save,
		router: ui.NewRouter("/"), tab: ui.NewSignal(0), appearance: ui.NewSignal(0), query: ui.NewSignal(""), fontSize: ui.NewSignal(14.0),
		autoRetry: ui.NewSignal(true), haptics: ui.NewSignal(true), rooms: ui.NewSignalFunc([]*room(nil), slices.Equal), active: ui.NewSignal[*room](nil),
		switching: ui.NewSignal(false), managing: ui.NewSignal(false), renaming: ui.NewSignal(false), removing: ui.NewSignal(false), moving: ui.NewSignal(false), alias: ui.NewSignal(""),
		adding: ui.NewSignal(false),
		name:   ui.NewSignal(""), host: ui.NewSignal(""), port: ui.NewSignal(""), code: ui.NewSignal(""),
		formErr:  ui.NewSignal(""),
		platform: ui.NewSignal(0), linkCmd: ui.NewSignal(""), linkErr: ui.NewSignal(""), copied: ui.NewSignal(-1),
		manual:   ui.NewSignal(false),
		monitors: map[string]*monitor{},
	}
	for _, n := range nodes {
		a.monitorFor(n)
	}
	return a
}

var (
	fill     = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	title    = s.Of(s.FontSize(22), s.FontWeight(s.Bold))
	muted    = s.TextColor(ink2)
	errStyle = s.TextColor(s.Palette.Danger)
)

// view 是首页：电脑列表。只运行一次。
func (a *app) view() {
	a.ctx = ui.Current()
	a.setupPreferences()
	ui.Watch(a.ctx.WindowActive().Get, func(active, _ bool) {
		if active {
			a.resumeConnections()
		}
	})
	if a.live {
		ui.OnCleanup(mygo.Network.OnChanged(func(state mygo.NetworkStatus) { a.ctx.Post(func() { a.networkChanged(state.Online) }) }))
		ui.Watch(a.ctx.WindowActive().Get, func(active, _ bool) {
			a.monitorsPaused = !active
			if active {
				for _, n := range a.nodes.Peek() {
					a.monitorFor(n)
				}
				return
			}
			for _, m := range a.monitors {
				m.stop()
				m.fail("监控暂停")
			}
		})
	}
	a.setupUpdates()
	for _, n := range a.nodes.Peek() {
		a.monitorFor(n)
	}
	a.router.View(func(r *ui.Route) {
		r.Page().Style(s.Background(s.Palette.Background))
		switch {
		case r.Match("/"):
			r.Title("one2all")
			a.home()
		case r.Match("/signaling"):
			r.Title("信令服务")
			a.signalPage()
		case r.Match("/updates"):
			r.Title("版本更新")
			a.updatePage()
		case r.Match("/model"):
			r.Title("AI 模型")
			a.modelPage()
		case r.Match("/monitor"):
			m := a.detail
			r.Title(m.name)
			a.detailPage(m, func() { a.open(m.node(), "") })()
		case r.Match("/terminal"), r.Match("/monitor/terminal"):
			r.Title("终端")
			a.workspace()
		}
	}).Style(fill, s.Overflow(s.Clip))
	ui.Watch(a.router.Path, func(path, prev string) {
		if strings.HasSuffix(prev, "/terminal") && !strings.HasSuffix(path, "/terminal") {
			if r := a.active.Peek(); r != nil {
				r.term.Leave()
			}
		}
	})
	a.agentDialogs()
	a.deviceDialogs()
	a.switcher()
	ui.OnCleanup(func() {
		a.ai.stop()
		a.stopLink()
		a.network.cancelPending()
		a.gen++
		for _, m := range a.monitors {
			m.stop()
		}
		for _, r := range a.rooms.Peek() {
			r.close()
		}
	})
	ui.Watch(a.platform.Get, func(_, _ int) { a.copied.Set(-1) })
	ui.Watch(a.network.mode.Get, func(mode, _ int) {
		if a.adding.Peek() {
			a.switchNetwork(mode)
		}
	})
	mobile.Sheet(a.adding, mobile.SheetOptions{Detents: []float32{0.84}, Label: "添加电脑"}, a.addForm)
	// 面板关掉就不再等电脑连回来。
	ui.Watch(func() bool { return a.adding.Get() }, func(on, _ bool) {
		if !on {
			a.linkCmd.Set("")
			a.network.cancelPending()
			a.stopLink()
			a.gen++
		}
	})
}

func (a *app) openAdd() {
	a.name.Set("")
	a.host.Set("")
	a.port.Set("")
	a.code.Set("")
	a.formErr.Set("")
	a.manual.Set(false)
	mode := 1
	unchanged := a.network.mode.Peek() == mode
	a.adding.Set(true)
	a.network.mode.Set(mode)
	if unchanged {
		a.switchNetwork(mode)
	}
}

// manualForm 是备用的添加方式：电脑上运行 one2all node -pair，填它打印的地址和配对码。
func (a *app) manualForm() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("在电脑上运行 one2all node -pair，填写地址和 6 位配对码。").Style(secondary)
		ui.TextInput(a.host).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).
			Placeholder("192.168.1.10").Label("地址").Style(s.Width(s.Fill), s.Height(48))
		ui.TextInput(a.port).Keyboard(ui.KeyboardNumber).
			Placeholder("2222").Label("端口").Style(s.Width(s.Fill), s.Height(48))
		ui.TextInput(a.code).Keyboard(ui.KeyboardNumber).
			Placeholder("6 位配对码").Password(true).Label("配对码").Style(s.Width(s.Fill), s.Height(48))
		ui.TextInput(a.name).Placeholder("名字（可不填）").Label("名字").Style(s.Width(s.Fill), s.Height(48))
		ui.Show(func() bool { return a.formErr.Get() != "" }, func() {
			ui.Text(a.formErr).Style(errStyle)
		})
		ui.PrimaryButton("配对并连接").Style(action).OnClick(a.submit)
	})
}

func (a *app) submit() {
	host, port, err := parseTarget(a.host.Peek(), a.port.Peek())
	if err != nil {
		a.formErr.Set(err.Error())
		return
	}
	code := strings.TrimSpace(a.code.Peek())
	if code == "" {
		a.formErr.Set("请填电脑上显示的配对码")
		return
	}
	name := strings.TrimSpace(a.name.Peek())
	if name == "" {
		name = host
	}
	a.adding.Set(false)
	target := node{Name: name, Host: host, Port: port}
	for _, old := range a.nodes.Peek() {
		if old.Host != "" && old.addr() == target.addr() {
			target.HostKey = old.HostKey
			break
		}
	}
	a.open(target, code)
}

// 旧版曾以 IP 为键，同一主机可能有多个旧地址。合并时不丢置顶与最近记录。
func uniqueDevices(in []node) []node {
	out := make([]node, 0, len(in))
	index := map[string]int{}
	for _, n := range in {
		if i, ok := index[n.id()]; ok {
			old := out[i]
			if old.LastUsed > n.LastUsed {
				old, n = n, old
			}
			n.Pinned = n.Pinned || old.Pinned
			if n.Hub == "" {
				n.Hub, n.P2P, n.V3 = old.Hub, old.P2P, old.V3
			}
			if n.Host == "" {
				n.Host, n.Port = old.Host, old.Port
			}
			out[i] = n
			continue
		}
		index[n.id()] = len(out)
		out = append(out, n)
	}
	return out
}

func (a *app) remember(n node) {
	list := slices.Clone(a.nodes.Peek())
	i := slices.IndexFunc(list, func(old node) bool { return old.id() == n.id() })
	if i < 0 && n.Host != "" {
		i = slices.IndexFunc(list, func(old node) bool { return old.HostKey == "" && old.addr() == n.addr() })
	}
	if i >= 0 {
		old := list[i]
		n.Pinned, n.LastUsed = old.Pinned, old.LastUsed
		if old.HostKey != "" {
			n.Name = old.Name
			if n.Hub == "" {
				n.Hub, n.P2P, n.V3 = old.Hub, old.P2P, old.V3
			}
			if n.Host == "" {
				n.Host, n.Port = old.Host, old.Port
			}
		} else if old.id() != n.id() {
			if m := a.monitors[old.id()]; m != nil {
				m.stop()
				delete(a.monitors, old.id())
			}
		}
		list[i] = n
	} else {
		list = append(list, n)
	}
	for _, r := range a.rooms.Peek() {
		if r.device.id() == n.id() {
			r.device = n
		}
	}
	a.monitorFor(n)
	a.persist(list)
}

func (a *app) persist(list []node) {
	a.nodes.Set(list)
	if a.save != nil {
		a.save(list)
	}
}

// 设备页记录最后一次成功使用的时间，不因失败的重试改变顺序。
func (a *app) used(n node) {
	list := slices.Clone(a.nodes.Peek())
	for i, d := range list {
		if d.id() == n.id() {
			list[i].LastUsed = time.Now().UnixMilli()
			a.persist(list)
			return
		}
	}
}

// Android 0.1.0 的应用名是 app。升级后仅在新目录尚无节点记录时读旧文件；
// 不覆盖现有配置、空列表或私钥。不要在桌面上读名为 app 的其他软件的数据。
func savedNodes() []node {
	var saved []node
	if preferences.Get("nodes", &saved) || runtime.GOOS != "android" {
		return saved
	}
	dir, err := mygo.App.Path(mygo.PathAppData)
	if err != nil {
		return nil
	}
	saved = legacyNodes(dir)
	if len(saved) > 0 {
		if err := preferences.Set("nodes", saved); err != nil {
			log.Printf("迁移设备列表失败: %v", err)
		}
	}
	return saved
}

func legacyNodes(dir string) []node {
	data, err := os.ReadFile(filepath.Join(dir, "app", "preferences.json"))
	if err != nil {
		return nil
	}
	var cfg struct {
		Nodes []node `json:"nodes"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	return cfg.Nodes
}

// MyGo 默认以显示名作目录名。Android 文件系统区分大小写，升级用户
// 应继续使用原配置，避免丢失设备、模型设置和 Hub 地址。新安装使用默认路径。
func androidPreferencesDir(base string) string {
	for _, name := range []string{"one2all", "One2All"} {
		dir := filepath.Join(base, name)
		if _, err := os.Stat(filepath.Join(dir, "preferences.json")); !os.IsNotExist(err) {
			return dir
		}
	}
	return ""
}

func main() {
	mygo.App.WhenReady(func() {
		if runtime.GOOS == "android" {
			if base, err := mygo.App.Path(mygo.PathAppData); err == nil {
				if dir := androidPreferencesDir(base); dir != "" {
					mygo.App.SetPath(mygo.PathUserData, dir)
				}
			}
		}
		a := newApp(savedNodes(), func(ns []node) {
			if err := preferences.Set("nodes", ns); err != nil {
				log.Printf("保存电脑列表失败: %v", err)
			}
		})
		a.network.loadDefaults()
		a.loadPreferences()
		a.updates.load()
		a.ai.load()
		a.live = true
		mygo.NewWindow(mygo.WindowOptions{
			Title: "one2all", Width: 420, Height: 760, MinWidth: 320, MinHeight: 480,
			StateKey: "main",
			Content:  ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
