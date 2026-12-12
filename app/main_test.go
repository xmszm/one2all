package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"one2all/core/link"

	"github.com/egoist/mygo/ui"
)

func TestHomeListsNodes(t *testing.T) {
	a := newApp([]node{{Name: "书房", Host: "192.168.1.10", Port: 2222}}, nil)
	tt := ui.NewTester(a.view, 390, 760)
	tt.Frame()
	for _, want := range []string{"书房", "192.168.1.10:2222", "添加电脑"} {
		if !tt.HasText(want) {
			t.Errorf("首页没有 %q：%v", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("没跟踪的 signal 读取：%v", u)
	}
}

func TestAddSheetCopiesCommand(t *testing.T) {
	a := newApp(nil, nil)
	tt := ui.NewTester(a.view, 390, 760)
	tt.Frame()
	a.platform.Set(2)
	cmd := "one2all link " + link.Prefix + strings.Repeat("x", 102)
	a.linkCmd.Set(cmd)
	a.adding.Set(true)
	tt.Frame()
	if !tt.HasText("复制命令") {
		t.Fatalf("面板里没有复制按钮：%v", tt.Texts())
	}
	if err := tt.Click("复制命令"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != cmd {
		t.Fatalf("剪贴板是 %q，应该是 %q", got, cmd)
	}
}

func TestLinkedAddsToList(t *testing.T) {
	var saved []node
	a := newApp(nil, func(ns []node) { saved = ns })
	tt := ui.NewTester(a.view, 390, 760)
	tt.Frame()
	a.adding.Set(true)
	tt.Frame()
	a.linked(link.Answer{Name: "工作电脑", Port: 2222, HostKey: "SHA256:x"}, netip.MustParseAddr("192.0.2.42"))
	tt.Frame()
	if len(saved) != 1 || saved[0].Host != "192.0.2.42" || saved[0].Port != 2222 || saved[0].HostKey != "SHA256:x" {
		t.Fatalf("电脑没记进列表：%+v", saved)
	}
	if a.adding.Peek() {
		t.Fatal("连上后面板应该关掉")
	}
	if !tt.HasText("工作电脑") || !tt.HasText("192.0.2.42:2222") {
		t.Fatalf("列表里没有这台电脑：%v", tt.Texts())
	}
}

func TestRememberUpdatesSameAddress(t *testing.T) {
	var saved []node
	a := newApp([]node{{Name: "旧", Host: "10.0.0.2", Port: 2222}}, func(ns []node) { saved = ns })
	a.remember(node{Name: "新", Host: "10.0.0.2", Port: 2222, HostKey: "SHA256:x"})
	if len(saved) != 1 || saved[0].Name != "新" || saved[0].HostKey != "SHA256:x" {
		t.Fatalf("同一地址应该更新：%+v", saved)
	}
	a.remember(node{Name: "另一台", Host: "10.0.0.3", Port: 2222})
	if len(saved) != 2 {
		t.Fatalf("新地址应该加进来：%+v", saved)
	}
}

func TestParseTarget(t *testing.T) {
	cases := []struct {
		host, port, wantHost string
		wantPort             int
		ok                   bool
	}{
		{"192.168.1.10", "", "192.168.1.10", 2222, true},
		{"192.168.1.10:2200", "", "192.168.1.10", 2200, true},
		{" pc.local ", "22", "pc.local", 22, true},
		{"", "", "", 0, false},
		{"pc", "abc", "", 0, false},
		{"pc", "70000", "", 0, false},
	}
	for _, c := range cases {
		h, p, err := parseTarget(c.host, c.port)
		if (err == nil) != c.ok || (c.ok && (h != c.wantHost || p != c.wantPort)) {
			t.Errorf("parseTarget(%q, %q) = %q, %d, %v", c.host, c.port, h, p, err)
		}
	}
}

func TestUpgradeKeepsDeviceIdentity(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "app"), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"nodes":[{"host":"10.0.0.1","name":"书房","port":2222,"hostKey":"SHA256:known"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "app", "preferences.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	ns := legacyNodes(dir)
	if len(ns) != 1 || ns[0].HostKey != "SHA256:known" || ns[0].addr() != "10.0.0.1:2222" || ns[0].Name != "书房" {
		t.Fatal(ns)
	}
}

func TestAddButtonWithinThumbReach(t *testing.T) {
	for _, count := range []int{0, 18} {
		var nodes []node
		for i := range count {
			nodes = append(nodes, node{Name: "电脑", Host: "localhost", Port: 2222 + i})
		}
		a := newApp(nodes, nil)
		tt := ui.NewTester(a.view, 390, 844)
		for _, size := range []ui.Size{{Width: 320, Height: 640}, {Width: 390, Height: 844}, {Width: 780, Height: 360}} {
			tt.Resize(size.Width, size.Height)
			tt.SetInsets(24, 0, 20, 0)
			tt.Frame()
			b, ok := tt.Find("添加电脑")
			if !ok || b.H < 48 || b.X > size.Width*.25 || b.X+b.W < size.Width*.75 || b.Center().Y < size.Height*.58 || b.Y+b.H > size.Height-20-80-8 {
				t.Fatalf("%d 台，%v：按钮不在单手可达的底部安全区 %+v", count, size, b)
			}
			if count > 0 {
				tt.Scroll(ui.Point{X: 90, Y: 175}, 0, 400)
				tt.Frame()
				if moved, _ := tt.Find("添加电脑"); moved != b {
					t.Fatal("按钮跟随列表滚动")
				}
			}
		}
	}
}

func TestLowercaseUpgrade(t *testing.T) {
	base := t.TempDir()
	if got := androidPreferencesDir(base); got != "" {
		t.Fatal("unexpected preferences override", got)
	}
	old := filepath.Join(base, "One2All")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "preferences.json"), []byte(`{"nodes":[],"networkHub":"https://hub.test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	dir := androidPreferencesDir(base)
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := os.Stat(old)
	if err != nil || !os.SameFile(info, prev) {
		t.Fatal("old settings not preserved")
	}
	current := filepath.Join(base, "one2all")
	if err := os.MkdirAll(current, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "preferences.json"), []byte(`{"nodes":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := androidPreferencesDir(base); got != current {
		t.Fatal("existing lowercase settings must win", got)
	}
}
