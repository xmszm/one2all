package online_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"one2all/core/mesh"
	"one2all/core/online"
	"strings"
	"testing"
	"time"
)

// Use a real TLS MQTT listener, both signed clients and real Pion channels.
// Closing signaling after setup must leave the data path intact.
func TestMQTTDirectAfterBrokerShutdown(t *testing.T) {
	b, shutdown := online.BrokerFixture(t)
	signer := func() ssh.Signer {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		s, e := ssh.NewSignerFromKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	admin, host := online.MQTT{Broker: b, Key: signer()}, online.MQTT{Broker: b, Key: signer()}
	host.Broker.User = "computer"
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	type pair struct {
		b   online.Binding
		err error
	}
	ticket := make(chan string, 1)
	done := make(chan pair, 1)
	go func() {
		b, e := admin.Invite(ctx, func(cmd string) { ticket <- cmd }, func(_ context.Context, g online.Grant) bool {
			return g.HostID() == ssh.FingerprintSHA256(host.Key.PublicKey())
		})
		done <- pair{b, e}
	}()
	var cmd string
	select {
	case cmd = <-ticket:
	case r := <-done:
		t.Fatal(r.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	tok, e := online.ParseTicket(strings.TrimPrefix(cmd, "one2all pair "))
	if e != nil {
		t.Fatal(e)
	}
	binding, e := host.Pair(ctx, tok, "test", func(g online.Grant) bool { return g.AdminID() == ssh.FingerprintSHA256(admin.Key.PublicKey()) }, func(online.Binding) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	result := <-done
	if result.err != nil || result.b != binding {
		t.Fatal("pairing", result.err)
	}
	pc, phone := online.MQTTLink{MQTT: host, Binding: binding}, online.MQTTLink{MQTT: admin, Binding: result.b}
	opts := mesh.Options{LoopbackOnly: true}
	accepted := make(chan net.Conn, 1)
	stopped := make(chan error, 1)
	go func() {
		stopped <- pc.Register(ctx, binding.Grant, func(setup context.Context, offer string, send func(string) error) error {
			c, e := opts.Answer(setup, offer, send)
			if e == nil {
				accepted <- c
			}
			return e
		})
	}()
	var client net.Conn
	for {
		client, e = opts.Dial(ctx, func(ctx context.Context, s string) (string, error) {
			return phone.Exchange(ctx, binding.Grant.HostID(), s)
		})
		if !errors.Is(e, online.ErrOffline) || ctx.Err() != nil {
			break
		}
	}
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	var server net.Conn
	select {
	case server = <-accepted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer server.Close()
	shutdown()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("registration did not end")
	}
	server.SetDeadline(time.Now().Add(4 * time.Second))
	client.SetDeadline(time.Now().Add(4 * time.Second))
	payload := make([]byte, 256<<10)
	rand.Read(payload)
	buf := make([]byte, len(payload))
	go client.Write(payload)
	if _, e = io.ReadFull(server, buf); e != nil || !bytes.Equal(buf, payload) {
		t.Fatal("data depended on broker", e)
	}
}
