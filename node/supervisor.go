package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/version"
)

type supervisor struct {
	host *server
	key  ssh.Signer
	gate sync.RWMutex
	args []string
}

type workerResult struct {
	ready, retire bool
	pid           int
	next          string
	err           error
}

func (d *supervisor) dispatch(ch ssh.NewChannel) {
	// Never wait for a long-lived attach when deciding to retire the host.
	// Conversely, don't admit new terminals during the short retirement handoff.
	if !d.gate.TryRLock() {
		ch.Reject(ssh.ResourceShortage, "reconnecting")
		return
	}
	defer d.gate.RUnlock()
	d.host.hostSession(ch)
}

func (d *supervisor) runWorker(exe, tag string, activate func() error) (res workerResult) {
	cmd := exec.Command(exe, append([]string{"node", "-managed", "-hosted"}, d.args...)...)
	cmd.Stderr = os.Stderr
	if home, e := os.UserHomeDir(); e == nil {
		cmd.Dir = home
	}
	input, e := cmd.StdinPipe()
	if e != nil {
		res.err = e
		return
	}
	defer input.Close()
	output, e := cmd.StdoutPipe()
	if e != nil {
		res.err = e
		return
	}
	defer output.Close()
	if e = cmd.Start(); e != nil {
		res.err = e
		return
	}
	res.pid = cmd.Process.Pid
	// The timer owns this child only, never a PID read from disk.
	timer := time.AfterFunc(15*time.Second, func() { _ = cmd.Process.Kill() })
	defer func() {
		timer.Stop()
		if e := cmd.Wait(); res.err == nil {
			res.err = e
		}
	}()
	pipe := &pipeConn{ReadCloser: output, out: input}
	defer pipe.Close()
	conn, chans, control, e := ssh.NewServerConn(pipe, onlineSSH(d.key, ssh.FingerprintSHA256(d.key.PublicKey())))
	if e != nil {
		res.err = e
		return
	}
	defer conn.Close()
	r, ok := <-control
	if !ok || r.Type != "ready-v1" || string(r.Payload) != tag || !timer.Stop() {
		res.err = errors.New("节点启动确认失败")
		return
	}
	if activate != nil {
		if e = activate(); e != nil {
			r.Reply(false, nil)
			res.err = e
			return
		}
	}
	if e = r.Reply(true, nil); e != nil {
		res.err = e
		return
	}
	res.ready = true
	// A new worker may use the previous PTY host until the last shell exits.
	// Replacing the host during a transfer or a pending update is never allowed.
	var tick <-chan time.Time
	if tag != version.Tag {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case ch, ok := <-chans:
			if !ok {
				chans = nil
				continue
			}
			go d.dispatch(ch)
		case r, ok := <-control:
			if !ok {
				return
			}
			valid := r.Type == "upgrade" && res.next == "" && version.Number(string(r.Payload)) > version.Number(tag)
			if valid {
				res.next = string(r.Payload)
				tick = nil
			}
			r.Reply(valid, nil)
		case <-tick:
			if !d.gate.TryLock() {
				continue
			}
			if idlePools(d.host.pools) {
				approved, _, _ := conn.SendRequest("retire", true, nil)
				if approved {
					res.retire = true
					// Retain the gate until the worker has exited.
					return
				}
			}
			d.gate.Unlock()
		}
	}
}

func rollbackWorker(previous, next, oldTag, tag string, args []string) error {
	if previous != next {
		return moveLogin(next, previous, append([]string{"start"}, args...))
	}
	backup := previous + ".previous-" + oldTag
	if !matchesRelease(backup, oldTag) {
		return errors.New("旧版备份不可用")
	}
	return restoreExecutable(next, backup, tag)
}
func restoreExecutable(path, backup, tag string) error {
	failed := path + ".failed-" + tag + "-" + fmt.Sprint(time.Now().UnixNano())
	if e := os.Rename(path, failed); e != nil {
		return e
	}
	if e := os.Rename(backup, path); e != nil {
		return errors.Join(e, os.Rename(failed, path))
	}
	return nil
}

func runDaemon(args []string) error {
	flags := flag.NewFlagSet("daemon", flag.ContinueOnError)
	o := nodeFlags(flags)
	if e := flags.Parse(args); e != nil {
		return e
	}
	shell, e := resolveShell(o.shell)
	if e != nil {
		return e
	}
	dir, e := configDir()
	if e != nil {
		return e
	}
	key, e := loadHostKey(dir)
	if e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return e
	}
	d := supervisor{host: &server{shell: shell, pools: new(sync.Map)}, key: key, args: args}
	writePID("daemon.pid")
	log.Printf("会话宿主已启动（进程 %d）", os.Getpid())
	tag := version.Tag
	delay := restartMin
	var previous, oldTag string
	for {
		os.Remove(filepath.Join(dir, "node.pid.stopped"))
		began := time.Now()
		res := d.runWorker(exe, tag, func() error {
			if previous != "" && previous != exe {
				return moveLogin(previous, exe, append([]string{"start"}, args...))
			}
			return nil
		})
		if previous != "" && !res.ready {
			log.Printf("新版启动未完成，正在恢复 %s: %v", oldTag, res.err)
			if e = rollbackWorker(previous, exe, oldTag, tag, args); e == nil {
				exe, tag = previous, oldTag
				previous = ""
				continue
			}
			log.Printf("自动恢复未完成，保留会话：%v", e)
		}
		if res.ready {
			previous = ""
		}
		if res.next != "" {
			previous, oldTag = exe, tag
			tag = res.next
			exe = desktopPath(exe, tag)
			delay = restartMin
			continue
		}
		if res.retire {
			d.gate.Unlock()
			// No hosted shell or ephemeral job remains. Refresh the supervisor too.
			next := exec.Command(exe, append([]string{"daemon"}, args...)...)
			next.Stdout, next.Stderr = os.Stdout, os.Stderr
			if err := next.Start(); err == nil {
				next.Process.Release()
				return nil
			} else {
				log.Printf("更新会话宿主未完成：%v", err)
			}
		}
		if time.Since(began) > time.Minute {
			delay = restartMin
		}
		log.Printf("节点退出（%v），%v 后重启", res.err, delay)
		time.Sleep(delay)
		delay = min(delay*2, restartMax)
		// The current worker may be newer than this supervisor. A verified stop
		// records its exact child PID; a crash or missing file does not. Never kill by a mismatched path.
		if res.ready && explicitStop(dir, res.pid) {
			return nil
		}
	}
}
