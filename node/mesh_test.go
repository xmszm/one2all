package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	pty "github.com/aymanbagabas/go-pty"
	"golang.org/x/crypto/ssh"
	"one2all/core/mesh"
)

// No shell or process is started. Use the real node's read-only sessions
// operation to prove two direct connections see the same session pool.
func TestPeerSharesOnlineSessionsAndStops(t *testing.T) {
	t.Run("WebRTC", func(t *testing.T) { checkSharedPeer(t, false) })
	t.Run("QUIC", func(t *testing.T) { checkSharedPeer(t, true) })
}
func checkSharedPeer(t *testing.T, preferQUIC bool) {
	key := func() ssh.Signer {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		return signer
	}
	phone, host := key(), key()
	ctx, stop := context.WithTimeout(context.Background(), 14*time.Second)
	defer stop()
	srv := &server{cfg: onlineSSH(host, ssh.FingerprintSHA256(phone.PublicKey())), sess: &sessions{m: map[string]*session{"demo": {name: "demo", cmd: &pty.Cmd{}}}}}
	opts := mesh.Options{LoopbackOnly: true, IPv4Only: true, PreferQUIC: preferQUIC}
	handle := srv.meshHandler(ctx, opts)
	cfg := &ssh.ClientConfig{User: "test", Auth: []ssh.AuthMethod{ssh.PublicKeys(phone)}, HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Timeout: 4 * time.Second}
	connect := func() *ssh.Client {
		direct, err := opts.Dial(ctx, func(setup context.Context, offer string) (string, error) {
			reply := make(chan string, 1)
			failed := make(chan error, 1)
			go func() { failed <- handle(ctx, offer, func(s string) error { reply <- s; return nil }) }()
			select {
			case s := <-reply:
				return s, nil
			case e := <-failed:
				return "", e
			case <-setup.Done():
				return "", setup.Err()
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if mesh.IsQUIC(direct.RemoteAddr()) != preferQUIC {
			t.Fatal("unexpected transport")
		}
		direct.SetDeadline(time.Now().Add(7 * time.Second))
		conn, ch, r, e := ssh.NewClientConn(direct, "lab:2222", cfg)
		if e != nil {
			t.Fatal(e)
		}
		return ssh.NewClient(conn, ch, r)
	}
	check := func(cl *ssh.Client) {
		t.Helper()
		sess, e := cl.NewSession()
		if e != nil {
			t.Fatal(e)
		}
		defer sess.Close()
		out, e := sess.Output("one2all sessions")
		var rows []SessionInfo
		if e != nil || json.Unmarshal(out, &rows) != nil || len(rows) != 1 || rows[0].Name != "demo" {
			t.Fatal("session pool changed", e)
		}
	}
	peer := connect()
	defer peer.Close()
	check(peer)
	// The watch channel handles a request separately from global keepalives.
	probe, e := peer.NewSession()
	if e != nil {
		t.Fatal(e)
	}
	if ok, e := probe.SendRequest("one2all-rtt", true, nil); e != nil || !ok {
		t.Fatal("watch probe", e)
	}
	probe.Close()
	if path, ok := peer.RemoteAddr().(interface{ PathRTT() time.Duration }); !ok || path.PathRTT() <= 0 {
		t.Fatal("missing network timing")
	}
	again := connect()
	check(again)
	again.Close()
	stop()
	done := make(chan struct{})
	go func() { peer.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("peer stayed connected after owner stopped sharing")
	}
}
