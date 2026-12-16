package icepath

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"one2all/core/online"
)

func TestQUICRejectsSubstitutedCertificate(t *testing.T) {
	opts := Options{LoopbackOnly: true, Profile: Profile{Media: "m=application 9 UDP/QUIC test", Marker: "a=test:quic", CertPrefix: "a=test-cert:", ALPN: "test/1", DNSName: "test.invalid"}}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	a, err := opts.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := opts.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Preserve all ICE data and supply a well-formed certificate and matching
	// digest that do not belong to the actual peer. TLS must fail closed.
	der := b.cert.Certificate[0]
	other, e := identity(opts.DNSName)
	if e != nil {
		t.Fatal(e)
	}
	fake := other.Certificate[0]
	desc := strings.Replace(b.SDP, base64.RawStdEncoding.EncodeToString(der), base64.RawStdEncoding.EncodeToString(fake), 1)
	desc = strings.Replace(desc, fmt.Sprintf("%X", sha256.Sum256(der)), fmt.Sprintf("%X", sha256.Sum256(fake)), 1)
	if err := opts.Validate(desc); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, _ := b.QUIC(ctx, false, a.SDP)
		if c != nil {
			c.Close()
		}
	}()
	c, e := a.QUIC(ctx, true, desc)
	if c != nil {
		c.Close()
		t.Fatal("unexpected TLS success")
	}
	if !errors.Is(e, online.ErrDenied) || errors.Is(e, ErrPath) {
		t.Fatalf("expected identity failure: %T", e)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit")
	}
}
