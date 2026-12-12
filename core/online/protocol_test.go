package online

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestInviteValidation(t *testing.T) {
	for _, raw := range []string{"http://hub.test", "https://u:p@hub.test", "https://hub.test/path", "https://hub.test/?x=1", "https://hub.test/#foo", "https://hub.test:99999", "https://hub.test:0", "https://hub.test:"} {
		if _, err := URL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	key := testKey(t)
	i, err := NewInvitation("https://Hub.test/", key.PublicKey())
	if err != nil || i.Hub != "https://hub.test" {
		t.Fatal(err)
	}
	parse := func(i Invitation) (Invitation, error) { return Parse(strings.TrimPrefix(i.Command(), "one2all join ")) }
	if got, err := parse(i); err != nil || got != i {
		t.Fatal(err)
	}
	for _, expiry := range []int64{time.Now().Unix(), time.Now().Add(time.Hour).Unix()} {
		i.Expires = expiry
		if _, err := parse(i); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted invalid lifetime")
		}
	}
}
func TestGrantAndChallenge(t *testing.T) {
	admin, host := testKey(t), testKey(t)
	g := Grant{Hub: "https://hub.test", Admin: public(admin.PublicKey()), Host: public(host.PublicKey()), Name: "书房", Challenge: Nonce()}
	var err error
	g.Signature, err = sign(admin, g.message())
	if err != nil || !g.Valid() {
		t.Fatal(err)
	}
	h := Hello{Role: "host", Pub: g.Host, Grant: g}
	nonce := Nonce()
	h.Signature, err = sign(host, h.message(nonce))
	if err != nil || !h.Verify(nonce) || h.Verify(Nonce()) {
		t.Fatal("challenge verification")
	}
	h.Role = "dial"
	if h.Verify(nonce) {
		t.Fatal("role substitution")
	}
	for _, change := range []func(*Grant){func(g *Grant) { g.Name = "another" }, func(g *Grant) { g.Hub = "https://other.test" }, func(g *Grant) { g.Host = g.Admin }, func(g *Grant) { g.Challenge = Nonce() }} {
		bad := g
		change(&bad)
		if bad.Valid() {
			t.Fatal("tampered grant accepted")
		}
	}
}

const demoSDP = "v=0\r\na=fingerprint:sha-256 aa\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=candidate:1 1 udp 1 192.0.2.1 10000 typ host\r\n"

func TestSignalBinding(t *testing.T) {
	admin, host := testKey(t), testKey(t)
	g := Grant{Hub: "https://hub.test", Admin: public(admin.PublicKey()), Host: public(host.PublicKey()), Name: "pc", Challenge: Nonce()}
	g.Signature, _ = sign(admin, g.message())
	r := Registration{Grant: g, Session: Nonce()}
	o := Signal{ID: Nonce(), Expires: time.Now().Add(10 * time.Second).Unix(), SDP: demoSDP}
	o.Signature, _ = sign(admin, r.message(o, nil))
	a := o
	a.Signature, _ = sign(host, r.message(a, &o))
	if !r.Valid(o, nil) || !r.Valid(a, &o) {
		t.Fatal("valid exchange rejected")
	}
	stale := r
	stale.Session = Nonce()
	if stale.Valid(o, nil) || r.Valid(o, &o) || r.Valid(a, nil) {
		t.Fatal("session/role substitution")
	}
	bad := o
	bad.SDP += "a=extra\r\n"
	if r.Valid(bad, nil) {
		t.Fatal("candidate tampering")
	}
	bad.Signature, _ = sign(admin, r.message(bad, nil))
	if r.Valid(a, &bad) {
		t.Fatal("answer not bound to exact offer")
	}
	bad = o
	bad.Expires = time.Now().Unix() - 1
	bad.Signature, _ = sign(admin, r.message(bad, nil))
	if r.Valid(bad, nil) {
		t.Fatal("expired offer")
	}
	for _, s := range []string{"", strings.Repeat("x", 64<<10) + demoSDP, demoSDP + "m=audio 9\r\n", strings.Replace(demoSDP, "typ host", "typ relay", 1)} {
		if ValidSDP(s) {
			t.Fatal("non-direct description accepted")
		}
	}
}
