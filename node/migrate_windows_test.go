//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestLegacyLaunchIsExact(t *testing.T) {
	const path = `C:\Program Files\one2all\one2all.exe`
	for _, role := range []string{"node", "daemon", "start"} {
		if !legacyArgs([]string{strings.ToUpper(path), role, "-listen", ":2222"}, path, role, 2222) {
			t.Fatal(role)
		}
		for _, args := range [][]string{nil, {path, role}, {path + ".old", role, "-listen", ":2222"}, {path, "something", "-listen", ":2222"}, {path, role, "-listen", ":1234"}, {path, role, "-listen", ":2222", "-pair"}} {
			if legacyArgs(args, path, role, 2222) {
				t.Fatal("unsafe legacy detection", args)
			}
		}
	}
}
