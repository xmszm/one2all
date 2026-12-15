package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateChecksAndBackup(t *testing.T) {
	a := nodeAsset{Name: assetName(), State: "uploaded", Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("new")))}
	tag, _, e := latestNode([]nodeRelease{{"v0.9.0", false, []nodeAsset{a}}, {"v0.10.0", false, []nodeAsset{a}}, {"v1.0.0", true, []nodeAsset{a}}, {"v1.0.0/..", false, []nodeAsset{a}}})
	if e != nil || tag != "v0.10.0" {
		t.Fatal(tag, e)
	}
	path := filepath.Join(t.TempDir(), "one2all")
	if e = os.WriteFile(path, []byte("old"), 0700); e != nil {
		t.Fatal(e)
	}
	check := func(file, want string) {
		t.Helper()
		b, e := os.ReadFile(file)
		if e != nil || string(b) != want {
			t.Fatal(e)
		}
	}
	run := func(body string, active bool) error {
		return installNode(path, a, strings.NewReader(body), func() bool { return active }, false)
	}
	for _, body := range []string{"bad", "new!", "ne"} {
		if run(body, false) == nil {
			t.Fatal("bad update accepted")
		}
		check(path, "old")
	}
	if run("new", true) != errRunning {
		t.Fatal("updated active node")
	}
	check(path, "old")
	if e = run("new", false); e != nil {
		t.Fatal(e)
	}
	check(path, "new")
	check(path+".previous", "old")
	if run("new", false) == nil {
		t.Fatal("overwrote backup")
	}
	path += ".next"
	if e = installNode(path, a, strings.NewReader("new"), func() bool { return false }, true); e != nil {
		t.Fatal(e)
	}
	check(path, "new")
	if installNode(path, a, strings.NewReader("new"), func() bool { return false }, true) == nil {
		t.Fatal("overwrote pinned binary")
	}
}

func TestResumeDirKeepsOnlyMatchingDownload(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"LOCALAPPDATA", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(key, root)
	}
	digest := strings.Repeat("a", 64)
	name := "download-" + digest + ".part"
	first, save, e := resumeDir(digest)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(first, name), []byte("incomplete"), 0600); e != nil {
		t.Fatal(e)
	}
	save()
	other, finish, e := resumeDir(strings.Repeat("b", 64))
	if e != nil {
		t.Fatal(e)
	}
	if entries, e := os.ReadDir(other); e != nil || len(entries) != 0 {
		t.Fatal("cross-version resume")
	}
	finish()
	resumed, cleanup, e := resumeDir(digest)
	if e != nil {
		t.Fatal(e)
	}
	defer cleanup()
	data, e := os.ReadFile(filepath.Join(resumed, name))
	if e != nil || string(data) != "incomplete" {
		t.Fatal("lost partial", e)
	}
}
