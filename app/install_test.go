package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"one2all/core/online"
	"one2all/core/version"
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
	if len(meta.Android.Permissions) != 1 || meta.Android.Permissions[0] != "REQUEST_INSTALL_PACKAGES" {
		t.Fatal("unexpected permissions")
	}
	if version.Tag != releaseTag || installerTag != releaseTag {
		t.Fatal("mismatched release versions")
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
	const secret = "K7M4D9"
	cmd := "one2all pair " + secret
	if installCommand(cmd, 2) != "one2all "+secret {
		t.Fatal("short CLI alias")
	}
	for platform, file := range []string{"install.ps1", "install.sh"} {
		got := quickInstall(cmd, platform)
		endpoint := []string{"w.txt", "s.sh"}[platform]
		want := []string{`powershell -c "&(iex(irm ` + quickBase + `w.txt)) '` + secret + `'"`, "curl -qfsS " + quickBase + "s.sh|sh -s -- " + secret}[platform]
		if got != want || len(got) > []int{76, 65}[platform] {
			t.Fatal("expected compact installer", platform, len(got))
		}
		wrapper, err := os.ReadFile("../pages/" + quickRevision + "/" + endpoint)
		if err != nil {
			t.Fatal(err)
		}
		if platform == 1 && (!bytes.HasPrefix(wrapper, []byte("(\n")) || !bytes.HasSuffix(wrapper, []byte("\n)\n")) || !bytes.Contains(wrapper, []byte("exec </dev/tty"))) {
			t.Fatal("missing interactive shell guard")
		}
		raw, err := os.ReadFile("../bootstrap/" + file)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(raw)
		if !bytes.Contains(wrapper, raw) || hex.EncodeToString(h[:]) != []string{psHash, shHash}[platform] {
			t.Fatal("bootstrap differs from release installer")
		}
		for _, bad := range []string{cmd + ";echo", cmd + "&", cmd + " $(id)", cmd + "'", cmd + "|sh", cmd + "\n", "one2all link o2a2:x|sh", "one2all pair foo", ""} {
			if quickInstall(bad, platform) != "" {
				t.Fatal("invalid invite accepted")
			}
		}
	}
	if quickInstall(cmd, 2) != "" {
		t.Fatal("unknown platform")
	}
}

func TestQuickInstallerLocalArguments(t *testing.T) {
	const secret = "-BCDEFGHIJKLMNOPQRSTUA"
	for _, cmd := range []string{(online.Ticket{Address: "https://custom.example:8443", Secret: secret}).Command(), "one2all link o2a2:x_1-", "one2all join o2n2:abc"} {
		want := strings.TrimPrefix(strings.Fields(cmd)[2], "o2p3:")
		for i := range 2 {
			got := quickInstall(cmd, i)
			fetch, run, ok := strings.Cut(got, "|")
			if i == 0 {
				fetch, run, ok = strings.Cut(got, ")) ")
			}
			if !ok || strings.Contains(fetch, want) || strings.Count(run, want) != 1 || strings.ContainsAny(got, "\r\n") {
				t.Fatal("local argument mismatch", i)
			}
		}
	}
}
