package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPairingNodeChecksIdentity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ONE2ALL_HOME", dir)
	srv, ln, err := startNode(nodeOptions{listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go srv.serve(ln)
	port := ln.Addr().(*net.TCPAddr).Port
	if old, e := pairingNode(dir, port); e != nil || old != nil {
		t.Fatal("compatible node should be reused", e)
	}
	other := t.TempDir()
	if _, e := pairingNode(other, port); e == nil {
		t.Fatal("missing identity accepted")
	}
	if _, e := os.Stat(filepath.Join(other, "host_ed25519")); !os.IsNotExist(e) {
		t.Fatal("probe created an identity")
	}
	if _, e := loadHostKey(other); e != nil {
		t.Fatal(e)
	}
	if _, e := pairingNode(other, port); e == nil {
		t.Fatal("wrong host accepted")
	}
}
func TestPairingNodeForeignPort(t *testing.T) {
	for _, banner := range []string{"SSH-2.0-OpenSSH", "SSH-2.0-one2all-unknown", ""} {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			if c, e := ln.Accept(); e == nil {
				fmt.Fprintln(c, banner)
				c.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		_, e := pairingNode(t.TempDir(), port)
		ln.Close()
		if e == nil {
			t.Fatal("foreign listener accepted", banner)
		}
		if old, e := pairingNode(t.TempDir(), port); e != nil || old != nil {
			t.Fatal("free port rejected", e)
		}
	}
}
func TestUpgradeRequiresExplicitConsent(t *testing.T) {
	old := legacyNode{path: "test", autostart: true}
	for _, input := range []string{"", "\n", "no\n", "yes\n", "upgrade", "upgrade\r\n"} {
		if old.confirm(bufio.NewReader(strings.NewReader(input)), io.Discard) != (input == "upgrade\r\n") {
			t.Fatal("wrong decision")
		}
	}
}
func TestStopKeepsOtherPidFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ONE2ALL_HOME", dir)
	path := filepath.Join(dir, "node.pid")
	if e := os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0600); e != nil {
		t.Fatal(e)
	}
	if killPID("node.pid") {
		t.Fatal("self kill")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("deleted PID before checking identity", err)
	}
}
