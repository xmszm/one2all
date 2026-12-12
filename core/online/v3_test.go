package online

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"
)

func TestV3LocatorProofAndEnvelope(t *testing.T) {
	secret := []byte(Nonce())
	a := newMailbox(secret, "signal", true)
	b := newMailbox(secret, "signal", false)
	other := newMailbox([]byte(Nonce()), "signal", true)
	challenge := Nonce()
	r := a.route
	r.Role = "offer"
	r.Proof = encoding.EncodeToString(ed25519.Sign(a.key, r.message(challenge)))
	if !r.Verify(challenge) || r.Verify(Nonce()) {
		t.Fatal("replayed challenge")
	}
	r.Role = "host"
	r.Session = Nonce()
	r.Proof = encoding.EncodeToString(ed25519.Sign(a.key, r.message(challenge)))
	if r.Verify(challenge) {
		t.Fatal("wrong role proof")
	}
	r.Role = "invite"
	r.Session = ""
	r.Expires = time.Now().Add(-time.Second).Unix()
	r.Proof = encoding.EncodeToString(ed25519.Sign(a.key, r.message(challenge)))
	if r.Verify(challenge) {
		t.Fatal("expired invite accepted")
	}
	msg, _ := b.seal("answer", Nonce(), Signal{SDP: demoSDP})
	var result Signal
	if a.unseal(msg, &result) != nil || result.SDP != demoSDP || b.unseal(msg, &result) == nil || other.unseal(msg, &result) == nil {
		t.Fatal("wrong recipient")
	}
	msg.ID = Nonce()
	if a.unseal(msg, &result) == nil {
		t.Fatal("substitution")
	}
}
func TestSignalTicket(t *testing.T) {
	for _, hub := range []string{DefaultHub, "https://hub.example:8443"} {
		ticket := Ticket{hub, encoding.EncodeToString([]byte(Nonce()[:16]))}
		raw := strings.TrimPrefix(ticket.Command(), "one2all pair ")
		if got, e := ParseTicket(raw); e != nil || got != ticket {
			t.Fatal(e)
		}
		if hub == DefaultHub && len(raw) != 27 {
			t.Fatal("unnecessary host in default invitation")
		}
		for _, bad := range []string{raw + ";echo", raw + "\n", raw + ".", "o2p3:123456", ticketPrefix + ticket.Secret + "." + encoding.EncodeToString([]byte("http://bad.test"))} {
			if _, e := ParseTicket(bad); e == nil {
				t.Fatal("invalid ticket accepted")
			}
		}
	}
}
