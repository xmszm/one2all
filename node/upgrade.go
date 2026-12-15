package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/distribution"
	"one2all/core/version"
)

// Shared by every transport and phone on one supervised node. Routine watches
// never block upgrades. Anything that can run a job holds the read side.
type nodeUpdater struct {
	dir      string
	host     ssh.Signer
	pools    *sync.Map
	busy     sync.Mutex
	work     sync.RWMutex
	metadata func() (string, nodeAsset, error)
	install  func(string, nodeAsset, func() bool) error
	finish   func(string)
}

func (s *server) work(fn func() int) int {
	if u := s.updater; u != nil {
		if !u.work.TryRLock() {
			return 1
		}
		defer u.work.RUnlock()
	}
	return fn()
}
func (u *nodeUpdater) allowed(phone string) bool {
	if phone == "" || phone == "pairing-code" {
		return false
	}
	raw, e := os.ReadFile(filepath.Join(u.dir, ownerFile))
	if e != nil {
		return false
	}
	owner, e := readOwner(raw, u.host)
	return e == nil && owner.Binding.Grant.AdminID() == phone
}
func (u *nodeUpdater) idle() bool {
	idle := true
	u.pools.Range(func(_, value any) bool {
		table := value.(*sessions)
		table.mu.Lock()
		idle = len(table.m) == 0
		table.mu.Unlock()
		return idle
	})
	return idle
}
func (s *server) upgrade(args []string) version.Upgrade {
	reply := version.Upgrade{Running: version.Tag, Result: "unsupported"}
	u := s.updater
	if u == nil || !u.allowed(s.phone) {
		return reply
	}
	check := len(args) == 1 && args[0] == "check"
	if !check && (len(args) != 2 || args[0] != "apply" || version.Number(args[1]) <= version.Number(version.Tag)) {
		reply.Result = "invalid"
		return reply
	}
	if !u.busy.TryLock() {
		reply.Result = "busy"
		return reply
	}
	defer func() {
		if reply.Result != "restarting" {
			u.busy.Unlock()
		}
	}()
	// Resolve afresh on apply. The phone can only confirm the exact newest tag.
	tag, asset, e := u.metadata()
	if e != nil || version.Number(tag) < 0 {
		reply.Result = "metadata"
		return reply
	}
	if version.Number(tag) <= version.Number(version.Tag) {
		reply.Result = "current"
		return reply
	}
	reply.Target = tag
	if check {
		reply.Result = "available"
		return reply
	}
	if args[1] != tag {
		reply.Result = "changed"
		return reply
	}
	if !u.work.TryLock() {
		reply.Result = "tasks"
		return reply
	}
	idle := u.idle()
	u.work.Unlock()
	if !idle {
		reply.Result = "tasks"
		return reply
	}
	// Download without freezing input. Close admission and check every phone's
	// detached sessions and the local grant again immediately before the swap.
	locked := false
	reply.Result = "install"
	err := u.install(tag, asset, func() bool {
		if !u.allowed(s.phone) {
			reply.Result = "unsupported"
			return true
		}
		locked = u.work.TryLock()
		if !locked || !u.idle() {
			reply.Result = "tasks"
			return true
		}
		return false
	})
	if err != nil || !locked {
		if locked {
			u.work.Unlock()
		}
		if errors.Is(err, distribution.ErrIntegrity) {
			reply.Result = "integrity"
		}
		log.Printf("电脑更新未完成（%s）", reply.Result)
		return reply
	}
	// Keep admission closed until exit. The phone only declares success once
	// a fresh, authenticated monitor reports the requested version.
	reply.Result = "restarting"
	time.AfterFunc(time.Second, func() { u.finish(tag) })
	return reply
}

func desktopPath(exe, tag string) string {
	if version.Number(filepath.Base(filepath.Dir(exe))) > 0 {
		return filepath.Join(filepath.Dir(filepath.Dir(exe)), tag, filepath.Base(exe))
	}
	return exe
}
func stageDesktop(tag string, a nodeAsset, blocked func() bool) error {
	path, e := os.Executable()
	if e != nil {
		return e
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return e
	}
	target := desktopPath(path, tag)
	dir, e := os.MkdirTemp("", "one2all-upgrade-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	asset := distribution.Asset{Tag: tag, Name: a.Name, Digest: strings.TrimPrefix(a.Digest, "sha256:"), Size: a.Size}
	file, e := asset.Fetch(context.Background(), dir, false, nil)
	if e != nil {
		return e
	}
	r, e := os.Open(file)
	if e != nil {
		return e
	}
	defer r.Close()
	if target != path {
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
	}
	backup := path + ".previous-" + version.Tag
	if e = installWithBackup(target, backup, a, r, blocked, target != path); e != nil {
		return e
	}
	if !matchesRelease(target, tag) {
		if target != path {
			return errors.Join(errors.New("新版启动校验失败"), os.Remove(target))
		}
		return errors.Join(errors.New("新版启动校验失败"), os.Rename(target, target+".failed-"+tag), os.Rename(backup, path))
	}
	return nil
}
func matchesRelease(file, tag string) bool {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	b, e := exec.CommandContext(ctx, file, "version").Output()
	return e == nil && strings.TrimSpace(string(b)) == "one2all "+tag
}
func restartUpdated(exe string, args []string, tag string) error {
	if version.Number(tag) <= version.Number(version.Tag) {
		return errors.New("更新版本无效")
	}
	exe, e := filepath.EvalSymlinks(exe)
	if e != nil {
		return e
	}
	next := desktopPath(exe, tag)
	if !matchesRelease(next, tag) {
		return errors.New("新版校验未通过")
	}
	loginArgs := append([]string{"start"}, args...)
	if next != exe {
		if e = moveLogin(exe, next, loginArgs); e != nil {
			return fmt.Errorf("无法切换已有登录项: %w", e)
		}
	}
	cmd := exec.Command(next, append([]string{"daemon"}, args...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if e = cmd.Start(); e != nil {
		if next != exe {
			_ = moveLogin(next, exe, loginArgs)
		}
		return e
	}
	_ = cmd.Process.Release()
	return nil
}
