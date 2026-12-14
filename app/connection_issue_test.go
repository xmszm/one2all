package main

import (
	"context"
	"errors"
	"fmt"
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
		{fmt.Errorf("%w: %w", mesh.ErrExchange, context.DeadlineExceeded), "信令超时"},
		{fmt.Errorf("%w: %w", mesh.ErrExchange, online.ErrOffline), "电脑未上线"},
		{fmt.Errorf("%w: %w", mesh.ErrConnectivity, context.DeadlineExceeded), "直连失败"},
		{errSSHHandshake, "SSH 未连接"}, {fatalError{errHostMismatch}, "指纹变化"}, {fatalError{errMissingBinding}, "授权不可用"},
		{mesh.ErrCandidates, "网络地址不可用"}, {online.ErrDenied, "身份校验失败"}, {online.ErrBusy, "信令繁忙"},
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
