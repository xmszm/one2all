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
	"testing"
)

func TestBrokerOwnerFile(t *testing.T) {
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
	b := online.Broker{Address: "test.invalid:8883", User: "desktop", Password: "fixture-credential"}
	g := online.Grant{Host: enc(key.PublicKey().Marshal()), Admin: enc(phone.PublicKey().Marshal()), Name: "PC", Challenge: online.Nonce(), Hub: "mqtts://" + b.Address}
	msg, _ := json.Marshal([]string{"one2all-network-v2", "grant", g.Hub, g.Admin, g.Host, g.Name, g.Challenge})
	sig, _ := phone.Sign(rand.Reader, msg)
	g.Signature = enc(sig.Blob)
	o := brokerOwner{b, online.Binding{Grant: g, Secret: online.Nonce()}}
	if err = o.save(home, key); err != nil {
		t.Fatal(err)
	}
	if o.save(home, key) == nil {
		t.Fatal("overwrote existing grant")
	}
	path := filepath.Join(home, brokerFile)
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
	if err = runBroker([]string{"off"}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("owner not removed")
	}
	if _, err = os.Stat(filepath.Join(home, "authorized_keys")); !os.IsNotExist(err) {
		t.Fatal("MQTT implicitly authorized LAN")
	}
}
