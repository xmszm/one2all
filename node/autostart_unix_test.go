//go:build !windows

package main

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

func TestLoginEntries(t *testing.T) {
	path, raw, err := loginEntry("darwin", "/a & b", []string{"node"})
	if err != nil || !strings.HasSuffix(path, ".plist") || xml.Unmarshal(raw, new(any)) != nil || !strings.Contains(string(raw), "&amp;") {
		t.Fatal(path, string(raw), err)
	}
	_, raw, err = loginEntry("linux", "/a b%u", []string{"start"})
	if err != nil || !strings.Contains(string(raw), `Exec="/a b%%u" "start"`) {
		t.Fatal(string(raw), err)
	}
	if _, _, err = loginEntry("linux", "/bad\nExec=cmd", nil); err == nil {
		t.Fatal("invalid path")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	if e := setAutostart("/a", []string{"start"}); e != nil {
		t.Fatal(e)
	}
	if setAutostart("/b", []string{"start"}) == nil {
		t.Fatal("overwrote unrelated entry")
	}
	f, _, _ := loginFile("", nil)
	if e := removeAutostart(); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(f); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
