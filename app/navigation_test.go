package main

import (
	"testing"
	"time"

	"one2all/core/status"

	"github.com/egoist/mygo/ui"
)

func screen(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newApp([]node{{Name: "书房", Host: "10.0.0.1", Port: 2222}, {Name: "工作站", Host: "10.0.0.2", Port: 2222}}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	tt.SetInsets(24, 0, 20, 0)
	tt.Advance(time.Second)
	t.Cleanup(func() {
		for _, r := range a.rooms.Peek() {
			r.close()
		}
	})
	return a, tt
}

func press(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if x, ok := map[string]float32{"设备": 49, "Agent": 146, "会话": 244, "设置": 341}[label]; ok {
		tt.ClickAt(ui.Point{X: x, Y: 750})
	} else if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %s, %v", label, err, tt.Texts())
	}
	tt.Advance(time.Second)
}

func draftPresent(tt *ui.Tester) bool {
	if tt.Focus("整句输入") != nil {
		return false
	}
	return tt.TextInputState().Text == "保留草稿"
}

func TestDirectSwitchAndReturn(t *testing.T) {
	a, tt := screen(t)
	if err := tt.Click("连接 书房"); err != nil {
		t.Fatal(err)
	}
	if !tt.Animating() {
		t.Error("未开始切页过渡")
	}
	tt.Advance(time.Second)
	first := a.active.Peek()
	if first == nil || a.router.Path() != "/terminal" {
		t.Fatal("没有直达终端")
	}
	first.term.Feed([]byte("first terminal"))
	tt.Frame()
	press(t, tt, "编辑整句")
	tt.Type("保留草稿")
	press(t, tt, "切换设备和会话")
	press(t, tt, "打开 工作站 / main")
	if a.active.Peek() == first || draftPresent(tt) {
		t.Fatal("设备切换没有隔离输入")
	}
	press(t, tt, "切换设备和会话")
	press(t, tt, "打开 书房 / main")
	if a.active.Peek() != first || first.term.Line(0) != "first terminal" || !draftPresent(tt) {
		t.Fatalf("没有保留会话: line=%q, draft=%q, %v", first.term.Line(0), tt.TextInputState().Text, tt.Texts())
	}
	press(t, tt, "返回列表")
	if a.router.Path() != "/" {
		t.Fatal(a.router.Path())
	}
	press(t, tt, "继续上次会话")
	if !draftPresent(tt) {
		t.Fatal(tt.Texts())
	}
	if tt.Animating() || len(tt.OwnedWrites()) > 0 || len(tt.Untracked()) > 0 {
		t.Errorf("idle=%v writes=%v reads=%v", !tt.Animating(), tt.OwnedWrites(), tt.Untracked())
	}
}

func TestMonitorOnly(t *testing.T) {
	a, tt := screen(t)
	m := a.monitors[a.nodes.Peek()[0].id()]
	m.push(&status.Status{Platform: "Android test", CPUPercent: 55, MemUsed: 3, MemTotal: 4, Time: time.Now()})
	tt.Frame()
	press(t, tt, "监控 书房")
	if a.active.Peek() != nil || !tt.HasText("55%") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "网络")
	if !tt.HasText("上传") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "进入终端")
	press(t, tt, "返回列表")
	if a.router.Path() != "/monitor" || !tt.HasText("上传") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "返回设备")
	if a.router.Path() != "/" {
		t.Fatal(a.router.Path())
	}
}

func TestTabsFilterAndManagement(t *testing.T) {
	a, tt := screen(t)
	tt.SetReduceMotion(true)
	press(t, tt, "搜索设备")
	tt.Type("10.0.0.2")
	if tt.HasText("书房") {
		t.Fatal("过滤失效")
	}
	press(t, tt, "设置")
	press(t, tt, "深色")
	press(t, tt, "设备")
	if tt.HasText("书房") || a.query.Peek() == "" || a.appearance.Peek() != 2 {
		t.Fatal("切换时丢失筛选或主题")
	}
	b, ok := tt.Find("连接 工作站")
	if !ok {
		t.Fatal(tt.Texts())
	}
	pt := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	tt.FingerDown(pt)
	tt.Advance(time.Second)
	tt.FingerUp(pt)
	tt.Advance(time.Second)
	press(t, tt, "置顶")
	if !a.ordered()[0].Pinned || a.active.Peek() != nil {
		t.Fatal("置顶失败或误打开终端")
	}
	a.remove(a.ordered()[0].id())
	tt.Frame()
	if len(a.monitors) != 1 || len(a.nodes.Peek()) != 1 {
		t.Fatal("移除后未释放设备")
	}
}

func TestNamedSession(t *testing.T) {
	a, tt := screen(t)
	press(t, tt, "会话")
	press(t, tt, "新建会话")
	press(t, tt, "新建 书房 会话")
	tt.Type("build-2")
	press(t, tt, "打开")
	if a.active.Peek() == nil || a.active.Peek().name != "build-2" {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "返回列表")
	press(t, tt, "断开 build-2")
	if len(a.rooms.Peek()) != 0 {
		t.Fatal("会话未释放")
	}
	for _, bad := range []string{"", "two words", "a;echo", "test\r"} {
		if validSession(bad) {
			t.Fatal(bad)
		}
	}
}

func TestRemoteSessionAndDraftWhenOffline(t *testing.T) {
	a, tt := screen(t)
	n := a.nodes.Peek()[0]
	m := a.monitors[n.id()]
	m.push(&status.Status{Time: time.Now(), Sessions: []status.Session{{Name: "agent"}}})
	tt.Frame()
	press(t, tt, "会话")
	if tt.HasText("没有打开的终端") || !tt.HasText("电脑上可接入") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "打开 书房 / agent")
	r := a.active.Peek()
	if r == nil || r.name != "agent" {
		t.Fatal(tt.Texts())
	}
	r.message.Set("已断开")
	tt.Frame()
	press(t, tt, "编辑整句")
	tt.Type("保留草稿")
	press(t, tt, "发送")
	if !draftPresent(tt) {
		t.Fatal("断线时不能清除未发出的输入")
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if a.router.Path() != "/" || a.tab.Peek() != sessionsTab || len(a.available(n, false)) != 0 {
		t.Fatal("返回后应保留会话并去重")
	}
}

func TestRenameAndForget(t *testing.T) {
	a, tt := screen(t)
	manage := func(label string) {
		b, ok := tt.Find(label)
		if !ok {
			t.Fatal(tt.Texts())
		}
		pt := b.Center()
		tt.FingerDown(pt)
		tt.Advance(time.Second)
		tt.FingerUp(pt)
		tt.Advance(time.Second)
	}
	manage("连接 书房")
	press(t, tt, "重命名")
	a.alias.Set("家里电脑")
	tt.Frame()
	press(t, tt, "保存")
	if !tt.HasText("家里电脑") {
		t.Fatal(tt.Texts())
	}
	manage("连接 家里电脑")
	press(t, tt, "移除设备")
	press(t, tt, "取消")
	if len(a.nodes.Peek()) != 2 {
		t.Fatal("取消时丢失设备")
	}
	manage("连接 家里电脑")
	press(t, tt, "移除设备")
	press(t, tt, "移除")
	if len(a.nodes.Peek()) != 1 {
		t.Fatal(tt.Texts())
	}
}

func TestReopenUsesLastSuccessfulDevice(t *testing.T) {
	a, tt := screen(t)
	ns := a.nodes.Peek()
	a.used(ns[1])
	tt.Advance(time.Second)
	if a.ordered()[0].id() != ns[1].id() {
		t.Fatal("上次连接未优先展示")
	}
	a.updateDevice(ns[0].id(), func(n *node) { n.Pinned = true })
	tt.Advance(time.Second)
	if a.ordered()[0].id() != ns[0].id() {
		t.Fatal("置顶应优先于最近连接")
	}
	press(t, tt, "连接 工作站")
	r := a.active.Peek()
	press(t, tt, "返回列表")
	a.remove(ns[1].id())
	tt.Advance(time.Second)
	if !r.closed || a.active.Peek() != nil || len(a.rooms.Peek()) != 0 {
		t.Fatal("会话未关闭")
	}
}
