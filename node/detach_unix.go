//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// startDetached 在新会话里启动，终端关掉（SIGHUP）、Ctrl+C 都管不到它。
func startDetached(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	cmd := newCmd()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, cmd.Start()
}

// isOne2all 看进程 pid 是不是和自己同一个程序；没有 /proc 时只看它还在不在。
func isOne2all(pid int) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
		return p == exe
	}
	proc, err := os.FindProcess(pid)
	return err == nil && proc.Signal(syscall.Signal(0)) == nil
}

// TODO: Linux 用 systemd --user，macOS 用 launchd。
func setAutostart(string, []string) error { return errAutostartUnsupported }
func removeAutostart() error              { return errAutostartUnsupported }
