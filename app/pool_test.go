package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedTransport(t *testing.T) {
	key := func() ssh.Signer {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		s, e := ssh.NewSignerFromKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	phone, pc := key(), key()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) { return &ssh.Permissions{}, nil }}
	cfg.AddHostKey(pc)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		_, chans, requests, e := ssh.NewServerConn(c, cfg)
		if e != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for next := range chans {
			ch, r, e := next.Accept()
			if e != nil {
				return
			}
			go ssh.DiscardRequests(r)
			go func() { defer ch.Close(); buf := make([]byte, 16); n, _ := ch.Read(buf); ch.Write(buf[:n]) }()
		}
	}()
	n := node{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, HostKey: ssh.FingerprintSHA256(pc.PublicKey()), Hub: "mqtts://broker.test:8883", P2P: true}
	if sessionTarget(n, directRoute) != n || sessionTarget(n, peerRoute) != n {
		t.Fatal("unified node must allow both routes")
	}
	var calls atomic.Int32
	p := clientPool{connect: func(c context.Context, n node, code string, s ssh.Signer) (*ssh.Client, string, error) {
		calls.Add(1)
		return dial(c, n, code, s)
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, _, release, e := p.acquire(ctx, n, "", phone)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	second, _, done, e := p.acquire(ctx, n, "", phone)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	if first != second || calls.Load() != 1 {
		t.Fatal("not reused")
	}
	child, stop := context.WithCancel(ctx)
	_, finish, e := sessionWithContext(child, first)
	if e != nil {
		t.Fatal(e)
	}
	stop()
	finish()
	release()
	ch, _, e := second.OpenChannel("session", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ch.Write([]byte("test")); e != nil {
		t.Fatal(e)
	}
	b := make([]byte, 4)
	if _, e = ch.Read(b); e != nil || string(b) != "test" {
		t.Fatal(e)
	}
	ch.Close()
	done()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("not released")
	}
}
func TestMQTTForm(t *testing.T) {
	a := newApp(nil, nil)
	n := a.network
	n.mode.Set(2)
	n.admin.Set("SHA256:TEST")
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.adding.Set(true)
	tt.Advance(time.Second)
	if !tt.HasText("MQTT 长期授权") || !tt.HasText("生成在线邀请") || tt.HasText("Hub 地址") {
		t.Fatal(tt.Texts())
	}
	n.mqtt.address.Set("mqtt://unsafe")
	n.mqtt.password.Set("local-only")
	press(t, tt, "生成在线邀请")
	if a.linkErr.Peek() == "" || n.busy.Peek() {
		t.Fatal("accepted invalid address")
	}
	press(t, tt, "取消")
	if n.mqtt.password.Peek() != "" || len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal("form lifetime")
	}
}
