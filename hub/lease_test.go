package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"one2all/core/online"
)

// Exercise the post-authentication registration handler on an isolated socket.
func TestLeaseAndLateAnswer(t *testing.T) {
	h := newRendezvous()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, e := websocket.Accept(w, r, nil)
		if e != nil {
			return
		}
		defer ws.CloseNow()
		h.register(ctx, ws, online.Route{Phone: "fixture", PC: "only", Session: online.Nonce()})
	})
	s := httptest.NewServer(handler)
	defer s.Close()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	var state online.StatusV3
	if e := wsjson.Read(ctx, ws, &state); e != nil || !state.Lease || state.Status != "ok" {
		t.Fatal(state, e)
	}
	if e := wsjson.Write(ctx, ws, online.Envelope{Step: "answer", ID: online.Nonce(), Data: make([]byte, 30)}); e != nil {
		t.Fatal(e)
	}
	id := online.Nonce()
	if e := wsjson.Write(ctx, ws, online.Envelope{Step: "registration", ID: id}); e != nil {
		t.Fatal(e)
	}
	var reply online.Envelope
	if e := wsjson.Read(ctx, ws, &reply); e != nil || reply.ID != id || reply.Step != "registered" || len(reply.Data) != 0 {
		t.Fatal("lost registration on stale offer", e)
	}
	if e := wsjson.Write(ctx, ws, online.Envelope{Step: "registration", ID: online.Nonce(), Data: []byte("unexpected")}); e != nil {
		t.Fatal(e)
	}
	if e := wsjson.Read(ctx, ws, &reply); e == nil || ctx.Err() != nil {
		t.Fatal("registration accepted a payload")
	}
}
