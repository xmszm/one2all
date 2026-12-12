package main

import (
	"testing"
	"time"

	"one2all/core/status"

	"github.com/egoist/mygo/ui"
)

func TestMonitorRates(t *testing.T) {
	m := newMonitor(node{Name: "pc", Host: "10.0.0.2", Port: 2222})
	now := time.Now()
	m.push(&status.Status{NetRx: 1000, NetTx: 500, MemUsed: 1, MemTotal: 4, Time: now})
	m.push(&status.Status{NetRx: 5096, NetTx: 2548, MemUsed: 1, MemTotal: 4, Time: now.Add(2 * time.Second)})
	h := m.hist.Peek()
	if len(h) != 2 || h[1].rx != 2048 || h[1].tx != 1024 || h[1].mem != 25 {
		t.Fatalf("采样不对：%+v", h)
	}
	if !m.online.Peek() {
		t.Fatal("收到数据应该是在线")
	}
	m.fail("离线")
	if m.online.Peek() || m.status.Peek() == nil {
		t.Fatal("离线后应该保留最后的数据")
	}
}

func TestDetailShowsStatus(t *testing.T) {
	a := newApp(nil, nil)
	m := newMonitor(node{Name: "书房", Host: "10.0.0.2", Port: 2222})
	opened := false
	tt := ui.NewTester(a.detailPage(m, func() { opened = true }), 390, 900)
	tt.Frame()
	if !tt.HasText("进入终端") || !tt.HasText("10.0.0.2:2222") {
		t.Fatalf("详情页缺内容：%v", tt.Texts())
	}
	m.push(&status.Status{
		Hostname: "pc", Platform: "Windows 11", Arch: "amd64", CPUPercent: 42, CPUCores: 8,
		MemUsed: 4 << 30, MemTotal: 16 << 30, Procs: 300,
		Disks:    []status.Disk{{Path: "C:", Used: 50 << 30, Total: 100 << 30}},
		Sessions: []status.Session{{Name: "main", Clients: 1, Cols: 80, Rows: 24}},
		Time:     time.Now(),
	})
	m.push(&status.Status{Hostname: "pc", Platform: "Windows 11", Arch: "amd64", CPUPercent: 42, CPUCores: 8,
		MemUsed: 4 << 30, MemTotal: 16 << 30, Procs: 300,
		Disks:    []status.Disk{{Path: "C:", Used: 50 << 30, Total: 100 << 30}},
		Sessions: []status.Session{{Name: "main", Clients: 1, Cols: 80, Rows: 24}},
		Time:     time.Now().Add(2 * time.Second)})
	tt.Frame()
	for _, want := range []string{"pc", "Windows 11", "42%", "25%", "C:", "main", "CPU", "网络", "进入终端"} {
		if !tt.HasText(want) {
			t.Errorf("详情页没有 %q：%v", want, tt.Texts())
		}
	}
	_ = tt.Image()
	tt.Click("进入终端")
	if !opened {
		t.Error("点「进入终端」没反应")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("没跟踪的 signal 读取：%v", u)
	}
}

func TestLiveSummary(t *testing.T) {
	n := node{Name: "一台很长的工作电脑名称-0123456789", Host: "10.0.0.1", Port: 2222}
	a := newApp([]node{n}, nil)
	tt := ui.NewTester(a.view, 320, 600)
	tt.Frame()
	m := a.monitorFor(n)
	start := time.Now()
	m.push(&status.Status{Time: start, NetRx: 600})
	tt.Frame()
	if !tt.HasText("1 / 1 在线") || download.reading(m)() != "—" {
		t.Fatal(tt.Texts())
	}
	m.push(&status.Status{Time: start.Add(2 * time.Second), NetRx: 2648})
	tt.Frame()
	if historyLabel(m.hist.Peek()) != "2 秒前" || download.reading(m)() != "1.0 KB/s" {
		t.Fatal(m.hist.Peek())
	}
	m.fail("离线")
	tt.Frame()
	if !tt.HasText("0 / 1 在线") || !tt.HasText("上次更新") {
		t.Fatal(tt.Texts())
	}
	m.push(&status.Status{Time: start.Add(time.Minute)})
	tt.Frame()
	if len(m.hist.Peek()) != 1 {
		t.Fatal("不能跨断线时间绘制连续曲线")
	}
}
