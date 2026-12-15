package main

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/time/rate"
	"one2all/core/online"
	"one2all/core/version"
)

// Public, no user directory. Every lookup proves possession of the appropriate
// per-pair route key before we even check whether that opaque route exists.
type rendezvous struct {
	mu      sync.Mutex
	invites map[string]*waiting
	hosts   map[string]*registered
	slots   chan struct{}
	accepts *rate.Limiter
}
type waiting struct {
	join chan *websocket.Conn
	done chan struct{}
}
type registered struct {
	ws      *websocket.Conn
	session string
	done    chan struct{}
	mu      sync.Mutex
	pending map[string]chan online.Envelope
	limit   *rate.Limiter
}

func newRendezvous() *rendezvous {
	return &rendezvous{invites: map[string]*waiting{}, hosts: map[string]*registered{}, slots: make(chan struct{}, 1024), accepts: rate.NewLimiter(60, 120)}
}
func writeV3(ctx context.Context, ws *websocket.Conn, v any) error {
	out, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	return wsjson.Write(out, ws, v)
}
func statusV3(ctx context.Context, ws *websocket.Conn, status string) error {
	return writeV3(ctx, ws, online.StatusV3{Status: status})
}
func (h *rendezvous) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/one2all/healthz" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("X-One2all-Version", version.Tag)
		w.Write([]byte("one2all-signal-v3\n"))
		return
	}
	if r.URL.Path != online.V3Path || r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Origin") != "" {
		http.NotFound(w, r)
		return
	}
	if !h.accepts.Allow() {
		http.Error(w, "busy", 429)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		http.Error(w, "busy", 503)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ws.SetReadLimit(2048)
	challenge := online.Nonce()
	setup, end := context.WithTimeout(ctx, 8*time.Second)
	defer end()
	var route online.Route
	if writeV3(setup, ws, challenge) != nil || wsjson.Read(setup, ws, &route) != nil || !route.Verify(challenge) {
		return
	}
	end()
	switch route.Role {
	case "check":
		statusV3(ctx, ws, "ok")
	case "invite":
		h.invite(ctx, ws, route)
	case "pair":
		h.pair(ctx, ws, route)
	case "host":
		h.register(ctx, ws, route)
	case "offer":
		h.exchange(ctx, ws, route)
	}
}
func (h *rendezvous) pair(ctx context.Context, ws *websocket.Conn, r online.Route) {
	id := r.Locator()
	h.mu.Lock()
	t := h.invites[id]
	delete(h.invites, id)
	h.mu.Unlock()
	if t == nil {
		statusV3(ctx, ws, "invalid")
		return
	}
	// Hand ownership of the socket to the invitation handler for exactly one
	// request/identity/confirmation/grant/receipt sequence.
	select {
	case t.join <- ws:
		<-t.done
	case <-t.done:
	}
}
func (h *rendezvous) invite(parent context.Context, phone *websocket.Conn, r online.Route) {
	ctx, cancel := context.WithDeadline(parent, time.Unix(r.Expires, 0))
	defer cancel()
	t := &waiting{join: make(chan *websocket.Conn), done: make(chan struct{})}
	id := r.Locator()
	h.mu.Lock()
	if h.invites[id] != nil || len(h.invites) >= 256 {
		h.mu.Unlock()
		statusV3(ctx, phone, "busy")
		return
	}
	h.invites[id] = t
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.invites[id] == t {
			delete(h.invites, id)
		}
		h.mu.Unlock()
		close(t.done)
	}()
	if statusV3(ctx, phone, "ok") != nil {
		return
	}
	phone.SetReadLimit(8192)
	// Read continuously so a dismissed invitation immediately drops its claim.
	messages := make(chan online.Envelope, 2)
	go func() {
		defer cancel()
		for {
			var e online.Envelope
			if wsjson.Read(ctx, phone, &e) != nil {
				return
			}
			select {
			case messages <- e:
			default:
				return
			}
		}
	}()
	go heartbeat(ctx, phone)
	var pc *websocket.Conn
	select {
	case <-ctx.Done():
		return
	case pc = <-t.join:
	}
	pc.SetReadLimit(8192)
	if statusV3(ctx, pc, "ok") != nil {
		return
	}
	for _, step := range []string{"request", "identity", "confirm", "grant", "accepted"} {
		var msg online.Envelope
		dst := phone
		if step == "identity" || step == "grant" {
			dst = pc
			select {
			case <-ctx.Done():
				return
			case msg = <-messages:
			}
		} else {
			if wsjson.Read(ctx, pc, &msg) != nil {
				return
			}
		}
		if msg.ID != "" || !msg.Fits(online.PairLimit) {
			return
		}
		if msg.Step == "denied" || msg.Step == "failed" {
			writeV3(ctx, dst, msg)
			return
		}
		if msg.Step != step || writeV3(ctx, dst, msg) != nil {
			return
		}
	}
}
func heartbeat(ctx context.Context, ws *websocket.Conn) {
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			ping, end := context.WithTimeout(ctx, 8*time.Second)
			err := ws.Ping(ping)
			end()
			if err != nil {
				ws.CloseNow()
				return
			}
		}
	}
}
func (h *rendezvous) register(ctx context.Context, ws *websocket.Conn, r online.Route) {
	id := r.Locator()
	d := &registered{ws: ws, session: r.Session, done: make(chan struct{}), pending: map[string]chan online.Envelope{}, limit: rate.NewLimiter(2, 8)}
	h.mu.Lock()
	old := h.hosts[id]
	h.hosts[id] = d
	h.mu.Unlock()
	if old != nil {
		old.ws.CloseNow()
	}
	defer func() {
		h.mu.Lock()
		if h.hosts[id] == d {
			delete(h.hosts, id)
		}
		h.mu.Unlock()
		close(d.done)
	}()
	if writeV3(ctx, ws, online.StatusV3{Status: "ok", Lease: true}) != nil {
		return
	}
	ws.SetReadLimit(online.V3Limit)
	go heartbeat(ctx, ws)
	checks := rate.NewLimiter(rate.Every(10*time.Second), 2)
	for {
		var msg online.Envelope
		if wsjson.Read(ctx, ws, &msg) != nil || !online.ValidNonce(msg.ID) {
			return
		}
		if msg.Step == "registration" {
			if len(msg.Data) != 0 || !checks.Allow() {
				return
			}
			h.mu.Lock()
			current := h.hosts[id] == d
			h.mu.Unlock()
			if !current || writeV3(ctx, ws, online.Envelope{Step: "registered", ID: msg.ID}) != nil {
				return
			}
			continue
		}
		if msg.Step != "answer" || !msg.Fits(online.SignalLimit) {
			return
		}
		d.mu.Lock()
		ch := d.pending[msg.ID]
		d.mu.Unlock()
		if ch == nil { // A canceled or timed-out offer must not evict the host.
			continue
		}
		select {
		case ch <- msg:
		default:
			return
		}
	}
}
func (h *rendezvous) exchange(parent context.Context, phone *websocket.Conn, r online.Route) {
	ctx, cancel := context.WithTimeout(parent, online.SignalLifetime)
	defer cancel()
	h.mu.Lock()
	d := h.hosts[r.Locator()]
	h.mu.Unlock()
	if d == nil {
		statusV3(ctx, phone, "offline")
		return
	}
	if !d.limit.Allow() {
		statusV3(ctx, phone, "busy")
		return
	}
	if writeV3(ctx, phone, online.StatusV3{Status: "ok", Session: d.session}) != nil {
		return
	}
	phone.SetReadLimit(online.V3Limit)
	var msg online.Envelope
	if wsjson.Read(ctx, phone, &msg) != nil || msg.Step != "offer" || !online.ValidNonce(msg.ID) || !msg.Fits(online.SignalLimit) {
		return
	}
	result := make(chan online.Envelope, 1)
	d.mu.Lock()
	if len(d.pending) >= 8 || d.pending[msg.ID] != nil {
		d.mu.Unlock()
		return
	}
	d.pending[msg.ID] = result
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.pending, msg.ID); d.mu.Unlock() }()
	if writeV3(ctx, d.ws, msg) != nil {
		return
	}
	select {
	case <-ctx.Done():
	case <-d.done:
	case reply := <-result:
		writeV3(ctx, phone, reply)
	}
}
