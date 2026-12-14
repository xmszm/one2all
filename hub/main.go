// one2all Hub coordinates pairing and signed WebRTC descriptions only.
// No data streams, destination dialing or SSH forwarding.
package main

import (
	"context"
	"encoding/base64"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"one2all/core/version"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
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
	if len(os.Args) == 2 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("one2all-hub", version.Tag)
		return
	}
	render := flag.Bool("render", false, "仅 Render Web Service：由平台终止 TLS，运行 Signal v3")
	listen := flag.String("listen", "127.0.0.1:8787", "监听地址（默认仅本机，反向代理须支持 WebSocket）")
	owner := flag.String("admin", "", "仅旧版 v2 私有 Hub 使用管理员指纹；默认运行免账号 v3")
	cert := flag.String("cert", "", "HTTPS 证书文件")
	key := flag.String("key", "", "HTTPS 证书私钥文件")
	domain := flag.String("domain", "", "独立 HTTPS 域名（通过 443 自动申请并续期证书）")
	cache := flag.String("cert-dir", "", "自动证书持久化目录")
	accept := flag.Bool("accept-tos", false, "同意 Let's Encrypt 服务条款")
	flag.Parse()
	if *render {
		if flag.NFlag() != 1 || flag.NArg() != 0 {
			log.Fatal("-render 不可与其他启动参数混用")
		}
		addr, err := renderAddress(os.Getenv("RENDER"), os.Getenv("RENDER_SERVICE_TYPE"), os.Getenv("PORT"))
		if err != nil {
			log.Fatal(err)
		}
		*listen = addr
	}
	var handler http.Handler = newRendezvous()
	if *owner != "" {
		raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(*owner, "SHA256:"))
		if err != nil || len(raw) != 32 || !strings.HasPrefix(*owner, "SHA256:") {
			log.Fatal("旧版 -admin 要求合法的 SHA256 指纹，公共 v3 请省略该参数")
		}
		handler = newHub(*owner)
	}
	var err error
	server := http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	if *domain != "" {
		if *cert != "" || *key != "" {
			log.Fatal("自动证书和手动证书不能同时使用")
		}
		server.TLSConfig, err = automaticTLS(*domain, *cache, *listen, *accept)
		if err != nil {
			log.Fatal(err)
		}
		log.Fatal(server.ListenAndServeTLS("", ""))
	}
	if *cert != "" && *key != "" {
		log.Fatal(server.ListenAndServeTLS(*cert, *key))
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || (!*render && !net.ParseIP(host).IsLoopback()) || *key != "" || *cert != "" {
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
	if r.URL.Path == "/one2all/healthz" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("one2all-signal-v2\n"))
		return
	}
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
	case "signal":
		h.signal(ctx, c, msg)
	case "list":
		h.mu.Lock()
		var devices []online.Grant
		for _, d := range h.hosts {
			devices = append(devices, d.registration.Grant)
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
