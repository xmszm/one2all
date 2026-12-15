package mesh

import (
	"context"
	"errors"
	"testing"
	"time"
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

func TestExchangeHasIndependentBudget(t *testing.T) {
	sentinel := errors.New("simulated signaling failure")
	_, e := (Options{LoopbackOnly: true}).Dial(t.Context(), func(ctx context.Context, _ string) (string, error) {
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) < exchangeTimeout-time.Second || time.Until(d) > exchangeTimeout {
			t.Fatal("signaling budget swallowed by gathering")
		}
		return "", sentinel
	})
	if !errors.Is(e, ErrExchange) || !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
}
