package online

import (
	"context"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistrationCheckBindsReply(t *testing.T) {
	for _, wrong := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, e := websocket.Accept(w, r, nil)
			if e != nil {
				return
			}
			defer ws.CloseNow()
			var q Envelope
			if wsjson.Read(ctx, ws, &q) != nil || q.Step != "registration" || !ValidNonce(q.ID) || len(q.Data) > 0 {
				return
			}
			if wrong {
				q.ID = Nonce()
			}
			q.Step = "registered"
			wsjson.Write(ctx, ws, q)
		}))
		ws, _, e := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		if e != nil {
			t.Fatal(e)
		}
		m := &mailbox{ws: ws, lease: true}
		ack := make(chan string, 1)
		go func() {
			var reply Envelope
			if wsjson.Read(ctx, ws, &reply) == nil && reply.Step == "registered" {
				ack <- reply.ID
				if wrong {
					cancel()
				}
			}
		}()
		e = m.checkRegistration(ctx, ack)
		ws.CloseNow()
		srv.Close()
		cancel()
		if wrong != (e != nil) {
			t.Fatal("wrong ack accepted or valid ack lost", e)
		}
	}
}
