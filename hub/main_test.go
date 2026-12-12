package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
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
