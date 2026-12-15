package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
	"one2all/core/version"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func upgradeFixture(t *testing.T) (*server, *nodeUpdater) {
	t.Helper()
	dir := t.TempDir()
	host, e := loadHostKey(dir)
	if e != nil {
		t.Fatal(e)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	phone, _ := ssh.NewSignerFromKey(priv)
	b := localFixture(t, host, phone)
	if e = (signalOwner{Address: online.DefaultHub, Binding: b}).save(dir, host); e != nil {
		t.Fatal(e)
	}
	u := &nodeUpdater{dir: dir, host: host, pools: new(sync.Map), metadata: func() (string, nodeAsset, error) { return "v99.1.0", nodeAsset{}, nil }}
	base := &server{pools: u.pools, updater: u}
	return base.forPhone(b.Grant.AdminID()), u
}
func TestManagedUpdateConsentAndIdle(t *testing.T) {
	s, u := upgradeFixture(t)
	apply := []string{"apply", "v99.1.0"}
	calls := 0
	restart := make(chan string, 1)
	u.finish = func(tag string) { restart <- tag }
	u.install = func(tag string, _ nodeAsset, blocked func() bool) error {
		calls++
		if blocked() {
			return errRunning
		}
		return nil
	}
	if r := s.upgrade([]string{"check"}); r.Result != "available" || r.Running != version.Tag || r.Target != apply[1] {
		t.Fatal(r)
	}
	for _, args := range [][]string{nil, {"apply", version.Tag}, {"apply", "v99.1.0;foo"}, {"apply", "v99.1.1"}, {"apply", "v99.1.0", "url"}} {
		if s.upgrade(args).Result == "restarting" {
			t.Fatal(args)
		}
	}
	other := &server{updater: u, phone: "another"}
	if other.upgrade(apply).Result != "unsupported" {
		t.Fatal("wrong phone")
	}
	u.pools.Store("other", &sessions{m: map[string]*session{"detached": {}}})
	if s.upgrade(apply).Result != "tasks" || calls != 0 {
		t.Fatal("detached work")
	}
	u.pools.Delete("other")
	s.work(func() int {
		if s.upgrade(apply).Result != "tasks" {
			t.Fatal("operation in progress")
		}
		return 0
	})
	if s.upgrade(apply).Result != "restarting" || calls != 1 {
		t.Fatal("expected upgrade")
	}
	s.work(func() int { t.Fatal("admission not closed"); return 1 })
	select {
	case tag := <-restart:
		if tag != apply[1] {
			t.Fatal(tag)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no restart")
	}
}
func TestManagedUpdateRechecksGrantAndSessions(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		s, u := upgradeFixture(t)
		u.install = func(_ string, _ nodeAsset, blocked func() bool) error {
			if revoke {
				if e := os.Remove(filepath.Join(u.dir, ownerFile)); e != nil {
					t.Fatal(e)
				}
			} else {
				u.pools.Store("other", &sessions{m: map[string]*session{"late": {}}})
			}
			if !blocked() {
				t.Fatal("late change ignored")
			}
			return errRunning
		}
		r := s.upgrade([]string{"apply", "v99.1.0"})
		if r.Result != "tasks" && r.Result != "unsupported" || !u.work.TryLock() {
			t.Fatal(r)
		}
		u.work.Unlock()
	}
}
