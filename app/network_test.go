package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"one2all/core/mesh"
	"one2all/core/online"
	"one2all/core/status"
)

func TestNetworkIdentityKeepsRooms(t *testing.T) {
	n := node{Name: "我的别名", HostKey: "PIN-A", Pinned: true, LastUsed: 43, Host: "10.0.0.2", Port: 2222}
	a := newApp([]node{n, {HostKey: n.HostKey, Host: "10.0.0.3", Port: 2222}}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Advance(time.Second)
	a.open(n, "")
	r := a.active.Peek()
	defer r.close()
	m := a.monitors[n.id()]
	a.remember(node{Name: "PC", HostKey: n.HostKey, Hub: "https://hub.test", P2P: true})
	if len(a.nodes.Peek()) != 1 || r.device.Hub == "" || r.device.Host != n.Host || r.device.Name != n.Name || !r.device.Pinned || r.device.LastUsed != 43 {
		t.Fatal(a.nodes.Peek())
	}
	a.remember(node{Name: "PC", HostKey: n.HostKey, Host: "10.0.0.8", Port: 2222})
	if r.device.Hub == "" || !r.device.P2P || r.device.Host != "10.0.0.8" || a.findRoom(n, "main") != r || a.monitors[n.id()] != m {
		t.Fatal("lost identity")
	}
	a.remember(node{Name: "other", HostKey: "PIN-B", Host: "10.0.0.8", Port: 2222})
	if len(a.nodes.Peek()) != 2 || a.nodes.Peek()[1].Hub != "" {
		t.Fatal("reused IP inherited route")
	}
}
func TestOnlineSheet(t *testing.T) {
	a := newApp(nil, nil)
	n := a.network
	n.mode.Set(1)
	n.admin.Set("SHA256:test")
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.adding.Set(true)
	tt.Advance(time.Second)
	if !tt.HasText("跨网络") || !tt.HasText("生成在线邀请") || tt.HasText("改用地址和配对码") {
		t.Fatal(tt.Texts())
	}
	if !tt.HasText("一次配对，无需账号") || !tt.HasText("不中继") || tt.HasText("Cloudflare STUN") || tt.HasText(online.DefaultHub) || tt.HasText("尝试 P2P 直连") {
		t.Fatal(tt.Texts())
	}
	n.address.Set("http://hub.test")
	press(t, tt, "生成在线邀请")
	if a.linkErr.Peek() == "" || n.busy.Peek() {
		t.Fatal("insecure URL")
	}
	a.linkErr.Set("")
	n.busy.Set(true)
	n.address.Set(online.DefaultHub)
	n.wake = make(chan struct{}, 1)
	a.linkCmd.Set("one2all pair K7M4D9")
	tt.Advance(time.Second)
	press(t, tt, "复制短命令")
	if tt.Clipboard() != "one2all K7M4D9" || !tt.HasText("再次复制短命令") || !tt.HasText("one2all K7M4D9") || tt.HasText("one2all pair") {
		t.Fatal("wrong clipboard")
	}
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	tt.Advance(time.Second)
	if len(n.wake) != 1 || !a.adding.Peek() || a.linkCmd.Peek() != "one2all pair K7M4D9" || tt.Clipboard() != "one2all K7M4D9" || a.linkErr.Peek() != "" {
		t.Fatal("lost invitation on foreground")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n.cancel = cancel
	press(t, tt, "取消")
	if !errors.Is(ctx.Err(), context.Canceled) || len(a.nodes.Peek()) > 0 {
		t.Fatal("pending invitation leaked")
	}
	if len(tt.Untracked()) > 0 || len(tt.OwnedWrites()) > 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func TestNoSignalingWithUnpinnedOrPassword(t *testing.T) {
	for _, n := range []node{{Hub: "https://hub.test"}, {HostKey: "pin", Hub: "https://hub.test"}} {
		code := ""
		if n.HostKey != "" {
			code = "123456"
		}
		if _, _, err := dial(context.Background(), n, code, nil); !errors.Is(err, online.ErrDenied) {
			t.Fatal(err)
		}
	}
}

func TestReconnectKeepsSessionOrigin(t *testing.T) {
	n := node{Host: "10.0.0.1", Port: 2222, HostKey: "pin", Hub: "https://hub.test"}
	if sessionTarget(n, "") != n {
		t.Fatal("first dial should allow both routes")
	}
	lan, peer := sessionTarget(n, directRoute), sessionTarget(n, peerRoute)
	if lan.Hub != "" || lan.Host != n.Host || peer.Host != "" || peer.Hub != n.Hub || lan.id() != peer.id() {
		t.Fatal("a reconnect could switch shells")
	}
}

func TestDirectDialPinAndPriority(t *testing.T) {
	signer := func() ssh.Signer {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	host, phone := signer(), signer()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(phone.PublicKey()) {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(host)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for range 2 {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.SetDeadline(time.Now().Add(4 * time.Second))
			server, _, _, e := ssh.NewServerConn(c, cfg)
			if e == nil {
				server.Wait()
			}
			c.Close()
		}
	}()
	n := node{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, HostKey: ssh.FingerprintSHA256(host.PublicKey()), Hub: "invalid"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, fp, err := dial(ctx, n, "", phone)
	if err != nil {
		t.Fatal(err)
	}
	if fp != n.HostKey || connectionRoute(c) != directRoute {
		t.Fatal("LAN was not preferred")
	}
	c.Close()
	n.HostKey = "different"
	_, _, err = dial(ctx, n, "", phone)
	var fatal fatalError
	if !errors.As(err, &fatal) {
		t.Fatal("host mismatch must not fall back", err)
	}
}

func TestPeerCommandInstallsMatchingNode(t *testing.T) {
	a := newApp(nil, nil)
	n := a.network
	n.mode.Set(1)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.adding.Set(true)
	n.busy.Set(true)
	cmd := "one2all pair o2p3:ABCDEFGHIJKLMNOPQRSTUA"
	a.linkCmd.Set(cmd)
	tt.Advance(time.Second)
	press(t, tt, "复制一键安装并配对")
	if got := tt.Clipboard(); got != quickInstall(cmd, 0) || len(got) >= len(installCommand(cmd, 0)) {
		t.Fatal("first install regression", len(got))
	}
	press(t, tt, "复制双重校验命令")
	if tt.Clipboard() != installCommand(cmd, 0) || !tt.HasText("Mac / Linux") || installCommand(cmd, 0) == "" || installCommand(cmd+";", 2) != "" {
		t.Fatal("wrong experimental installer")
	}
}

func TestSignalFailureRetriesPairedLANOnly(t *testing.T) {
	key := func() ssh.Signer {
		_, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		k, e := ssh.NewSignerFromKey(priv)
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	host, admin := key(), key()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if ssh.FingerprintSHA256(k) != ssh.FingerprintSHA256(admin.PublicKey()) {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(host)
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	first := make(chan struct{})
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		c.Close()
		close(first)
		c, e = ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		sc, _, _, e := ssh.NewServerConn(c, cfg)
		if e == nil {
			sc.Wait()
		}
	}()
	n := node{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Hub: "https://hub.test", HostKey: ssh.FingerprintSHA256(host.PublicKey()), P2P: true}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := 0
	peer := func(context.Context) (net.Conn, error) {
		calls++
		select {
		case <-first:
		case <-ctx.Done():
			t.Fatal("LAN not attempted first")
		}
		return nil, context.DeadlineExceeded
	}
	cl, _, err := dialRoutes(ctx, n, "", admin, peer)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if calls != 1 || connectionRoute(cl) != directRoute {
		t.Fatal("wrong fallback")
	}
	n.Host = ""
	n.Port = 0
	if c, _, err := dialRoutes(ctx, n, "", admin, peer); c != nil || !errors.Is(err, mesh.ErrUnavailable) || calls != 2 {
		t.Fatal("no direct path should fail", err)
	}
	n.P2P = false
	if _, _, e := dialRoutes(ctx, n, "", admin, peer); e == nil || calls != 2 {
		t.Fatal("legacy record started P2P without new consent")
	}
}

func TestV3DiscoveredAddressIsTransient(t *testing.T) {
	n := node{Name: "办公电脑", HostKey: "pinned", Hub: online.DefaultHub, P2P: true, V3: true}
	a := newApp([]node{n}, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	m := a.monitorFor(n)
	m.route.Set(directRoute)
	m.localAddr.Set("192.168.4.9:2222")
	m.push(&status.Status{Time: time.Now()})
	tt.Advance(time.Second)
	if !tt.HasText("局域网直连") || !tt.HasText("192.168.4.9:2222") || tt.HasText("信令 · ") || m.node().Host != "" || a.nodes.Peek()[0].Host != "" {
		t.Fatal("discovered address persisted or mislabelled", tt.Texts())
	}
	m.fail("离线")
	tt.Advance(time.Second)
	if m.localAddr.Peek() != "" || tt.HasText("192.168.4.9:2222") {
		t.Fatal("stale LAN endpoint")
	}
	called := false
	_, err := localOrPeer(t.Context(), online.Binding{}, func() (net.Conn, error) { called = true; return nil, nil })
	if !errors.Is(err, online.ErrDenied) || called {
		t.Fatal("invalid binding tried another route")
	}
}
