package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

func signer(t *testing.T) ssh.Signer {
	t.Helper()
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
func fixture(t *testing.T) (context.Context, online.Client, online.Client) {
	t.Helper()
	admin := signer(t)
	s := httptest.NewTLSServer(newHub(ssh.FingerprintSHA256(admin.PublicKey())))
	t.Cleanup(s.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	return ctx, online.Client{Hub: s.URL, Key: admin, HTTP: s.Client()}, online.Client{Hub: s.URL, Key: signer(t), HTTP: s.Client()}
}
func enroll(t *testing.T, ctx context.Context, admin, pc online.Client, allow bool) online.Grant {
	t.Helper()
	type result struct {
		g   online.Grant
		err error
	}
	cmd := make(chan string, 1)
	done := make(chan result, 1)
	go func() {
		g, e := admin.Invite(ctx, func(s string) { cmd <- s }, func(_ context.Context, g online.Grant) bool {
			return allow && g.HostID() == ssh.FingerprintSHA256(pc.Key.PublicKey())
		})
		done <- result{g, e}
	}()
	var invite online.Invitation
	select {
	case s := <-cmd:
		var err error
		invite, err = online.Parse(strings.TrimPrefix(s, "one2all join "))
		if err != nil {
			t.Fatal(err)
		}
	case r := <-done:
		t.Fatal(r.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	g, err := pc.Join(ctx, invite, "工作站")
	r := <-done
	if !allow {
		if err == nil || r.err == nil {
			t.Fatal("denied join succeeded")
		}
		return online.Grant{}
	}
	if err != nil || r.err != nil || g != r.g || !g.Valid() {
		t.Fatal(err, r.err)
	}
	if _, err = pc.Join(ctx, invite, "重放"); !errors.Is(err, online.ErrInvalid) {
		t.Fatalf("replay: %v", err)
	}
	return g
}
func TestDenied(t *testing.T) {
	ctx, admin, pc := fixture(t)
	enroll(t, ctx, admin, pc, false)
	if _, err := pc.List(ctx); !errors.Is(err, online.ErrDenied) {
		t.Fatal(err)
	}
}
func TestRelay(t *testing.T) {
	ctx, admin, pc := fixture(t)
	g := enroll(t, ctx, admin, pc, true)
	if _, err := admin.Dial(ctx, g.HostID()); !errors.Is(err, online.ErrOffline) {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if ssh.FingerprintSHA256(key) != g.AdminID() {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(pc.Key)
	hostCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- pc.Serve(hostCtx, g, func(n net.Conn) {
			conn, channels, reqs, err := ssh.NewServerConn(n, cfg)
			if err != nil {
				return
			}
			defer conn.Close()
			go ssh.DiscardRequests(reqs)
			for ch := range channels {
				if ch.ChannelType() != "test" {
					ch.Reject(ssh.UnknownChannelType, "test only")
					continue
				}
				c, req, err := ch.Accept()
				if err != nil {
					return
				}
				go ssh.DiscardRequests(req)
				io.Copy(c, c)
				c.Close()
			}
		})
	}()
	for {
		list, err := admin.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 1 && list[0] == g {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := pc.Dial(ctx, g.HostID()); !errors.Is(err, online.ErrDenied) {
		t.Fatal("foreign dial", err)
	}
	for range 2 {
		n, err := admin.Dial(ctx, g.HostID())
		if err != nil {
			t.Fatal(err)
		}
		cc, ch, req, err := ssh.NewClientConn(n, "hub:443", &ssh.ClientConfig{User: "test", Auth: []ssh.AuthMethod{ssh.PublicKeys(admin.Key)}, HostKeyCallback: ssh.FixedHostKey(pc.Key.PublicKey())})
		if err != nil {
			t.Fatal(err)
		}
		client := ssh.NewClient(cc, ch, req)
		defer client.Close()
		stream, requests, err := client.OpenChannel("test", nil)
		if err != nil {
			t.Fatal(err)
		}
		go ssh.DiscardRequests(requests)
		payload := strings.Repeat("hello", 32768)
		go io.WriteString(stream, payload)
		b := make([]byte, len(payload))
		if _, err := io.ReadFull(stream, b); err != nil || string(b) != payload {
			t.Fatal("relay data", err)
		}
		stream.Close()
	}
	stop()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("node remained online")
	}
}

func TestCancelDuringApproval(t *testing.T) {
	ctx, admin, pc := fixture(t)
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := make(chan string, 1)
	pending := make(chan struct{})
	finished := make(chan error, 2)
	go func() {
		_, err := admin.Invite(wait, func(s string) { cmd <- s }, func(ctx context.Context, _ online.Grant) bool { close(pending); <-ctx.Done(); return true })
		finished <- err
	}()
	var i online.Invitation
	select {
	case s := <-cmd:
		var err error
		i, err = online.Parse(strings.TrimPrefix(s, "one2all join "))
		if err != nil {
			t.Fatal(err)
		}
	case err := <-finished:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { _, err := pc.Join(ctx, i, "PC"); finished <- err }()
	select {
	case <-pending:
		cancel()
	case err := <-finished:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for range 2 {
		select {
		case err := <-finished:
			if err == nil {
				t.Fatal("approval survived cancellation")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if _, err := pc.Join(ctx, i, "PC"); !errors.Is(err, online.ErrInvalid) {
		t.Fatal("reused cancelled invite", err)
	}
}
