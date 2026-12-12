package term

import (
	"io"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mount(t *testing.T) (*Terminal, *ui.Tester) {
	t.Helper()
	var tm *Terminal
	tt := ui.NewTester(func() {
		tm = New(Options{})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			tm.View().Style(s.Width(s.Fill), s.Grow(1))
			tm.Keys()
		})
		tm.Shortcuts()
	}, 360, 700)
	t.Cleanup(tm.Close)
	tt.Frame()
	return tm, tt
}

// remote 接上一个假的远端，返回它收到的字节。
func remote(t *testing.T, tm *Terminal) <-chan string {
	r, w := io.Pipe()
	t.Cleanup(func() { w.Close(); r.Close() })
	got := make(chan string, 16)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				got <- string(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	tm.Attach(w, nil)
	return got
}

func expect(t *testing.T, got <-chan string, want string) {
	t.Helper()
	select {
	case s := <-got:
		if s != want {
			t.Fatalf("远端收到 %q，应该是 %q", s, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("远端没收到 %q", want)
	}
}

func TestFeedShowsText(t *testing.T) {
	tm, tt := mount(t)
	tm.Feed([]byte("hello \x1b[31mred\x1b[0m\r\n中文 ok"))
	tt.Frame()
	if got := tm.Line(0); got != "hello red" {
		t.Errorf("第一行 %q", got)
	}
	if got := tm.Line(1); got != "中文 ok" {
		t.Errorf("第二行 %q", got)
	}
	if cols, rows := tm.Size(); cols == 80 && rows == 24 {
		t.Errorf("没按元素大小调整行列：%d×%d", cols, rows)
	}
	_ = tt.Image() // 画一遍，确认不 panic
}

func TestTypingReachesRemote(t *testing.T) {
	tm, tt := mount(t)
	got := remote(t, tm)
	tm.InsertText("ls\n", false, 0, 0)
	expect(t, got, "ls\r")

	// 软键盘上的 Ctrl 加下一个字母。
	tt.Click("Ctrl")
	tm.InsertText("c", false, 0, 0)
	expect(t, got, "\x03")

	tt.Click("Esc")
	expect(t, got, "\x1b")

	// 一键 ^C。
	tt.Click("中断 Ctrl+C")
	expect(t, got, "\x03")
}

func TestShortcutsSheet(t *testing.T) {
	tm, tt := mount(t)
	got := remote(t, tm)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("点 %q：%v（%v）", label, err, tt.Texts())
		}
		tt.Advance(time.Second) // 等面板的动画走完
		tt.Frame()
	}
	click("更多")
	if !tm.more.Peek() || !tt.HasText("Ctrl+D") {
		t.Fatalf("「更多」没打开面板：%v", tt.Texts())
	}
	click("Ctrl+D")
	expect(t, got, "\x04")
	if tm.more.Peek() {
		t.Fatal("选完快捷键面板应该关掉")
	}

	click("更多")
	click("符号")
	click("|")
	expect(t, got, "|")

	// 「^C ^C」连发两次 Ctrl+C。
	click("更多")
	click("退出 pi")
	tt.Advance(time.Second)
	var all string
	for deadline := time.After(2 * time.Second); all != "\x03\x03"; {
		select {
		case s := <-got:
			all += s
		case <-deadline:
			t.Fatalf("远端收到 %q，应该是两个 \\x03", all)
		}
	}
	_ = tt.Image()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("没跟踪的 signal 读取：%v", u)
	}
}

func TestCompactKeyboard(t *testing.T) {
	tm, tt := mount(t)
	got := remote(t, tm)
	for _, size := range [][2]float32{{320, 640}, {390, 844}, {780, 360}, {800, 1080}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
		for _, label := range []string{"Esc", "Tab", "Ctrl", "中断 Ctrl+C", "向上", "向下", "更多"} {
			b, ok := tt.Find(label)
			if !ok || b.X < 0 || b.X+b.W > size[0]+1 || b.Y+b.H > size[1]+1 {
				t.Fatalf("%v %s: %+v", size, label, b)
			}
		}
	}
	tt.Resize(360, 700)
	tt.Frame()
	_, full := tm.Size()
	tt.SetInsets(24, 0, 270, 0)
	tt.Frame()
	tt.Frame()
	_, short := tm.Size()
	if short >= full || short < 2 {
		t.Fatalf("键盘出现前后行数 %d/%d", full, short)
	}
	if b, ok := tt.Find("更多"); !ok || b.Y+b.H > 430 {
		t.Fatalf("被键盘覆盖：%+v", b)
	}
	tt.SetInsets(24, 0, 18, 0)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click("更多")
	before, _ := tm.Size()
	click("放大字号")
	after, _ := tm.Size()
	if before <= after {
		t.Fatalf("字号放大后列数 %d -> %d", before, after)
	}
	click("缩小字号")
	click("导航键")
	click("←")
	expect(t, got, "\x1b[D")
	click("更多")
	click("整句输入")
	tt.Type("检查项目")
	if tm.draft.Peek() != "检查项目" {
		t.Fatalf("草稿未获焦点：%q", tm.draft.Peek())
	}
	click("发送")
	expect(t, got, "检查项目\r")
	if tm.draft.Peek() != "" {
		t.Fatal("发送后草稿未清空")
	}
	click("返回")
	if !tt.HasText("更多") {
		t.Error("未回到快捷键栏")
	}
}

func TestPinchAndCopy(t *testing.T) {
	tm, tt := mount(t)
	tm.Feed([]byte("hello 世界\r\nnext"))
	tt.Frame()
	p := ui.Point{X: 35, Y: 12}
	before, _ := tm.Size()
	tt.Pinch(p, 1.35)
	tt.Advance(time.Second)
	after, _ := tm.Size()
	if after >= before {
		t.Fatal(before, after)
	}
	tt.FingerDown(p)
	tt.Advance(time.Second)
	tt.FingerUp(p)
	tt.Frame()
	if got := tt.Clipboard(); got != "hello 世界" {
		t.Fatalf("复制: %q", got)
	}
}
