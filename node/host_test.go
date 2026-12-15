package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A deterministic PTY application, run instead of a user's configured shell.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "-l" && os.Getenv("ONE2ALL_TEST_PTY") == "reconnect" {
		fmt.Println("STARTED")
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			if scanner.Text() == "ping" {
				fmt.Println("REPLY")
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func testHostLink(t *testing.T, d *supervisor) ssh.Conn {
	t.Helper()
	pipe := func() (*os.File, *os.File) {
		r, w, e := os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		return r, w
	}
	r1, w1 := pipe()
	r2, w2 := pipe()
	a, b := &pipeConn{ReadCloser: r1, out: w2}, &pipeConn{ReadCloser: r2, out: w1}
	t.Cleanup(func() { a.Close(); b.Close() })
	go func() {
		c, channels, reqs, e := ssh.NewServerConn(a, onlineSSH(d.key, ssh.FingerprintSHA256(d.key.PublicKey())))
		if e != nil {
			return
		}
		defer c.Close()
		go ssh.DiscardRequests(reqs)
		for ch := range channels {
			go d.dispatch(ch)
		}
	}()
	c, _, reqs, e := ssh.NewClientConn(b, "host", &ssh.ClientConfig{User: "worker", HostKeyCallback: ssh.FixedHostKey(d.key.PublicKey()), Auth: []ssh.AuthMethod{ssh.PublicKeys(d.key)}})
	if e != nil {
		t.Fatal(e)
	}
	go ssh.DiscardRequests(reqs)
	t.Cleanup(func() { c.Close() })
	return c
}
func TestHostKeepsPTYOnWorkerReplacement(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	key, e := loadHostKey(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	d := &supervisor{host: &server{shell: exe, pools: new(sync.Map)}, key: key}
	defer d.host.forPhone("first").sess.kill("work")
	worker := &server{host: testHostLink(t, d), phone: "first"}
	attach := func() ssh.Channel {
		ch, reqs, e := worker.openHost(hostCall{Op: "attach", Name: "work", Cols: 90, Rows: 25, Env: []string{"ONE2ALL_TEST_PTY=reconnect"}})
		if e != nil {
			t.Fatal(e)
		}
		go ssh.DiscardRequests(reqs)
		return ch
	}
	expect := func(ch ssh.Channel, marker string) {
		t.Helper()
		done := make(chan bool, 1)
		go func() {
			var b [1024]byte
			var seen string
			for {
				n, err := ch.Read(b[:])
				seen += string(b[:n])
				if strings.Contains(seen, marker) {
					done <- true
					return
				}
				if err != nil {
					done <- false
					return
				}
			}
		}()
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("missing", marker)
			}
		case <-time.After(7 * time.Second):
			t.Fatal("timeout", marker)
		}
	}
	initial := attach()
	expect(initial, "STARTED")
	rows := worker.listSessions()
	if len(rows) != 1 || rows[0].PID == 0 || idlePools(d.host.pools) {
		t.Fatal("no active task")
	}
	worker.host.Close()
	worker.host = testHostLink(t, d)
	other := &server{host: worker.host, phone: "other"}
	if len(other.listSessions()) != 0 || other.killSession("work") {
		t.Fatal("cross-phone access")
	}
	resumed := attach()
	expect(resumed, "STARTED")
	io.WriteString(resumed, "ping\r\n")
	expect(resumed, "REPLY")
	next := worker.listSessions()
	if len(next) != 1 || next[0].PID != rows[0].PID || !next[0].Created.Equal(rows[0].Created) {
		t.Fatal("replaced PTY")
	}
	if !worker.killSession("work") || !idlePools(d.host.pools) {
		t.Fatal("host still busy")
	}
}
func TestStopMarkerMatchesExactWorker(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "node.pid.stopped")
	if explicitStop(dir, 42) {
		t.Fatal("missing marker")
	}
	if e := os.WriteFile(name, []byte("42"), 0600); e != nil {
		t.Fatal(e)
	}
	if explicitStop(dir, 43) || !explicitStop(dir, 42) || explicitStop(dir, 42) {
		t.Fatal("incorrect stop")
	}
}
