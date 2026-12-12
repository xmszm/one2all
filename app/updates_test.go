package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"app/update"
	"github.com/egoist/mygo/ui"
)

func TestVersionPage(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	press(t, tt, "设置")
	press(t, tt, "版本更新")
	if !tt.HasText("当前版本 "+releaseTag) || !tt.HasText("本次更新") || !tt.HasText(strings.Split(releaseNotes, "\n")[0][2:]) || a.router.Path() != "/updates" {
		t.Fatal(tt.Texts())
	}
	u := a.updates
	if u.auto.Peek() {
		t.Fatal("automatic network check must be opt-in")
	}
	press(t, tt, "启动时检查更新")
	if !u.prefs.Auto {
		t.Fatal("auto not saved")
	}
	newer := update.Release{Tag: "v9.0.0", Notes: "新的变化", Size: 1234567}
	u.check = func(_ context.Context, current string, preview bool) (update.Release, error) {
		if current != releaseTag || !preview {
			return update.Release{}, context.Canceled
		}
		return newer, nil
	}
	press(t, tt, "检查更新")
	waitUpdate(t, tt, u)
	if !tt.HasText("新的变化") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "前往 GitHub 下载")
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != update.Releases+"/tag/v9.0.0" {
		t.Fatal(got)
	}
	press(t, tt, "忽略此版")
	a.checkUpdates(true)
	waitUpdate(t, tt, u)
	if u.latest.Peek().Tag != "" {
		t.Fatal("ignored release reappeared")
	}
	press(t, tt, "检查更新")
	waitUpdate(t, tt, u)
	if u.latest.Peek() != newer {
		t.Fatal("manual check should allow skipped release")
	}
	press(t, tt, "接收预览版")
	if u.prefs.Preview || u.latest.Peek().Tag != "" {
		t.Fatal("stale release")
	}
	press(t, tt, "返回设置")
	if a.router.Path() != "/" || len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func waitUpdate(t *testing.T, tt *ui.Tester, u *updateState) {
	t.Helper()
	for until := time.Now().Add(2 * time.Second); u.busy.Peek() && time.Now().Before(until); {
		tt.Frame()
	}
	tt.Advance(time.Second)
	if u.busy.Peek() {
		t.Fatal("timed out")
	}
}
func TestUpdateCancellation(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	a.router.Push("/updates")
	tt.Advance(time.Second)
	u := a.updates
	done := make(chan struct{})
	u.check = func(ctx context.Context, _ string, _ bool) (update.Release, error) {
		<-ctx.Done()
		close(done)
		return update.Release{Tag: "v99.0.0"}, nil
	}
	press(t, tt, "检查更新")
	press(t, tt, "取消")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("not cancelled")
	}
	tt.Advance(time.Second)
	if u.busy.Peek() || u.latest.Peek().Tag != "" {
		t.Fatal("stale callback")
	}
}

type fakeInstaller struct {
	allowed bool
	calls   int
}

func (*fakeInstaller) Cache() (string, error)         { return "", nil }
func (*fakeInstaller) Verify(string, string) error    { return nil }
func (f *fakeInstaller) Present(string) (bool, error) { f.calls++; return f.allowed, nil }
func TestInstallerNeedsExplicitClick(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	u := a.updates
	ins := &fakeInstaller{}
	u.installer = ins
	a.router.Push("/updates")
	tt.Advance(time.Second)
	u.latest.Set(update.Release{Tag: "v1.0.0", Size: 1024, Preview: true})
	tt.Advance(time.Second)
	if !tt.HasText("下载更新") || ins.calls != 0 {
		t.Fatal(tt.Texts())
	}
	u.path.Set("verified.apk")
	tt.Advance(time.Second)
	if ins.calls != 0 {
		t.Fatal("automatic install")
	}
	press(t, tt, "安装更新")
	if ins.calls != 1 || !tt.HasText("允许此应用") {
		t.Fatal(tt.Texts())
	}
	ins.allowed = true
	press(t, tt, "安装更新")
	if ins.calls != 2 || !tt.HasText("安装界面确认") {
		t.Fatal(tt.Texts())
	}
}
