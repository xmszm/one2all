package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"one2all/core/mesh"
	"one2all/core/online"
	"one2all/core/status"
)

func TestConnectionIssuesAreActionable(t *testing.T) {
	for _, tc := range []struct {
		err   error
		label string
	}{
		{fmt.Errorf("%w: %w", mesh.ErrExchange, context.DeadlineExceeded), "协商超时"},
		{fmt.Errorf("%w: %w", mesh.ErrExchange, online.ErrOffline), "电脑未上线"},
		{fmt.Errorf("%w: %w", online.ErrOpenRoute, context.DeadlineExceeded), "寻址失败"},
		{fmt.Errorf("%w: %w", online.ErrAnswer, context.DeadlineExceeded), "电脑未响应"},
		{fmt.Errorf("%w: %w", mesh.ErrConnectivity, context.DeadlineExceeded), "直连失败"},
		{errSSHHandshake, "SSH 未连接"}, {fatalError{errHostMismatch}, "指纹变化"}, {fatalError{errMissingBinding}, "授权不可用"},
		{mesh.ErrCandidates, "网络地址不可用"}, {online.ErrDenied, "身份校验失败"}, {online.ErrBusy, "服务繁忙"},
	} {
		label, hint := connectionIssue(fmt.Errorf("sensitive-data: %w", tc.err))
		if label != tc.label || hint == "" || strings.Contains(hint, "sensitive-data") {
			t.Fatal(label, hint)
		}
	}
	n := node{Name: "测试电脑", HostKey: "pin", P2P: true, V3: true, Hub: online.DefaultHub}
	a := newApp([]node{n}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	m := a.monitorFor(n)
	label, hint := connectionIssue(mesh.ErrConnectivity)
	m.fail(label)
	m.issue.Set(hint)
	tt.Advance(time.Second)
	if !tt.HasText(label) || tt.HasText("连接异常") || tt.HasText("在线 · ") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "监控 测试电脑")
	if !tt.HasText(hint) {
		t.Fatal(tt.Texts())
	}
	m.push(&status.Status{Time: time.Now()})
	tt.Advance(time.Second)
	if tt.HasText(hint) || !m.online.Peek() {
		t.Fatal("stale failure")
	}
}
func TestDialV3CanceledAndWrongIdentity(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := dialV3(ctx, mesh.Options{LoopbackOnly: true}, online.Direct{}, "unknown"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := dialV3(t.Context(), mesh.Options{LoopbackOnly: true}, online.Direct{}, "unknown"); !errors.Is(err, online.ErrDenied) {
		t.Fatal(err)
	}
}

func TestPeerProbeDoesNotReplaceMonitor(t *testing.T) {
	n := node{Name: "PC", HostKey: "pin", Hub: online.DefaultHub, P2P: true, V3: true}
	m := newMonitor(n)
	m.route.Set(directRoute)
	m.push(&status.Status{Time: time.Now()})
	started := make(chan struct{}, 1)
	stopped := make(chan struct{})
	test := func(ctx context.Context, target node) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		close(stopped)
		return "", ctx.Err()
	}
	tt := ui.NewTester(func() { peerProbe(m, test) }, 390, 380)
	defer tt.Close()
	tt.Frame()
	press(t, tt, "测试 P2P 直连")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	press(t, tt, "取消测试")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("not canceled")
	}
	tt.Advance(time.Second)
	if !tt.HasText("已取消") || !m.online.Peek() || m.route.Peek() != directRoute || len(tt.OwnedWrites())+len(tt.Untracked()) > 0 {
		t.Fatal(tt.Texts())
	}
}

func TestV3RetryOnlyForQUICPath(t *testing.T) {
	for _, tc := range []struct {
		e     error
		calls int
	}{{mesh.ErrQUICPath, 2}, {online.ErrDenied, 1}, {online.ErrInvalid, 1}, {mesh.ErrExchange, 1}, {errors.Join(mesh.ErrQUICPath, online.ErrDenied), 1}, {errors.Join(mesh.ErrQUICPath, online.ErrInvalid), 1}, {mesh.ErrConnectivity, 1}} {
		calls := 0
		_, e := dialPreferred(t.Context(), mesh.Options{}, func(o mesh.Options) (net.Conn, error) {
			calls++
			if o.PreferQUIC != (calls == 1) || !o.IPv4Only {
				t.Fatal("bad transport preference")
			}
			if calls == 1 {
				return nil, tc.e
			}
			return nil, mesh.ErrUnavailable
		})
		if e == nil || calls != tc.calls {
			t.Fatal(tc.e, calls)
		}
	}
}

func TestPeerProbeShowsSelectedEngine(t *testing.T) {
	m := newMonitor(node{Name: "PC", HostKey: "pin", V3: true, P2P: true, Hub: online.DefaultHub})
	m.route.Set(directRoute)
	tt := ui.NewTester(func() { peerProbe(m, func(context.Context, node) (string, error) { return quicRoute, nil }) }, 390, 380)
	defer tt.Close()
	tt.Frame()
	press(t, tt, "测试 P2P 直连")
	for until := time.Now().Add(time.Second); !tt.HasText(quicRoute) && time.Now().Before(until); {
		tt.Frame()
	}
	if !tt.HasText(quicRoute) || tt.HasText(online.DefaultHub) || m.route.Peek() != directRoute || len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Texts())
	}
}
