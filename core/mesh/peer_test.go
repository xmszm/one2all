package mesh

import (
	"context"
	"errors"
	"testing"
)

func TestNoRelayConfiguration(t *testing.T) {
	for _, o := range []Options{{LoopbackOnly: true, STUN: PublicSTUN}, {STUN: "turn:relay.invalid:3478"}, {STUN: "turns:relay.invalid:5349"}} {
		if _, e := o.newPeer(); !errors.Is(e, ErrUnavailable) {
			t.Fatalf("unexpected STUN policy: %v", e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := (Options{}).Dial(ctx, nil); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
