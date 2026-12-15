package bench

import (
	"context"
	"errors"
	"net"
	"one2all/core/online"
	"strings"
	"testing"
	"time"
)

func TestTransports(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 18*time.Second)
	defer stop()
	var got []Engine
	e := Local(ctx, Profile{RTT: 6 * time.Millisecond, Seed: 5}, 8, func(r Result) {
		got = append(got, r.Engine)
		if r.Samples != 8 || r.Median < 5*time.Millisecond || r.P95 < r.Median || r.WireBytes < 2*payload || r.Dropped != 0 || r.Failure != "" {
			t.Errorf("bad sample %s", r)
		}
	})
	if e != nil || len(got) != 3 {
		t.Fatal(e, got)
	}
}
func TestRejectWrongDescription(t *testing.T) {
	p := path{engine: QUIC, local: true, secret: online.Nonce()}
	cert, e := identity()
	if e != nil {
		t.Fatal(e)
	}
	a, s, e := p.gather(t.Context(), cert.Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if _, e = p.parse(s); e != nil {
		t.Fatal(e)
	}
	if engine, e := engineFor(s); engine != QUIC || e != nil {
		t.Fatal("lost protocol")
	}
	for _, bad := range []string{strings.ReplaceAll(s, "QUIC", "KCP"), strings.Replace(s, "a=fingerprint:sha-256 ", "a=fingerprint:sha-256 00", 1), strings.ReplaceAll(s, " typ host", " typ relay"), strings.ReplaceAll(s, "127.0.0.1", "192.0.2.1"), s + "a=ice-pwd:other\r\n"} {
		if _, e := p.parse(bad); e == nil {
			t.Fatal("invalid description accepted")
		}
	}
	if p.allowed(net.ParseIP("::1")) || p.allowed(net.ParseIP("192.0.2.1")) {
		t.Fatal("not isolated")
	}
	p.local = false
	if p.allowed(net.ParseIP("127.0.0.1")) || p.allowed(net.ParseIP("2001:db8::1")) {
		t.Fatal("unexpected candidate")
	}
}
func TestCancellationAndNoRealInvites(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if !errors.Is(Local(ctx, Profile{}, 1, func(Result) { t.Fatal("unexpected run") }), context.Canceled) {
		t.Fatal("canceled run")
	}
	for _, token := range []string{"K7M4D9", "LAB-AAAAAA.invalid", "one2all pair"} {
		if !errors.Is(Desktop(ctx, token, func(string) {}), online.ErrInvalid) {
			t.Fatal("accepted non-lab token")
		}
	}
}
