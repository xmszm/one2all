//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const connectionRefused = windows.WSAECONNREFUSED

var errLegacyChanged = errors.New("无法确认旧版后台节点归属或状态已改变。请保存工作后用原程序执行 stop，再重新配对")

// Keep the original process handles, not just PIDs, across user input. Never
// execute a binary found through a PID file or a startup entry.
type legacyProcess struct {
	pid    int32
	handle windows.Handle
	path   string
}

func (p legacyProcess) alive() bool {
	event, err := windows.WaitForSingleObject(p.handle, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}
func (p legacyProcess) stop() error {
	if !p.alive() {
		return errLegacyChanged
	}
	if e := windows.TerminateProcess(p.handle, 1); e != nil {
		return e
	}
	event, e := windows.WaitForSingleObject(p.handle, 3000)
	if e != nil || event != windows.WAIT_OBJECT_0 {
		return errors.New("等待旧进程退出超时")
	}
	return nil
}
func legacyPID(dir, role string) int32 {
	b, e := os.ReadFile(filepath.Join(dir, role+".pid"))
	if e != nil {
		return 0
	}
	pid, e := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 32)
	if e != nil || pid <= 0 || pid == int64(os.Getpid()) {
		return 0
	}
	return int32(pid)
}
func legacyArgs(args []string, path, role string, port int) bool {
	return len(args) == 4 && strings.EqualFold(filepath.Clean(args[0]), path) && slices.Equal(args[1:], []string{role, "-listen", fmt.Sprintf(":%d", port)})
}
func openLegacy(dir, role string, port int) (legacyProcess, error) {
	pid := legacyPID(dir, role)
	if pid == 0 {
		return legacyProcess{}, errLegacyChanged
	}
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if e != nil {
		return legacyProcess{}, errLegacyChanged
	}
	ok := false
	defer func() {
		if !ok {
			windows.CloseHandle(h)
		}
	}()
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return legacyProcess{}, errLegacyChanged
	}
	defer token.Close()
	me, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return legacyProcess{}, e
	}
	owner, e := token.GetTokenUser()
	if e != nil || !owner.User.Sid.Equals(me.User.Sid) {
		return legacyProcess{}, errLegacyChanged
	}
	p, e := process.NewProcess(pid)
	if e != nil {
		return legacyProcess{}, errLegacyChanged
	}
	path, e := p.Exe()
	if e != nil || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), "one2all.exe") {
		return legacyProcess{}, errLegacyChanged
	}
	args, e := p.CmdlineSlice()
	if e != nil || !legacyArgs(args, path, role, port) {
		return legacyProcess{}, errLegacyChanged
	}
	result := legacyProcess{pid, h, path}
	if !result.alive() {
		return legacyProcess{}, errLegacyChanged
	}
	ok = true
	return result, nil
}
func legacyLogin(path string, port int) bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, autostartKey, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	raw, _, e := k.GetStringValue(autostartValue)
	if e != nil {
		return false
	}
	args, e := windows.DecomposeCommandLine(raw)
	return e == nil && legacyArgs(args, path, "start", port)
}
func inspectLegacy(dir string, port int, key ssh.PublicKey) (*legacyNode, error) {
	daemon, e := openLegacy(dir, "daemon", port)
	if e != nil {
		return nil, e
	}
	node, e := openLegacy(dir, "node", port)
	if e != nil {
		windows.CloseHandle(daemon.handle)
		return nil, e
	}
	closeHandles := func() { windows.CloseHandle(node.handle); windows.CloseHandle(daemon.handle) }
	check := func() error {
		if !daemon.alive() || !node.alive() || legacyPID(dir, "node") != node.pid || legacyPID(dir, "daemon") != daemon.pid || !strings.EqualFold(daemon.path, node.path) {
			return errLegacyChanged
		}
		p, e := process.NewProcess(node.pid)
		if e != nil {
			return errLegacyChanged
		}
		parent, e := p.Ppid()
		if e != nil || parent != daemon.pid {
			return errLegacyChanged
		}
		listeners, e := psnet.ConnectionsPid("tcp", node.pid)
		if e != nil {
			return errLegacyChanged
		}
		for _, l := range listeners {
			if l.Status == "LISTEN" && l.Laddr.Port == uint32(port) {
				return nil
			}
		}
		return errLegacyChanged
	}
	if e = check(); e != nil {
		closeHandles()
		return nil, e
	}
	old := &legacyNode{path: node.path, close: closeHandles, autostart: legacyLogin(node.path, port)}
	old.stop = func() error {
		if b, e := localBanner(port); e != nil || b != legacyBanner {
			return errLegacyChanged
		}
		if e := verifyLocalHost(port, key); e != nil {
			return e
		}
		if e := check(); e != nil {
			return e
		}
		if old.autostart && !legacyLogin(node.path, port) {
			return errLegacyChanged
		}
		if e := daemon.stop(); e != nil {
			return e
		}
		return node.stop()
	}
	return old, nil
}
