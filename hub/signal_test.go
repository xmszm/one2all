package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/crypto/ssh"
	"one2all/core/mesh"
	"one2all/core/online"
)

func TestNoOldDial(t *testing.T) {
	ctx, admin, _ := fixture(t)
	ws, _, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(admin.Hub, "https")+online.Path, &websocket.DialOptions{HTTPClient: admin.HTTP})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	var challenge string
	if err = wsjson.Read(ctx, ws, &challenge); err != nil {
		t.Fatal(err)
	}
	// An authenticated v2 admin requesting the legacy role must not be able to open a stream.
	hello := online.Hello{Role: "dial", Target: "anything", Pub: base64.RawURLEncoding.EncodeToString(admin.Key.PublicKey().Marshal())}
	grant, _ := json.Marshal(hello.Grant)
	msg, _ := json.Marshal([]string{"one2all-network-v2", "auth", challenge, hello.Role, hello.Target, hello.Pub, "", "0", string(grant)})
	sig, err := admin.Key.Sign(rand.Reader, msg)
	if err != nil {
		t.Fatal(err)
	}
	hello.Signature = base64.RawURLEncoding.EncodeToString(sig.Blob)
	if !hello.Verify(challenge) {
		t.Fatal("bad test signature")
	}
	if err = wsjson.Write(ctx, ws, hello); err != nil {
		t.Fatal(err)
	}
	var p online.Packet
	if err = wsjson.Read(ctx, ws, &p); err != nil || p.Status != "denied" {
		t.Fatal("legacy tunnel not rejected", err, p.Status)
	}
}

func TestDirectSurvivesSignalShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	key := signer(t)
	service := newHub(ssh.FingerprintSHA256(key.PublicKey()))
	httpServer := httptest.NewTLSServer(service)
	defer httpServer.Close()
	admin := online.Client{Hub: httpServer.URL, Key: key, HTTP: httpServer.Client()}
	pc := online.Client{Hub: httpServer.URL, Key: signer(t), HTTP: httpServer.Client()}
	g := enroll(t, ctx, admin, pc, true)
	opts := mesh.Options{LoopbackOnly: true}
	dial := func(who online.Client) (net.Conn, error) {
		return opts.Dial(ctx, func(setup context.Context, sdp string) (string, error) { return who.Exchange(setup, g.HostID(), sdp) })
	}
	if _, e := dial(admin); !errors.Is(e, online.ErrOffline) {
		t.Fatal("offline", e)
	}
	reg, disconnect := context.WithCancel(ctx)
	defer disconnect()
	done := make(chan error, 1)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if ssh.FingerprintSHA256(k) != g.AdminID() {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(pc.Key)
	go func() {
		done <- pc.Register(reg, g, func(setup context.Context, offer string, send func(string) error) error {
			conn, e := opts.Answer(setup, offer, send)
			if e != nil {
				return e
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				sc, chans, requests, e := ssh.NewServerConn(conn, cfg)
				if e != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(requests)
				ch := <-chans
				if ch == nil || ch.ChannelType() != "test" {
					return
				}
				stream, r, e := ch.Accept()
				if e != nil {
					return
				}
				defer stream.Close()
				go ssh.DiscardRequests(r)
				io.Copy(stream, stream)
			}()
			return nil
		})
	}()
	for {
		list, e := admin.List(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if len(list) == 1 && list[0] == g {
			break
		}
		select {
		case e := <-done:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, e := dial(pc); !errors.Is(e, online.ErrDenied) {
		t.Fatal("foreign phone", e)
	}
	type result struct {
		conn net.Conn
		err  error
	}
	ready := make(chan result, 2)
	for range 2 {
		go func() { c, e := dial(admin); ready <- result{c, e} }()
	}
	var clients []*ssh.Client
	for range 2 {
		r := <-ready
		if r.err != nil {
			t.Fatal(r.err)
		}
		n := r.conn
		defer n.Close()
		if n.RemoteAddr().Network() != mesh.Network {
			t.Fatal("not P2P")
		}
		n.SetDeadline(time.Now().Add(8 * time.Second))
		cc, ch, req, e := ssh.NewClientConn(n, "test:2222", &ssh.ClientConfig{User: "test", Auth: []ssh.AuthMethod{ssh.PublicKeys(admin.Key)}, HostKeyCallback: ssh.FixedHostKey(pc.Key.PublicKey())})
		if e != nil {
			t.Fatal(e)
		}
		client := ssh.NewClient(cc, ch, req)
		defer client.Close()
		clients = append(clients, client)
	}
	disconnect()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	httpServer.Close()
	// Wait for all hijacked websocket handlers to leave, not just HTTP shutdown.
	for len(service.slots) > 0 {
		select {
		case <-ctx.Done():
			t.Fatal("Hub socket still in use")
		case <-time.After(10 * time.Millisecond):
		}
	}
	for _, client := range clients {
		stream, req, e := client.OpenChannel("test", nil)
		if e != nil {
			t.Fatal(e)
		}
		go ssh.DiscardRequests(req)
		data := make([]byte, 512<<10)
		rand.Read(data)
		go stream.Write(data)
		out := make([]byte, len(data))
		if _, e = io.ReadFull(stream, out); e != nil || !bytes.Equal(data, out) {
			t.Fatal("direct echo after shutdown", e)
		}
		stream.Close()
	}
}
