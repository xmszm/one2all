package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestInstallerCommand(t *testing.T) {
	var meta struct {
		Version string
		Android struct {
			Identifier  string
			Permissions []string
		}
	}
	b, err := os.ReadFile("mygo.json")
	if err != nil || json.Unmarshal(b, &meta) != nil || "v"+meta.Version != releaseTag {
		t.Fatal("release manifest out of date")
	}
	if meta.Android.Identifier != "io.github.xmszm.one2all" {
		t.Fatal("unexpected Android application ID", meta.Android.Identifier)
	}
	for _, permission := range meta.Android.Permissions {
		if strings.HasSuffix(permission, "INSTALL_PACKAGES") {
			t.Fatalf("不应申请安装权限: %s", permission)
		}
	}
	if !strings.HasSuffix(releaseBase, "/"+installerTag+"/") {
		t.Fatal("installer version mismatch")
	}
	for _, cmd := range []string{"one2all link o2a2:abc_-123", "one2all join o2n2:demo123"} {
		for i, hash := range []string{psHash, shHash} {
			got := installCommand(cmd, i)
			if len(hash) != 64 || !strings.Contains(got, releaseBase+"install.") || !strings.Contains(got, hash) || strings.Count(got, cmd[8:]) != 1 || strings.ContainsAny(got, "\r\n") {
				t.Fatal("incorrect download command", i)
			}
		}
		if installCommand(cmd, 2) != cmd {
			t.Fatal("offline command changed")
		}
	}
	for _, s := range []string{"one2all link o2a2:foo;echo", "one2all join o2n1:test", "one2all join o2n2:test\n", "one2all link o2a2:$(foo)", "one2all join o2a2:foo", ""} {
		if installCommand(s, 0) != "" || installCommand(s, 1) != "" {
			t.Fatal("unsafe command accepted")
		}
	}
}
func TestFirstInstallPicker(t *testing.T) {
	a := newApp(nil, nil)
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.adding.Set(true)
	cmd := "one2all link o2a2:abc"
	a.linkCmd.Set(cmd)
	tt.Advance(time.Second)
	for i, label := range []string{"Windows", "Mac / Linux"} {
		if i > 0 {
			press(t, tt, label)
		}
		press(t, tt, "复制一键安装并配对")
		if tt.Clipboard() != quickInstall(cmd, i) || !tt.HasText("再次复制一键命令") {
			t.Fatal("quick install failed", label)
		}
		press(t, tt, "复制双重校验命令")
		if tt.Clipboard() != installCommand(cmd, i) {
			t.Fatal(label, tt.Texts())
		}
	}
	if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func TestV3Installer(t *testing.T) {
	cmd := "one2all pair o2p3:ABCDEFGHIJKLMNOPQRSTUA"
	for i := range 3 {
		got := installCommand(cmd, i)
		if strings.Count(got, "o2p3:") != 1 {
			t.Fatal(got)
		}
		if i == 0 && (!strings.HasPrefix(got, "powershell.exe -NoProfile") || strings.Contains(got, "$")) {
			t.Fatal("parent shell could expand installer")
		}
		for _, s := range []string{cmd + ";echo", cmd + "&", strings.Replace(cmd, "o2p3", "foo$bar", 1), cmd + "\n"} {
			if installCommand(s, i) != "" {
				t.Fatal("shell metacharacters")
			}
		}
	}
}

func TestFirstInstallSingleLine(t *testing.T) {
	if b, err := hex.DecodeString(installerCommit); err != nil || len(b) != 20 {
		t.Fatal("must use full commit")
	}
	cmd := "one2all pair o2p3:ABCDEFGHIJKLMNOPQRSTUA"
	for platform, file := range []string{"install.ps1", "install.sh"} {
		got := quickInstall(cmd, platform)
		if len(got) > []int{220, 180}[platform] || strings.ContainsAny(got, "\r\n") || !strings.Contains(got, quickBase+file) || !strings.Contains(got, installerCommit) || !strings.Contains(got, cmd[8:]) || strings.Count(got, "o2p3:") != 1 {
			t.Fatal("expected compact installer", platform, len(got))
		}
		if platform == 0 && strings.Contains(got, "$") {
			t.Fatal("parent PowerShell expansion")
		}
		if platform == 1 && (!strings.Contains(got, "curl -qfsS https://") || strings.Contains(got, "| sh")) {
			t.Fatal("unsafe or noninteractive curl")
		}
		raw, err := os.ReadFile("../bootstrap/" + file)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != []string{psHash, shHash}[platform] {
			t.Fatal("bootstrap differs from release installer")
		}
		for _, bad := range []string{cmd + ";echo", cmd + "&", cmd + " $(id)", cmd + "\n", "one2all link o2a2:x|sh", "one2all pair foo", ""} {
			if quickInstall(bad, platform) != "" {
				t.Fatal("invalid invite accepted")
			}
		}
	}
	if quickInstall(cmd, 2) != "" {
		t.Fatal("unknown platform")
	}
}
