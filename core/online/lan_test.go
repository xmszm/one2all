package online

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func pairedLAN(t *testing.T) *LAN {
	t.Helper()
	phone, pc := testKey(t), testKey(t)
	g := Grant{Admin: public(phone.PublicKey()), Host: public(pc.PublicKey()), Challenge: Nonce(), Name: "private-name"}
	g.Signature, _ = sign(phone, g.message())
	lan, e := (Binding{Grant: g, Secret: Nonce()}).LAN()
	if e != nil {
		t.Fatal(e)
	}
	return lan
}
func TestLANAuthentication(t *testing.T) {
	if _, err := (Binding{}).LAN(); !errors.Is(err, ErrDenied) {
		t.Fatal("unbound LAN")
	}
	a, b := pairedLAN(t), pairedLAN(t)
	now := time.Now()
	q := a.query(now)
	other := a.query(now)
	if !a.validQuery(q, now.Add(-32*time.Second)) || a.validQuery(q, now.Add(3*time.Minute)) || b.validQuery(q, now) || bytes.Equal(q, other) || a.validQuery(q[:20], now) {
		t.Fatal("wrong device, skew or freshness")
	}
	host := netip.MustParseAddrPort("192.168.4.5:2222")
	phone := netip.MustParseAddrPort("192.168.4.6:47000")
	reply := a.reply(q, host)
	if bytes.Equal(reply, a.reply(other, host)) || bytes.Equal(reply, a.reply(q, phone)) || bytes.Equal(reply, b.reply(q, host)) {
		t.Fatal("replayed or redirected reply")
	}
	login := a.User(phone, host)
	if !a.AcceptUser(login, phone, host) || b.AcceptUser(login, phone, host) || a.AcceptUser(login, host, phone) || a.AcceptUser(login, netip.AddrPortFrom(phone.Addr(), 4567), host) {
		t.Fatal("login endpoint or key not bound")
	}
	publicIP := netip.MustParseAddrPort("192.0.2.2:2222")
	if a.AcceptUser(a.User(phone, publicIP), phone, publicIP) {
		t.Fatal("not private")
	}
	q[8] ^= 1
	if a.validQuery(q, now) {
		t.Fatal("query tampering")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := a.Discover(ctx); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestLANDiscoveryOnLocalInterface(t *testing.T) {
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip("network interfaces not available")
	}
	for _, a := range ifaces {
		n, ok := a.(*net.IPNet)
		if !ok || !n.IP.IsPrivate() || n.IP.To4() == nil {
			continue
		}
		ip := netip.MustParseAddr(n.IP.String())
		c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: n.IP})
		if e != nil {
			continue
		}
		defer c.Close()
		addr := netip.AddrPortFrom(ip, c.LocalAddr().(*net.UDPAddr).AddrPort().Port())
		lan := pairedLAN(t)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan error, 1)
		go func() { done <- lan.Serve(ctx, c) }()
		if got, e := lan.discover(ctx, addr); e != nil || got != addr {
			t.Fatal("paired local response unavailable", e)
		}
		wrong := pairedLAN(t)
		if _, e := wrong.discover(ctx, addr); e == nil {
			t.Fatal("foreign discovery")
		}
		stop()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("listener survived revoke")
		}
		return
	}
	t.Skip("no private IPv4 interface")
}
func TestV3ClockSkewBounded(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	slow := now.Add(-32 * time.Second)
	date := now.Format(http.TimeFormat)
	c := newSignalClock(slow.Add(-time.Second), slow, date)
	admin, host := testKey(t), testKey(t)
	g := Grant{Admin: public(admin.PublicKey()), Host: public(host.PublicKey()), Name: "fixture", Challenge: Nonce()}
	g.Signature, _ = sign(admin, g.message())
	r := Registration{g, Nonce()}
	offer := Signal{ID: Nonce(), SDP: demoSDP, Expires: now.Add(SignalLifetime).Unix()}
	offer.Signature, _ = sign(admin, r.message(offer, nil))
	if r.validAt(offer, nil, slow) || !r.validAt(offer, nil, c.reference) || r.validAt(offer, nil, now.Add(SignalLifetime)) {
		t.Fatal("incorrect adjusted lifetime")
	}
	offer.SDP += "a=changed\r\n"
	if r.validAt(offer, nil, c.reference) {
		t.Fatal("clock correction bypassed signature")
	}
	for _, bad := range []string{"", "garbage", now.Add(time.Hour).Format(http.TimeFormat)} {
		if !newSignalClock(slow, slow, bad).reference.Equal(slow) {
			t.Fatal("unbounded correction")
		}
	}
	if !newSignalClock(slow.Add(-10*time.Second), slow, date).reference.Equal(slow) {
		t.Fatal("slow handshake used as time source")
	}
}
