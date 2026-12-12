// One2All Hub is a single-owner rendezvous and SSH relay. It has no accounts,
// SSH keys, unpaired destination dialing, or database of terminal contents.
package main

import (
	"context"
	"encoding/base64"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hashicorp/yamux"
	"one2all/core/online"
)

type joiner struct {
	ws  *websocket.Conn
	pub string
}
type ticket struct {
	expiry int64
	host   chan joiner
	done   chan struct{}
}
type desktop struct {
	grant   online.Grant
	session *yamux.Session
}
type hub struct {
	owner   string
	mu      sync.Mutex
	pending map[string]*ticket
	hosts   map[string]*desktop
	slots   chan struct{}
}

func newHub(owner string) *hub {
	return &hub{owner: owner, pending: map[string]*ticket{}, hosts: map[string]*desktop{}, slots: make(chan struct{}, 160)}
}
func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "监听地址（默认仅本机，反向代理须支持 WebSocket）")
	owner := flag.String("admin", "", "管理员手机 SHA256 指纹")
	cert := flag.String("cert", "", "HTTPS 证书文件")
	key := flag.String("key", "", "HTTPS 证书私钥文件")
	flag.Parse()
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(*owner, "SHA256:"))
	if err != nil || len(raw) != 32 || !strings.HasPrefix(*owner, "SHA256:") {
		log.Fatal("必须指定 -admin SHA256:...，从手机添加电脑页复制")
	}
	server := http.Server{Addr: *listen, Handler: newHub(*owner), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	if *cert != "" && *key != "" {
		log.Fatal(server.ListenAndServeTLS(*cert, *key))
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || !net.ParseIP(host).IsLoopback() || *key != "" || *cert != "" {
		log.Fatal("非回环地址必须同时提供 -cert 和 -key")
	}
	log.Fatal(server.ListenAndServe())
}
func send(ctx context.Context, c *websocket.Conn, state string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c, online.Packet{Status: state})
}
func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != online.Path || r.Method != "GET" || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		http.Error(w, "busy", 503)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	setup, finish := context.WithTimeout(ctx, 8*time.Second)
	defer finish()
	challenge := online.Nonce()
	var msg online.Hello
	if wsjson.Write(setup, c, challenge) != nil || wsjson.Read(setup, c, &msg) != nil || !msg.Verify(challenge) {
		return
	}
	finish()
	if msg.Role != "join" && msg.Role != "host" && msg.ID() != h.owner {
		send(ctx, c, "denied")
		return
	}
	switch msg.Role {
	case "invite":
		h.invite(ctx, c, msg)
	case "join":
		h.join(ctx, c, msg)
	case "host":
		h.host(ctx, c, msg)
	case "dial":
		h.dial(ctx, c, msg.Target)
	case "list":
		h.mu.Lock()
		var devices []online.Grant
		for _, d := range h.hosts {
			if !d.session.IsClosed() {
				devices = append(devices, d.grant)
			}
		}
		h.mu.Unlock()
		if send(ctx, c, "ok") == nil {
			out, end := context.WithTimeout(ctx, 5*time.Second)
			defer end()
			wsjson.Write(out, c, online.Packet{Devices: devices})
		}
	default:
		send(ctx, c, "denied")
	}
}
func (h *hub) invite(ctx context.Context, c *websocket.Conn, m online.Hello) {
	now := time.Now()
	until := time.Unix(m.Expires, 0)
	if len(m.Ticket) != 43 || !until.After(now) || until.After(now.Add(online.Lifetime+30*time.Second)) {
		send(ctx, c, "invalid")
		return
	}
	t := &ticket{m.Expires, make(chan joiner), make(chan struct{})}
	h.mu.Lock()
	if h.pending[m.Ticket] != nil || len(h.pending) >= 16 {
		h.mu.Unlock()
		send(ctx, c, "invalid")
		return
	}
	h.pending[m.Ticket] = t
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.pending[m.Ticket] == t {
			delete(h.pending, m.Ticket)
		}
		h.mu.Unlock()
		close(t.done)
	}()
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	if send(ctx, c, "ok") != nil {
		return
	}
	// Start the read immediately. A phone closing the sheet invalidates its ticket.
	approved := make(chan online.Packet, 1)
	go func() {
		var p online.Packet
		if wsjson.Read(ctx, c, &p) == nil {
			approved <- p
		}
		close(approved)
	}()
	var peer joiner
	select {
	case <-ctx.Done():
		return
	case <-approved:
		return
	case peer = <-t.host:
	}
	pc := peer.ws
	var request online.Packet
	read, finish := context.WithTimeout(ctx, 8*time.Second)
	err := wsjson.Read(read, pc, &request)
	finish()
	if err != nil || request.Grant.Host != peer.pub || request.Grant.Admin != m.Pub || request.Grant.Signature != "" || wsjson.Write(ctx, c, request) != nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case response := <-approved:
		request.Grant.Signature = response.Grant.Signature
		if response.Grant != request.Grant || response.Status != "approved" || response.Grant.AdminID() != h.owner || !response.Grant.Valid() || wsjson.Write(ctx, pc, response) != nil {
			return
		}
	}
	var ack online.Packet
	confirm, end := context.WithTimeout(ctx, 8*time.Second)
	defer end()
	if wsjson.Read(confirm, pc, &ack) == nil && ack.Status == "accepted" {
		send(ctx, c, "accepted")
	}
}
func (h *hub) join(ctx context.Context, c *websocket.Conn, m online.Hello) {
	h.mu.Lock()
	t := h.pending[m.Ticket]
	if t == nil || m.Target != h.owner || t.expiry != m.Expires || time.Now().Unix() >= t.expiry {
		h.mu.Unlock()
		send(ctx, c, "invalid")
		return
	}
	delete(h.pending, m.Ticket)
	h.mu.Unlock()
	if send(ctx, c, "ok") != nil {
		return
	}
	select {
	case t.host <- joiner{c, m.Pub}:
	case <-t.done:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-t.done:
	case <-ctx.Done():
	}
}
func (h *hub) host(ctx context.Context, c *websocket.Conn, m online.Hello) {
	g := m.Grant
	if g.Host != m.Pub || !g.Valid() || g.AdminID() != h.owner {
		send(ctx, c, "denied")
		return
	}
	if send(ctx, c, "ok") != nil {
		return
	}
	session, err := yamux.Client(websocket.NetConn(ctx, c, websocket.MessageBinary), online.MuxConfig())
	if err != nil {
		return
	}
	defer session.Close()
	id := g.HostID()
	d := &desktop{g, session}
	h.mu.Lock()
	old := h.hosts[id]
	h.hosts[id] = d
	h.mu.Unlock()
	if old != nil {
		old.session.Close()
	}
	defer func() {
		h.mu.Lock()
		if h.hosts[id] == d {
			delete(h.hosts, id)
		}
		h.mu.Unlock()
	}()
	// Only the phone can initiate a data stream. Reject unsolicited host streams.
	if s, err := session.AcceptStreamWithContext(ctx); err == nil {
		s.Close()
	}
}
func (h *hub) dial(ctx context.Context, c *websocket.Conn, id string) {
	h.mu.Lock()
	d := h.hosts[id]
	h.mu.Unlock()
	if d == nil || d.session.NumStreams() >= 16 {
		send(ctx, c, "offline")
		return
	}
	stream, err := d.session.Open()
	if err != nil {
		send(ctx, c, "offline")
		return
	}
	defer stream.Close()
	if send(ctx, c, "ok") != nil {
		return
	}
	bridge(ctx, websocket.NetConn(ctx, c, websocket.MessageBinary), stream)
}
func bridge(ctx context.Context, a, b net.Conn) {
	done := make(chan struct{}, 2)
	copyTo := func(dst, src net.Conn) { io.Copy(dst, src); done <- struct{}{} }
	go copyTo(a, b)
	go copyTo(b, a)
	select {
	case <-ctx.Done():
	case <-done:
	}
	a.SetDeadline(time.Now())
	b.SetDeadline(time.Now())
	a.Close()
	b.Close()
}
