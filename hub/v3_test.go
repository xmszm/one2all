package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/mesh"
	"one2all/core/online"
)

func serviceV3(t *testing.T) (*rendezvous, *httptest.Server) {
	t.Helper()
	h := newRendezvous()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	return h, s
}
func v3client(t *testing.T, s *httptest.Server) online.Client {
	return online.Client{Hub: s.URL, HTTP: s.Client(), Key: signer(t)}
}
func enrollV3(t *testing.T, ctx context.Context, phone, pc online.Client, approve bool) online.Binding {
	t.Helper()
	type result struct {
		b   online.Binding
		err error
	}
	done := make(chan result, 1)
	ready := make(chan string, 1)
	go func() {
		b, e := phone.InviteV3(ctx, func(cmd string) { ready <- cmd }, func(_ context.Context, g online.Grant) bool {
			return approve && g.HostID() == ssh.FingerprintSHA256(pc.Key.PublicKey())
		})
		done <- result{b, e}
	}()
	var cmd string
	select {
	case cmd = <-ready:
	case r := <-done:
		t.Fatal(r.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ticket, e := online.ParseTicket(strings.TrimPrefix(cmd, "one2all pair "))
	if e != nil || ticket.Address != phone.Hub {
		t.Fatal("invalid invite", e)
	}
	var saved online.Binding
	b, e := pc.Pair(ctx, ticket, "工作电脑", func(g online.Grant) bool { return g.AdminID() == ssh.FingerprintSHA256(phone.Key.PublicKey()) }, func(v online.Binding) error { saved = v; return nil })
	r := <-done
	if approve {
		if r.err != nil || e != nil || !r.b.Valid() || r.b != saved || r.b != b || b.Secret == ticket.Secret {
			t.Fatal("pair mismatch", r.err, e)
		}
	} else if e == nil || r.err == nil || saved.Secret != "" {
		t.Fatal("rejected grant persisted")
	}
	if _, e = pc.Pair(ctx, ticket, "again", func(online.Grant) bool { return true }, func(online.Binding) error { t.Fatal("saved replay"); return nil }); !errors.Is(e, online.ErrInvalid) {
		t.Fatal("replay", e)
	}
	return b
}
func waitHosts(t *testing.T, h *rendezvous, count int) {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		h.mu.Lock()
		n := len(h.hosts)
		h.mu.Unlock()
		if n == count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("unexpected registration count", count)
}

const v3SDP = "v=0\r\na=fingerprint:sha-256 aa\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=candidate:1 1 udp 1 127.0.0.1 10000 typ host\r\n"

func TestPublicIsolationAndMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h, s := serviceV3(t)
	phoneA, pcA := v3client(t, s), v3client(t, s)
	phoneB, pcB := v3client(t, s), v3client(t, s)
	if e := phoneA.CheckV3(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e := phoneB.List(ctx); e == nil {
		t.Fatal("public device list")
	}
	enrollV3(t, ctx, phoneA, pcA, false)
	a := enrollV3(t, ctx, phoneA, pcA, true)
	b := enrollV3(t, ctx, phoneB, pcB, true)
	otherPC := v3client(t, s)
	c := enrollV3(t, ctx, phoneA, otherPC, true)
	if a.Secret == b.Secret || a.Secret == c.Secret {
		t.Fatal("reused route")
	}
	register := func(host online.Client, binding online.Binding, tag string) {
		go func() {
			(online.Direct{Client: host, Binding: binding}).Register(ctx, func(_ context.Context, in string, send func(string) error) error {
				return send(in + "a=test:" + tag + "\r\n")
			})
		}()
	}
	register(pcA, a, "A")
	register(pcB, b, "B")
	register(otherPC, c, "C")
	waitHosts(t, h, 3)
	dial := func(client online.Client, binding online.Binding, target string) (string, error) {
		return (online.Direct{Client: client, Binding: binding}).Exchange(ctx, target, v3SDP)
	}
	for _, tc := range []struct {
		phone online.Client
		b     online.Binding
		tag   string
	}{{phoneA, a, "A"}, {phoneB, b, "B"}, {phoneA, c, "C"}} {
		out, e := dial(tc.phone, tc.b, tc.b.Grant.HostID())
		if e != nil || !strings.Contains(out, "a=test:"+tc.tag) {
			t.Fatal("crossed devices", e)
		}
	}
	if _, e := dial(phoneB, a, a.Grant.HostID()); !errors.Is(e, online.ErrDenied) {
		t.Fatal("wrong identity", e)
	}
	if _, e := dial(phoneB, b, a.Grant.HostID()); !errors.Is(e, online.ErrDenied) {
		t.Fatal("wrong target", e)
	}
	wrong := a
	wrong.Secret = online.Nonce()
	if _, e := dial(phoneA, wrong, a.Grant.HostID()); !errors.Is(e, online.ErrOffline) {
		t.Fatal("foreign locator discovered device", e)
	}
	h2, s2 := serviceV3(t)
	phoneA.Hub, phoneA.HTTP = s2.URL, s2.Client()
	pcA.Hub, pcA.HTTP = s2.URL, s2.Client()
	register(pcA, a, "moved")
	waitHosts(t, h2, 1)
	if out, e := dial(phoneA, a, a.Grant.HostID()); e != nil || !strings.Contains(out, "a=test:moved") {
		t.Fatal("migration needed new grant", e)
	}
}
func TestV3P2PAndReconnect(t *testing.T) {
	t.Run("WebRTC", func(t *testing.T) { verifyV3Direct(t, false) })
	t.Run("QUIC", func(t *testing.T) { verifyV3Direct(t, true) })
}
func verifyV3Direct(t *testing.T, preferQUIC bool) {
	ctx, stop := context.WithTimeout(context.Background(), 22*time.Second)
	defer stop()
	h, s := serviceV3(t)
	phone, host := v3client(t, s), v3client(t, s)
	binding := enrollV3(t, ctx, phone, host, true)
	opts := mesh.Options{LoopbackOnly: true, IPv4Only: true, PreferQUIC: preferQUIC}
	client := online.Direct{Client: phone, Binding: binding}
	server := online.Direct{Client: host, Binding: binding}
	for range 2 {
		reg, disconnect := context.WithCancel(ctx)
		done := make(chan error, 1)
		accepted := make(chan net.Conn, 1)
		go func() {
			done <- server.Register(reg, func(setup context.Context, sdp string, send func(string) error) error {
				nc, e := opts.Answer(setup, sdp, send)
				if e == nil {
					accepted <- nc
				}
				return e
			})
		}()
		waitHosts(t, h, 1)
		c, e := opts.Dial(ctx, func(wait context.Context, sdp string) (string, error) {
			return client.Exchange(wait, binding.Grant.HostID(), sdp)
		})
		if e != nil {
			disconnect()
			t.Fatal(e)
		}
		if mesh.IsQUIC(c.RemoteAddr()) != preferQUIC {
			t.Fatal("unexpected transport")
		}
		var peer net.Conn
		select {
		case peer = <-accepted:
		case <-ctx.Done():
			disconnect()
			t.Fatal(ctx.Err())
		}
		disconnect()
		<-done
		waitHosts(t, h, 0)
		c.SetDeadline(time.Now().Add(4 * time.Second))
		peer.SetDeadline(time.Now().Add(4 * time.Second))
		payload := make([]byte, 256<<10)
		rand.Read(payload)
		buf := make([]byte, len(payload))
		go c.Write(payload)
		if _, e = io.ReadFull(peer, buf); e != nil || !bytes.Equal(buf, payload) {
			t.Fatal("data depended on registration", e)
		}
		c.Close()
		peer.Close()
	}
}

func TestCanceledV3InviteAndConcurrentClaim(t *testing.T) {
	ctx, end := context.WithTimeout(context.Background(), 8*time.Second)
	defer end()
	h, s := serviceV3(t)
	phone := v3client(t, s)
	waiting, stop := context.WithCancel(ctx)
	defer stop()
	cmd := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		_, err := phone.InviteV3(waiting, func(v string) { cmd <- v }, func(context.Context, online.Grant) bool { return false })
		done <- err
	}()
	var ticket online.Ticket
	select {
	case v := <-cmd:
		var e error
		ticket, e = online.ParseTicket(strings.TrimPrefix(v, "one2all pair "))
		if e != nil {
			t.Fatal(e)
		}
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	claimed := make(chan struct{}, 2)
	finished := make(chan error, 2)
	pc1, pc2 := v3client(t, s), v3client(t, s)
	for _, pc := range []online.Client{pc1, pc2} {
		go func() {
			_, e := pc.Pair(ctx, ticket, "PC", func(online.Grant) bool { claimed <- struct{}{}; return true }, func(online.Binding) error { return errors.New("unexpected commit") })
			finished <- e
		}()
	}
	invalid := 0
	for range 2 {
		e := <-finished
		if e == nil {
			t.Fatal("unexpected grant")
		}
		if errors.Is(e, online.ErrInvalid) {
			invalid++
		}
	}
	if <-done == nil || len(claimed) != 1 || invalid != 1 {
		t.Fatal("ticket was not single use")
	}
	go func() {
		_, err := phone.InviteV3(waiting, func(v string) { cmd <- v }, func(context.Context, online.Grant) bool { return false })
		done <- err
	}()
	select {
	case <-cmd:
		stop()
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if <-done == nil {
		t.Fatal("canceled invite accepted")
	}
	for until := time.Now().Add(time.Second); time.Now().Before(until); {
		h.mu.Lock()
		n := len(h.invites)
		h.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("abandoned invitation retained")
}
