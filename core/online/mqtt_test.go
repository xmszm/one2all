package online

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"golang.org/x/crypto/ssh"
)

func BrokerFixture(t testing.TB) (Broker, func()) {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	server := mqtt.New(&mqtt.Options{Logger: slog.New(slog.DiscardHandler)})
	creds := auth.Users{}
	for _, name := range []string{"phone", "computer"} {
		creds[name] = auth.UserRule{Username: auth.RString(name), Password: "fixture-only", ACL: auth.Filters{"one2all/v1/#": auth.ReadWrite}}
	}
	if e := server.AddHook(new(auth.Hook), &auth.Options{Ledger: &auth.Ledger{Users: creds}}); e != nil {
		t.Fatal(e)
	}
	ln := listeners.NewTCP(listeners.Config{ID: "test", Address: "127.0.0.1:0", TLSConfig: &tls.Config{Certificates: s.TLS.Certificates, MinVersion: tls.VersionTLS12}})
	if e := server.AddListener(ln); e != nil {
		t.Fatal(e)
	}
	if e := server.Serve(); e != nil {
		t.Fatal(e)
	}
	closeBroker := sync.OnceFunc(func() { server.Close() })
	t.Cleanup(closeBroker)
	return Broker{Address: ln.Address(), User: "phone", Password: "fixture-only", roots: pool}, closeBroker
}
func TestMQTTIdentity(t *testing.T) {
	for _, addr := range []string{"mqtt://foo", "mqtts://user:pwd@host:8883", "a/b", "a#", "tls:0", "x:66000", "example.org:1883/path", "a;cmd"} {
		if _, e := BrokerAddress(addr); e == nil {
			t.Fatal(addr)
		}
	}
	if a, e := BrokerAddress("mqtts://Demo.test"); a != "demo.test:8883" || e != nil {
		t.Fatal(a, e)
	}
	for _, ticket := range []string{"a:8883/short", "a:8883/1111111111111111111111", ".a:8883/aaaaaaaaaaaaaaaaaaaaaa", "a:8883/aaaaaaaaaaaaaaaaaaaaaa;echo"} {
		if _, e := ParseTicket(ticket); e == nil {
			t.Fatal(ticket)
		}
	}
	a := newMailbox([]byte("a"), "pair", true)
	b := newMailbox([]byte("a"), "pair", false)
	data := a.aead.Seal(nil, nil, []byte("test"), []byte(a.pub))
	if _, e := b.aead.Open(nil, nil, data, []byte(b.sub)); e != nil {
		t.Fatal(e)
	}
	if _, e := a.aead.Open(nil, nil, data, []byte(a.sub)); e == nil {
		t.Fatal("reflected payload")
	}
}
func TestMQTTApprovalAndExchange(t *testing.T) {
	b, _ := BrokerFixture(t)
	admin := MQTT{b, testKey(t)}
	host := MQTT{b, testKey(t)}
	host.Broker.User = "computer"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	type result struct {
		b Binding
		e error
	}
	done := make(chan result, 1)
	ready := make(chan string, 1)
	for _, approve := range []bool{false, true} {
		go func() {
			v, e := admin.Invite(ctx, func(cmd string) { ready <- cmd }, func(_ context.Context, g Grant) bool {
				return approve && g.HostID() == ssh.FingerprintSHA256(host.Key.PublicKey())
			})
			done <- result{v, e}
		}()
		var cmd string
		select {
		case cmd = <-ready:
		case r := <-done:
			t.Fatal(r.e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		ticket, e := ParseTicket(strings.TrimPrefix(cmd, "one2all pair "))
		if e != nil || strings.Contains(cmd, b.Password) {
			t.Fatal("invalid command")
		}
		var saved Binding
		finish := make(chan error, 1)
		pcCtx, stop := context.WithCancel(ctx)
		go func() {
			_, e := host.Pair(pcCtx, ticket, "工作站", func(g Grant) bool { return g.AdminID() == ssh.FingerprintSHA256(admin.Key.PublicKey()) }, func(v Binding) error { saved = v; return nil })
			finish <- e
		}()
		r := <-done
		if !approve {
			stop()
			<-finish
			if r.e == nil || saved.Secret != "" {
				t.Fatal("rejection failed")
			}
			continue
		}
		if r.e != nil {
			t.Fatal(r.e)
		}
		if e := <-finish; e != nil {
			t.Fatal(e)
		}
		stop()
		if r.b != saved || !saved.Valid(b.Address) || saved.Secret == ticket.Secret {
			t.Fatal("binding mismatch")
		}
		phone, pc := MQTTLink{admin, saved}, MQTTLink{host, saved}
		sdp := "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=fingerprint:sha-256 FA:FF\r\na=candidate:1 1 udp 1 127.0.0.1 9 typ host\r\n"
		if _, err := pc.Exchange(ctx, saved.Grant.HostID(), sdp); !errors.Is(err, ErrDenied) {
			t.Fatal("role swap", err)
		}
		for range 2 {
			live, end := context.WithCancel(ctx)
			go func() {
				finish <- pc.Register(live, saved.Grant, func(_ context.Context, in string, send func(string) error) error { return send(in) })
			}()
			for {
				out, err := phone.Exchange(ctx, saved.Grant.HostID(), sdp)
				if errors.Is(err, ErrOffline) && ctx.Err() == nil {
					continue
				}
				if err != nil || out != sdp {
					t.Fatal(err)
				}
				break
			}
			end()
			<-finish
		}
	}
}
func TestMQTTRejectCredentialsAndUntrustedTLS(t *testing.T) {
	b, _ := BrokerFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, bad := range []Broker{{Address: b.Address, User: b.User, Password: b.Password}, {Address: b.Address, User: b.User, Password: "incorrect", roots: b.roots}} {
		m := newMailbox([]byte("fixture"), "pair", true)
		if e := bad.connect(ctx, m); e == nil {
			m.close()
			t.Fatal("untrusted broker or wrong password accepted")
		} else if strings.Contains(e.Error(), bad.Password) {
			t.Fatal("credential in error")
		}
	}
}

func TestCheckPhone(t *testing.T) {
	b, _ := BrokerFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.CheckPhone(ctx); err != nil {
		t.Fatal(err)
	}
	b.Password = "wrong"
	if err := b.CheckPhone(ctx); err == nil {
		t.Fatal("bad credential accepted")
	}
	cancel()
	if b.CheckPhone(ctx) == nil {
		t.Fatal("canceled check succeeded")
	}
}
