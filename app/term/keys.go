package term

// 手机上没有实体键盘：键盘上方只放一排最常用的键（Esc、Tab、Ctrl、Ctrl+C、上下键），
// 其余组合键、导航键、符号和粘贴放进「更多」面板，不占终端的地方。

import (
	"fmt"
	"strings"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	barBg     = s.Hex("#151e30")
	keyBg     = s.Hex("#24314b")
	keyText   = s.Hex("#edf3fa")
	keySub    = s.Hex("#b5c3d4")
	keyAccent = s.Hex("#abcaff")
	keyStyle  = s.Of(s.Width(0), s.Grow(1), s.Height(48), s.Radius(8), s.FontSize(14), s.FontWeight(s.Semibold),
		s.Background(keyBg), s.TextColor(keyText), s.Pressed(s.Background(s.Hex("#415269")), s.TextColor(s.Hex("#ffffff"))))
)

// combo 是一个 Ctrl+字母。
type combo struct {
	label, desc string
	r           rune
}

var combos = []combo{
	{"Ctrl+C", "中断", 'c'}, {"Ctrl+Z", "挂起", 'z'}, {"Ctrl+L", "清屏", 'l'},
	{"Ctrl+R", "搜索历史", 'r'}, {"Ctrl+W", "删除前词", 'w'}, {"Ctrl+K", "删到行尾", 'k'},
	{"Ctrl+A", "行首", 'a'}, {"Ctrl+E", "行尾", 'e'}, {"Ctrl+U", "删到行首", 'u'},
}

type navKey struct {
	label string
	code  rune
}

var navKeys = []navKey{
	{"←", uv.KeyLeft}, {"↑", uv.KeyUp}, {"↓", uv.KeyDown}, {"→", uv.KeyRight},
	{"Home", uv.KeyHome}, {"End", uv.KeyEnd}, {"PgUp", uv.KeyPgUp},
	{"PgDn", uv.KeyPgDown}, {"Del", uv.KeyDelete}, {"退格", uv.KeyBackspace}, {"Tab", uv.KeyTab}, {"回车", uv.KeyEnter},
}

var symbols = []string{"|", "~", "/", "\\", "-", "_", "$", "&", "*", "`", "<", ">"}

// key 发一个特殊键；软键盘上按着 Ctrl 时带上它（Ctrl+← 跳词）。
func (t *Terminal) key(code rune) {
	var mod uv.KeyMod
	if t.ctrl.Peek() {
		t.ctrl.Set(false)
		mod = uv.ModCtrl
	}
	t.sendKey(cvt.KeyPressEvent{Code: code, Mod: mod})
}

// quit 连发两次 Ctrl+C，间隔 150ms：pi、Claude Code 这类 agent 要
// 「短时间内按两次 Ctrl+C」才退出，手指连点很难点得这么快。
func (t *Terminal) quit() {
	t.ctrlKey('c')
	if c := t.ctx.Load(); c != nil {
		c.After(150*time.Millisecond, func() { t.ctrlKey('c') })
	}
}

// ctrlKey 发 Ctrl+字母。
func (t *Terminal) ctrlKey(r rune) {
	t.ctrl.Set(false)
	t.sendKey(cvt.KeyPressEvent{Code: r, Mod: uv.ModCtrl})
}

// 直接输入和整句编辑共用一行，不挤占终端。KeepFocus 让按键不抢输入法焦点。
func (t *Terminal) Keys() ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(4), s.Padding(5, 6), s.Background(barBg)).Children(func() {
		ui.Show(t.editing, t.composer, func() {
			ui.Row().KeepFocus().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				key := func(label string, action func()) ui.Element {
					return ui.ButtonBase().Style(keyStyle).OnClick(action).Children(func() { ui.Text(label).Style(s.NoWrap(true)) })
				}
				key("Esc", func() { t.key(uv.KeyEscape) })
				key("Tab", func() { t.key(uv.KeyTab) })
				ui.ToggleBase(t.ctrl).Style(keyStyle, s.Checked(s.Background(keyAccent), s.TextColor(Background))).Children(func() { ui.Text("Ctrl") })
				key("Ctrl+C", func() { t.ctrlKey('c') }).Label("中断 Ctrl+C").Style(s.Grow(1.4), s.TextColor(keyAccent), s.Background(s.Hex("#203f79")))
				key("↑", func() { t.key(uv.KeyUp) }).Label("向上").Style(s.FontSize(20))
				key("↓", func() { t.key(uv.KeyDown) }).Label("向下").Style(s.FontSize(20))
				key("更多", func() { t.more.Set(true) }).Style(s.Grow(1.1))
			})
		})
	})
}

// 只写入草稿，显式发送才提交；关闭输入框保留尚未发送的内容。
func (t *Terminal) composer() {
	send := func() {
		if !t.ready() {
			ui.Current().Toast("尚未连接，已保留草稿")
			return
		}
		draft := t.draft.Peek()
		if draft == "" {
			return
		}
		// 粘贴多行时不要把换行变成几次回车。
		draft = strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == '\t' {
				return ' '
			}
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, draft)
		if draft == "" {
			return
		}
		t.InsertText(draft+"\r", false, 0, 0)
		t.draft.Set("")
	}
	ui.ButtonBase().Style(keyStyle, s.Width(48), s.Grow(0)).OnClick(func() { t.editing.Set(false); t.el.Focus() }).Children(func() { ui.Text("返回") })
	ui.TextInput(t.draft).Capitalize(ui.CapitalizeNone).Autocorrect(false).ReturnKey(ui.ReturnSend).Placeholder("输入指令或提问").OnSubmit(send).Label("整句输入").Style(s.Grow(1), s.MinWidth(0), s.Height(48), s.FontSize(16), s.Background(keyBg), s.TextColor(keyText), s.BorderColor(s.Hex("#52647a")), s.Focused(s.BorderColor(keyAccent))).AutoFocus()
	ui.ButtonBase().KeepFocus().Style(keyStyle, s.Width(52), s.Grow(0), s.Background(keyAccent), s.TextColor(Background), s.Disabled(s.Background(keyBg), s.TextColor(keySub))).Disabled(func() bool { return t.draft.Get() == "" }).OnClick(send).Children(func() { ui.Text("发送") })
}

func (t *Terminal) pick(fn func()) {
	t.more.Set(false)
	fn()
	t.el.Focus()
}

func (t *Terminal) cell(label, sub string, fn func()) {
	ui.ButtonBase().Style(keyStyle, s.Height(52), s.Direction(s.Vertical), s.Gap(2)).OnClick(func() { t.pick(fn) }).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
		if sub != "" {
			ui.Text(sub).Style(s.TextColor(keySub), s.FontWeight(400), s.FontSize(12), s.NoWrap(true))
		}
	})
}

func rowsOf[T any](items []T, n int, cell func(T)) {
	for i := 0; i < len(items); i += n {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, it := range items[i:min(i+n, len(items))] {
				cell(it)
			}
		})
	}
}

func (t *Terminal) Shortcuts() {
	mobile.Sheet(t.more, mobile.SheetOptions{Detents: []float32{0.68, 0.95}, Label: "快捷键", Background: barBg}, func() {
		page := ui.NewSignal(0)
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 14, 16, 14), s.Gap(10), s.TextColor(keyText)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.ButtonBase().Style(keyStyle, s.Height(52), s.Grow(1.4), s.TextColor(keyAccent)).OnClick(t.ComposeLine).Children(func() { ui.Text("整句输入") })
					t.cell("粘贴", "", func() { t.ctrl.Set(false); t.Paste(ui.Current().Clipboard().Text()) })
					ui.ButtonBase().Style(keyStyle, s.Width(48), s.Grow(0), s.Height(52)).Label("缩小字号").Disabled(func() bool { return t.fontSize.Get() <= 10 }).OnClick(func() { t.zoom(-1) }).Children(func() { ui.Text("A−") })
					ui.Text(func() string { return fmt.Sprintf("%.0f", t.fontSize.Get()) }).Style(s.Width(24), s.TextAlign(s.Center), s.FontSize(14), s.TextColor(keySub))
					ui.ButtonBase().Style(keyStyle, s.Width(48), s.Grow(0), s.Height(52)).Label("放大字号").Disabled(func() bool { return t.fontSize.Get() >= 22 }).OnClick(func() { t.zoom(1) }).Children(func() { ui.Text("A+") })
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					t.cell("退出 pi", "Ctrl+C 两次", t.quit)
					t.cell("Ctrl+D", "结束输入", func() { t.ctrlKey('d') })
					t.cell("Esc", "取消", func() { t.key(uv.KeyEscape) })
				})
				tabs := ui.SegmentedBase(page)
				tabs.Group.Label("按键分类").Style(s.Width(s.Fill), s.Background(Background), s.Padding(3), s.Radius(10)).Children(func() {
					for _, label := range []string{"组合键", "导航键", "符号"} {
						tabs.Segment().Label(label).Style(s.Width(0), s.Grow(1), s.Height(48), s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.FontSize(14), s.TextColor(keySub), s.Checked(s.Background(keyBg), s.TextColor(keyAccent))).Children(func() { ui.Text(label) })
					}
				})
				ui.Dynamic(func() {
					switch page.Get() {
					case 0:
						rowsOf(combos, 3, func(k combo) { t.cell(k.label, k.desc, func() { t.ctrlKey(k.r) }) })
					case 1:
						rowsOf(navKeys, 4, func(k navKey) { t.cell(k.label, "", func() { t.key(k.code) }) })
					case 2:
						rowsOf(symbols, 4, func(sym string) { t.cell(sym, "", func() { t.InsertText(sym, false, 0, 0) }) })
					}
				})
			})
		})
	})
}
