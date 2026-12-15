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
	if !tt.HasText("当前版本 "+releaseTag) || tt.HasText("本次更新") || tt.HasText("GitHub 发布记录") || a.router.Path() != "/updates" {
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
	if len(tt.OpenedURLs()) != 0 || tt.HasText("安装更新") || !tt.HasText("下载更新") {
		t.Fatal(tt.Texts())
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

func TestUpToDateHasNoNotesOrLinks(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	u := a.updates
	u.check = func(context.Context, string, bool) (update.Release, error) { return update.Release{}, nil }
	press(t, tt, "设置")
	press(t, tt, "版本更新")
	press(t, tt, "检查更新")
	waitUpdate(t, tt, u)
	if !tt.HasText("已是最新版本") || tt.HasText("本次更新") || tt.HasText("下载更新") || tt.HasText("GitHub") || len(tt.OpenedURLs()) != 0 {
		t.Fatal(tt.Texts())
	}
	if got := releaseSummary("**[下载 Android](https://example)**\r\n\r\n- 新版 `one2all`\r\n- 修复更新\r\n\r\n[协议](...) · 其他"); !strings.Contains(got, "修复更新") || strings.Contains(got, "协议") || strings.Contains(got, "下载 Android") {
		t.Fatal(got)
	}
}

func TestInvalidDownloadDoesNotStartInstaller(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	ins := &fakeInstaller{}
	u := a.updates
	u.installer = ins
	a.router.Push("/updates")
	u.latest.Set(update.Release{Tag: "v9.0.0"})
	tt.Advance(time.Second)
	press(t, tt, "下载更新")
	waitUpdate(t, tt, u)
	if ins.calls != 0 || u.path.Peek() != "" || !tt.HasText("下载更新") || len(tt.OpenedURLs()) != 0 {
		t.Fatal(tt.Texts())
	}
}

func TestAccelerationIsOptIn(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	press(t, tt, "设置")
	press(t, tt, "版本更新")
	u := a.updates
	if u.accelerate.Peek() || u.prefs.Accelerate || !tt.HasText("gh-proxy.com") {
		t.Fatal("missing mirror disclosure", tt.Texts())
	}
	press(t, tt, "下载加速")
	if !u.accelerate.Peek() || !u.prefs.Accelerate || len(tt.OpenedURLs()) != 0 || u.busy.Peek() {
		t.Fatal("preference not saved or unrequested download")
	}
}
