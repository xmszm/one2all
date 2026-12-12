package online

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestV3HTTPStatusPreserved(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private upstream details", 503) }))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := (Client{Hub: s.URL, HTTP: s.Client()}).CheckV3(ctx)
	var hs *HandshakeError
	if !errors.As(err, &hs) || hs.Status != 503 || strings.Contains(err.Error(), "private upstream details") {
		t.Fatal(err)
	}
}
func TestPairFailureAfterConfirmation(t *testing.T) {
	a := newMailbox([]byte("test"), "pair", true)
	b := newMailbox([]byte("test"), "pair", false)
	a.inbox = make(chan Envelope, 1)
	for step, want := range map[string]error{"denied": ErrDenied, "failed": ErrPeerSave} {
		msg, e := b.seal(step, "", pairingPacket{Step: step})
		if e != nil {
			t.Fatal(e)
		}
		a.inbox <- msg
		if e = a.next(t.Context(), new(pairingPacket)); !errors.Is(e, want) {
			t.Fatal(step, e)
		}
	}
}
