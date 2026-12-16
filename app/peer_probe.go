package main

import (
	"context"
	"fmt"
	"net"
	"time"

	"one2all/core/mesh"
	"one2all/core/online"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A deliberately independent, pinned SSH handshake. Do not reuse a pooled
// LAN connection, change device routes, open a shell or run any commands.
func checkPeer(ctx context.Context, n node) (string, error) {
	if !n.V3 || !n.P2P || n.HostKey == "" {
		return "", online.ErrDenied
	}
	signer, err := clientSigner()
	if err != nil {
		return "", errPhoneKey
	}
	service, err := n.provider(signer)
	if err != nil {
		return "", err
	}
	direct, ok := service.(online.Direct)
	if !ok {
		return "", online.ErrDenied
	}
	n.Host = ""
	n.Port = 0
	cl, _, err := dialRoutes(ctx, n, "", signer, func(ctx context.Context) (net.Conn, error) {
		return dialV3(ctx, mesh.Options{STUN: mesh.PublicSTUN}, direct, n.HostKey)
	})
	if err != nil {
		return "", err
	}
	defer cl.Close()
	return connectionRoute(cl), nil
}
func peerProbe(m *monitor, check func(context.Context, node) (string, error)) {
	c := ui.Current()
	busy := ui.NewSignal(false)
	msg := ui.NewSignal("")
	var cancel context.CancelFunc
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Button(func() string {
		if busy.Get() {
			return "取消测试"
		}
		return "测试 P2P 直连"
	}).Style(s.Width(s.Fill), s.Height(44)).OnClick(func() {
		if busy.Peek() {
			cancel()
			busy.Set(false)
			msg.Set("已取消")
			return
		}
		target := m.node()
		ctx, stop := context.WithTimeout(context.Background(), dialLimit)
		cancel = stop
		busy.Set(true)
		msg.Set("正在测试跨网连接和设备身份…")
		go func() {
			start := time.Now()
			route, err := check(ctx, target)
			elapsed := time.Since(start).Round(time.Millisecond)
			c.Post(func() {
				if ctx.Err() == context.Canceled {
					return
				}
				stop()
				busy.Set(false)
				if target.id() != m.node().id() || target.Hub != m.node().Hub {
					msg.Set("设备已变化，请重新测试")
					return
				}
				if err != nil {
					label, hint := connectionIssue(err)
					msg.Set(label + " · " + hint)
					return
				}
				msg.Set(fmt.Sprintf("%s · 身份验证通过 · 建连耗时 %s", route, elapsed))
			})
		}()
	})
	ui.Text(func() string {
		if msg.Get() != "" {
			return msg.Get()
		}
		return "独立测试，不影响当前会话。验证跨网请用手机移动数据。"
	}).Style(secondary, s.BreakAll(true))
}
