//go:build !windows

package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Login entries are user-visible, removable and never run as a system service.
func loginEntry(platform, exe string, args []string) (string, []byte, error) {
	var out bytes.Buffer
	for _, v := range append([]string{exe}, args...) {
		if strings.ContainsAny(v, "\x00\n\r\t") {
			return "", nil, errors.New("登录启动参数包含控制字符")
		}
	}
	switch platform {
	case "darwin":
		out.WriteString(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>io.github.xmszm.one2all</string><key>RunAtLoad</key><true/><key>ProgramArguments</key><array>`)
		for _, v := range append([]string{exe}, args...) {
			out.WriteString("<string>")
			if err := xml.EscapeText(&out, []byte(v)); err != nil {
				return "", nil, err
			}
			out.WriteString("</string>")
		}
		out.WriteString("</array></dict></plist>\n")
		// launchd owns this foreground service; never run a detached child under it.
		return "LaunchAgents/io.github.xmszm.one2all.plist", out.Bytes(), nil
	case "linux":
		out.WriteString("[Desktop Entry]\nType=Application\nName=one2all\nTerminal=false\nExec=")
		escape := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
		for i, v := range append([]string{exe}, args...) {
			if i > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(`"` + escape.Replace(v) + `"`)
		}
		out.WriteByte('\n')
		return "autostart/one2all.desktop", out.Bytes(), nil
	}
	return "", nil, errAutostartUnsupported
}
func loginFile(exe string, args []string) (string, []byte, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", nil, err
	}
	if runtime.GOOS == "darwin" {
		home, e := os.UserHomeDir()
		if e != nil {
			return "", nil, e
		}
		base = filepath.Join(home, "Library")
		if len(args) > 0 {
			args[0] = "node"
		}
	}
	name, data, e := loginEntry(runtime.GOOS, exe, args)
	return filepath.Join(base, name), data, e
}
func setAutostart(exe string, args []string) error {
	file, data, e := loginFile(exe, args)
	if e != nil {
		return e
	}
	dir := filepath.Dir(file)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if old, e := os.ReadFile(file); e == nil && !bytes.Equal(old, data) {
		return errors.New("已有其他登录启动项，请先检查并关闭旧配置：" + file)
	} else if e != nil && !os.IsNotExist(e) {
		return e
	}
	return writeLogin(file, data)
}
func writeLogin(file string, data []byte) error {
	tmp, e := os.CreateTemp(filepath.Dir(file), ".one2all-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(data)
	if err := tmp.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), file)
}
func removeAutostart() error {
	file, _, e := loginFile("", nil)
	if e != nil {
		return e
	}
	e = os.Remove(file)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

func moveLogin(old, next string, args []string) error {
	file, want, e := loginFile(old, args)
	if e != nil {
		return e
	}
	data, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || !bytes.Equal(data, want) {
		return e
	}
	_, updated, e := loginFile(next, args)
	if e != nil {
		return e
	}
	return writeLogin(file, updated)
}
