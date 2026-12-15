package main

import (
	"context"
	"github.com/egoist/mygo/ui"
	"one2all/core/online"
	"one2all/core/status"
	"one2all/core/version"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestDesktopUpdateConfirmation(t *testing.T) {
	m := newMonitor(node{Name: "电脑", V3: true, HostKey: "pin", Hub: online.DefaultHub})
	m.push(&status.Status{Version: "v0.8.5", ManagedUpdate: true})
	calls := make(chan string, 4)
	tt := ui.NewTester(func() {
		desktopVersions(m, func(_ context.Context, _ node, tag string) (version.Upgrade, error) {
			calls <- tag
			code := "available"
			if tag != "" {
				code = "restarting"
			}
			return version.Upgrade{Running: "v0.8.5", Target: "v0.10.0", Result: code}, nil
		})
	}, 390, 810)
	defer tt.Close()
	tt.Frame()
	wait := func(s string) {
		t.Helper()
		for limit := time.Now().Add(time.Second); !tt.HasText(s) && time.Now().Before(limit); {
			tt.Frame()
		}
		if !tt.HasText(s) {
			t.Fatal(tt.Texts())
		}
	}
	press(t, tt, "检查更新")
	wait("升级电脑端")
	if <-calls != "" {
		t.Fatal("applied before confirmation")
	}
	press(t, tt, "升级电脑端")
	press(t, tt, "取消")
	if len(calls) > 0 {
		t.Fatal("cancelled")
	}
	press(t, tt, "升级电脑端")
	press(t, tt, "确认升级")
	wait("等待确认运行版本")
	if <-calls != "v0.10.0" || tt.HasText("已升级至") {
		t.Fatal("unverified result")
	}
	m.fail("重连中")
	tt.Frame()
	m.push(&status.Status{Version: "v0.10.0", ManagedUpdate: true})
	wait("已升级至 v0.10.0")
	if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func TestDefaultServiceNotInUI(t *testing.T) {
	n := node{Name: "办公电脑", V3: true, P2P: true, Hub: online.DefaultHub, HostKey: "pin"}
	a := newApp([]node{n}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	check := func() {
		t.Helper()
		tt.Advance(time.Second)
		for _, text := range tt.Texts() {
			for _, x := range []string{strings.TrimPrefix(online.DefaultHub, "https://"), "Cloudflare STUN", "信令"} {
				if strings.Contains(text, x) {
					t.Fatal("address or service label visible")
				}
			}
		}
	}
	check()
	press(t, tt, "监控 办公电脑")
	check()
	m := a.monitors[n.id()]
	m.push(&status.Status{Version: "v0.8.4"})
	check()
	if tt.HasText("检查更新") || !tt.HasText("旧版") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "返回设备")
	a.openAdd()
	check()
	press(t, tt, "取消")
	press(t, tt, "设置")
	check()
	press(t, tt, "连接设置")
	check()
	press(t, tt, "自定义")
	check()
}
func TestSSHLatencyReportsPeak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		i := 0
		monitorLatency(ctx, func() error { time.Sleep([]time.Duration{900, 28, 32}[i] * time.Millisecond); i++; return nil }, func(median, peak time.Duration) {
			if millis(median) != "32 ms" || millis(peak) != "900 ms" {
				t.Fatal(median, peak)
			}
			cancel()
		})
		if i != 3 {
			t.Fatal(i)
		}
	})
}

func TestDesktopUpdateWithRunningTerminal(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		m := newMonitor(node{Name: "电脑", V3: true, HostKey: "pin", Hub: online.DefaultHub})
		m.push(&status.Status{Version: "v0.8.6", PersistentHost: hosted, ManagedUpdate: true, Sessions: []status.Session{{Name: "work"}}})
		applied := make(chan string, 1)
		tt := ui.NewTester(func() {
			desktopVersions(m, func(_ context.Context, _ node, tag string) (version.Upgrade, error) {
				r := version.Upgrade{Running: "v0.8.6", Target: "v0.8.7", Result: "available"}
				if tag != "" {
					applied <- tag
					r.Result = "restarting"
				}
				return r, nil
			})
		}, 390, 810)
		defer tt.Close()
		tt.Frame()
		press(t, tt, "检查更新")
		for end := time.Now().Add(time.Second); !tt.HasText("升级电脑端") && time.Now().Before(end); {
			tt.Frame()
		}
		press(t, tt, "升级电脑端")
		if tt.HasText("终端里的程序会继续运行") != hosted {
			t.Fatal(tt.Texts())
		}
		press(t, tt, "确认升级")
		if hosted {
			select {
			case tag := <-applied:
				if tag != "v0.8.7" {
					t.Fatal(tag)
				}
			case <-time.After(time.Second):
				t.Fatal("upgrade skipped")
			}
		} else if !tt.HasText("首次迁移") || len(applied) != 0 {
			t.Fatal(tt.Texts())
		}
	}
}
