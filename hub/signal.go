package main

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"one2all/core/online"
)

type desktop struct {
	registration online.Registration
	ws           *websocket.Conn
	done         chan struct{}
	mu           sync.Mutex
	pending      map[string]chan online.Signal
}

func (h *hub) host(ctx context.Context, c *websocket.Conn, m online.Hello) {
	g := m.Grant
	if g.Host != m.Pub || !g.Valid() || g.AdminID() != h.owner || !online.ValidNonce(m.Ticket) {
		send(ctx, c, "denied")
		return
	}
	if send(ctx, c, "ok") != nil {
		return
	}
	c.SetReadLimit(online.SignalLimit)
	d := &desktop{registration: online.Registration{Grant: g, Session: m.Ticket}, ws: c, done: make(chan struct{}), pending: map[string]chan online.Signal{}}
	id := g.HostID()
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
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-d.done:
				return
			case <-ticker.C:
				ping, stop := context.WithTimeout(ctx, 8*time.Second)
				err := c.Ping(ping)
				stop()
				if err != nil {
					c.CloseNow()
					return
				}
			}
		}
	}()
	for {
		var reply online.Signal
		if wsjson.Read(ctx, c, &reply) != nil {
			return
		}
		d.mu.Lock()
		ch := d.pending[reply.ID]
		d.mu.Unlock()
		if ch != nil {
			select {
			case ch <- reply:
			default:
			}
		}
	}
}

func (h *hub) signal(ctx context.Context, c *websocket.Conn, m online.Hello) {
	h.mu.Lock()
	d := h.hosts[m.Target]
	h.mu.Unlock()
	if d == nil {
		send(ctx, c, "offline")
		return
	}
	if m.Pub != d.registration.Grant.Admin {
		send(ctx, c, "denied")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, online.SignalLifetime)
	defer cancel()
	c.SetReadLimit(online.SignalLimit)
	if send(ctx, c, "ok") != nil || wsjson.Write(ctx, c, d.registration) != nil {
		return
	}
	var offer online.Signal
	if wsjson.Read(ctx, c, &offer) != nil || !d.registration.Valid(offer, nil) {
		return
	}
	result := make(chan online.Signal, 1)
	d.mu.Lock()
	if len(d.pending) >= 16 || d.pending[offer.ID] != nil {
		d.mu.Unlock()
		return
	}
	d.pending[offer.ID] = result
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.pending, offer.ID); d.mu.Unlock() }()
	if wsjson.Write(ctx, d.ws, offer) != nil {
		return
	}
	select {
	case <-ctx.Done():
	case <-d.done:
	case answer := <-result:
		if d.registration.Valid(answer, &offer) {
			wsjson.Write(ctx, c, answer)
		}
	}
}
