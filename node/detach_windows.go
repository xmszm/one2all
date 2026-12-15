//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// isOne2all 看进程 pid 是不是和自己同一个 one2all.exe。
func isOne2all(pid int) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf[:n])), filepath.Clean(exe))
}

const (
	createNewProcessGroup  = 0x00000200 // 收不到原窗口的 Ctrl+C
	createBreakawayFromJob = 0x01000000 // 终端（如 VS Code）关掉时连带结束的作业管不到它
	createNoWindow         = 0x08000000 // 自己一个看不见的控制台，子进程也不弹窗
)

// startDetached 在后台启动 newCmd 做的命令，和当前窗口无关。
// 所在作业不允许脱离时，退回不脱离作业。
func startDetached(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	var err error
	for _, f := range []uint32{
		createNewProcessGroup | createNoWindow | createBreakawayFromJob,
		createNewProcessGroup | createNoWindow,
	} {
		cmd := newCmd()
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: f, HideWindow: true}
		if err = cmd.Start(); err == nil {
			return cmd, nil
		}
	}
	return nil, err
}

const (
	autostartKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	autostartValue = "one2all"
)

// setAutostart 写进当前用户的「登录后运行」（HKCU\…\Run），不需要管理员。
func setAutostart(exe string, args []string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	parts := []string{syscall.EscapeArg(exe)}
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return k.SetStringValue(autostartValue, strings.Join(parts, " "))
}

func removeAutostart() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(autostartValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// Only migrate this user's unchanged, matching login entry. Never enable it.
func moveLogin(old, next string, args []string) error {
	k, e := registry.OpenKey(registry.CURRENT_USER, autostartKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(e, registry.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	defer k.Close()
	value, _, e := k.GetStringValue(autostartValue)
	if errors.Is(e, registry.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	fields, e := windows.DecomposeCommandLine(value)
	if e != nil {
		return e
	}
	if len(fields) == 0 || !strings.EqualFold(fields[0], old) || !slices.Equal(fields[1:], args) {
		return nil
	}
	fields[0] = next
	return k.SetStringValue(autostartValue, windows.ComposeCommandLine(fields))
}
