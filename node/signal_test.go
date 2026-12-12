package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSignalOwnerFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONE2ALL_HOME", home)
	key, err := loadHostKey(home)
	if err != nil {
		t.Fatal(err)
	}
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	phone, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	g := online.Grant{Host: enc(key.PublicKey().Marshal()), Admin: enc(phone.PublicKey().Marshal()), Name: "PC", Challenge: online.Nonce()}
	msg, _ := json.Marshal([]string{"one2all-network-v2", "grant", g.Hub, g.Admin, g.Host, g.Name, g.Challenge})
	sig, _ := phone.Sign(rand.Reader, msg)
	g.Signature = enc(sig.Blob)
	o := signalOwner{online.DefaultHub, online.Binding{Grant: g, Secret: online.Nonce()}}
	if err = o.save(home, key); err != nil {
		t.Fatal(err)
	}
	if o.save(home, key) == nil {
		t.Fatal("overwrote existing grant")
	}
	path := filepath.Join(home, ownerFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readOwner(raw, key)
	if err != nil || got != o {
		t.Fatal("owner not restored", err)
	}
	if _, err = readOwner(raw, phone); err == nil {
		t.Fatal("wrong host accepted")
	}
	if err = moveOwner(home, key, raw, o, "https://other.test"); err != nil {
		t.Fatal(err)
	}
	moved, _ := os.ReadFile(path)
	next, e := readOwner(moved, key)
	if e != nil || next.Address != "https://other.test" || next.Binding != o.Binding {
		t.Fatal("migration changed trust")
	}
	if err = runSignal([]string{"off"}); err != nil {
		t.Fatal(err)
	}
	if moveOwner(home, key, moved, next, o.Address) == nil {
		t.Fatal("revoked owner restored")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("owner not removed")
	}
	if _, err = os.Stat(filepath.Join(home, "authorized_keys")); !os.IsNotExist(err) {
		t.Fatal("Signal implicitly authorized LAN")
	}
}

func TestSessionIsolationByPhone(t *testing.T) {
	lan := &server{pools: new(sync.Map)}
	peer := &server{pools: lan.pools}
	a := lan.forPhone("phoneA")
	b := peer.forPhone("phoneB")
	again := peer.forPhone("phoneA")
	a.sess.m["main"] = &session{name: "main"}
	if again.sess != a.sess || b.sess == a.sess || b.sess.m["main"] != nil {
		t.Fatal("session namespace not scoped to key")
	}
	if lan.forPhone("pairing-code").sess == lan.forPhone("pairing-code").sess {
		t.Fatal("unidentified clients shared a session")
	}
}
