package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"one2all/core/online"
)

func TestSignalDefaultsAreInvitationOnly(t *testing.T) {
	old := node{Name: "原电脑", HostKey: "pin", Hub: "https://first.test", V3: true, P2P: true, Host: "10.0.0.1", Port: 2222}
	a := newApp([]node{old}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.open(old, "")
	r := a.active.Peek()
	defer r.close()
	m := a.monitors[old.id()]
	if a.network.preferred.Peek().endpoint() != online.DefaultHub {
		t.Fatal("wrong default")
	}
	if err := a.saveDefault(signalDefault{Custom: true, Address: "https://Other.test/"}); err != nil {
		t.Fatal(err)
	}
	if r.device != old || m.node() != old || a.nodes.Peek()[0] != old || a.active.Peek() != r || r.closed {
		t.Fatal("existing route or session changed")
	}
	a.moveSignal(old.id())
	want := old
	want.Hub = "https://other.test"
	if r.device != want || m.node() != want || a.nodes.Peek()[0] != want || r.closed {
		t.Fatal("explicit move failed")
	}
	a.remember(node{Name: "pc", HostKey: old.HostKey, Host: "10.0.0.8", Port: 2222})
	if !r.device.V3 || r.device.Hub != want.Hub {
		t.Fatal("LAN update dropped binding")
	}
	for _, bad := range []string{"http://insecure", "https://user:pass@hub.test", "wss://bad", "https://bad.test/?key=a", ""} {
		if a.saveDefault(signalDefault{Custom: true, Address: bad}) == nil || a.network.preferred.Peek().endpoint() != want.Hub {
			t.Fatal("invalid default accepted")
		}
	}
}
func TestSignalSettings(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	n := a.network
	n.check = func(_ context.Context, addr string) error {
		if addr != "https://example.test" {
			return errors.New("wrong endpoint")
		}
		return nil
	}
	press(t, tt, "设置")
	press(t, tt, "连接设置")
	press(t, tt, "自定义")
	press(t, tt, "自定义地址")
	tt.Type("https://Example.test")
	tt.Frame()
	press(t, tt, "测试并保存")
	for limit := time.Now().Add(time.Second); a.router.Path() != "/" && time.Now().Before(limit); {
		tt.Frame()
	}
	tt.Advance(time.Second)
	if a.router.Path() != "/" || n.preferred.Peek().endpoint() != "https://example.test" {
		t.Fatal(tt.Texts())
	}
	a.openAdd()
	tt.Advance(time.Second)
	if n.mode.Peek() != 1 || n.address.Peek() != "https://example.test" || !tt.HasText("生成在线邀请") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "取消")
	press(t, tt, "连接设置")
	press(t, tt, "默认")
	press(t, tt, "保存设置")
	if n.preferred.Peek().Custom || n.preferred.Peek().endpoint() != online.DefaultHub {
		t.Fatal("restore lost default")
	}
	a.openAdd()
	tt.Advance(time.Second)
	if n.address.Peek() != online.DefaultHub || tt.HasText("自定义地址") || tt.HasText("密码") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "取消")
	if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func TestSignalCancelDoesNotSave(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	started, stopped := make(chan struct{}), make(chan struct{})
	a.network.check = func(ctx context.Context, _ string) error { close(started); <-ctx.Done(); close(stopped); return nil }
	press(t, tt, "设置")
	press(t, tt, "连接设置")
	press(t, tt, "自定义")
	press(t, tt, "自定义地址")
	tt.Type("https://demo.test")
	press(t, tt, "测试并保存")
	// Cancellation before withWakeRetry enters the check is also valid, but
	// this test specifically needs an in-flight call to return a late result.
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("check did not start")
	}
	press(t, tt, "取消测试")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("check not canceled")
	}
	tt.Advance(time.Second)
	if a.network.preferred.Peek().Custom || a.router.Path() != "/signaling" {
		t.Fatal("late result applied")
	}
}
func TestSignalFailedTestPreservesSelection(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	current := signalDefault{Custom: true, Address: "https://old.test"}
	a.network.preferred.Set(current)
	a.network.check = func(context.Context, string) error { return errors.New("not available") }
	press(t, tt, "设置")
	press(t, tt, "连接设置")
	press(t, tt, "测试并保存")
	for limit := time.Now().Add(time.Second); !tt.HasText("无法连接") && time.Now().Before(limit); {
		tt.Frame()
	}
	if !tt.HasText("无法连接") || a.network.preferred.Peek() != current || a.router.Path() != "/signaling" {
		t.Fatal(tt.Texts())
	}
}
