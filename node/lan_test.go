package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

func localFixture(t *testing.T, host, phone ssh.Signer) online.Binding {
	t.Helper()
	enc := base64.RawURLEncoding.EncodeToString
	g := online.Grant{Host: enc(host.PublicKey().Marshal()), Admin: enc(phone.PublicKey().Marshal()), Name: "test", Challenge: online.Nonce()}
	data, _ := json.Marshal([]string{"one2all-network-v2", "grant", g.Hub, g.Admin, g.Host, g.Name, g.Challenge})
	sig, e := phone.Sign(rand.Reader, data)
	if e != nil {
		t.Fatal(e)
	}
	g.Signature = enc(sig.Blob)
	return online.Binding{Grant: g, Secret: online.Nonce()}
}
func TestLANOwnerSSHAndRevoke(t *testing.T) {
	var ip string
	for _, candidate := range lanIPs() {
		if net.ParseIP(candidate).IsPrivate() {
			ip = candidate
			break
		}
	}
	if ip == "" {
		t.Skip("private interface not available")
	}
	dir := t.TempDir()
	t.Setenv("ONE2ALL_HOME", dir)
	srv, ln, err := startNode(nodeOptions{listen: net.JoinHostPort(ip, "0")})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go srv.serve(ln)
	host, err := loadHostKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	signer := func() ssh.Signer {
		_, priv, _ := ed25519.GenerateKey(rand.Reader)
		k, _ := ssh.NewSignerFromKey(priv)
		return k
	}
	phone := signer()
	binding := localFixture(t, host, phone)
	lan, err := binding.LAN()
	if err != nil {
		t.Fatal(err)
	}
	life, revoke := context.WithCancel(t.Context())
	defer revoke()
	srv.local.Store(&localOwner{life: life, admin: binding.Grant.AdminID(), challenge: binding.Grant.Challenge, lan: lan})
	connect := func(key ssh.Signer, proof bool) (*ssh.Client, error) {
		raw, e := net.DialTimeout("tcp4", ln.Addr().String(), time.Second)
		if e != nil {
			t.Fatal(e)
		}
		raw.SetDeadline(time.Now().Add(4 * time.Second))
		user := "phone"
		if proof {
			user = lan.User(localEndpoint(raw.LocalAddr()), localEndpoint(raw.RemoteAddr()))
		}
		c, ch, r, e := ssh.NewClientConn(raw, ln.Addr().String(), &ssh.ClientConfig{User: user, HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}})
		if e != nil {
			raw.Close()
			return nil, e
		}
		return ssh.NewClient(c, ch, r), nil
	}
	if _, e := connect(phone, false); e == nil {
		t.Fatal("granted independent LAN access")
	}
	if _, e := connect(signer(), true); e == nil {
		t.Fatal("wrong phone accepted")
	}
	c, e := connect(phone, true)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	s, e := c.NewSession()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Output("one2all sessions"); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	revoke()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("session survived revoke")
	}
	if _, e = connect(phone, true); e == nil {
		t.Fatal("reconnected with revoked binding")
	}
}
