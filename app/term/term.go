// Package term 是手机端的终端视图：charm.land/cvt 解析远端输出，
// 用 MyGo 原生 UI 按字符网格画出来。terminal 插件（libghostty-vt）
// 没有 Android/iOS 的库，手机端不能用它。
package term

import (
	"image/color"
	"io"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pad 是网格四周留的空白，DIP。
const pad = 6

// Options 是终端的外观。
type Options struct {
	// FontSize 是字号，DIP；0 时 14。
	FontSize float32
	// Scrollback 是保留的历史行数；0 时用 cvt 的默认值。
	Scrollback int
	OnFontSize func(float32)
	CanSend    func() bool
}

type rgba struct{ r, g, b, a uint8 }

func (c rgba) color() s.Color { return s.RGBA(c.r, c.g, c.b, float32(c.a)/255) }

var (
	defaultFg = rgba{0xe2, 0xe8, 0xef, 0xff}
	defaultBg = rgba{0x0c, 0x11, 0x1d, 0xff}
)

// Background 是终端的底色，给外面的布局用。
var Background = defaultBg.color()

// Terminal 是一个终端：Feed 远端的输出，Attach 远端的输入。
//
// 线程：Feed/Write 可以在任何 goroutine 调；其余方法在主线程调。
// cvt 的输入是一条 io.Pipe，写进去会阻塞到有人读，所以 New 起了
// 一个 goroutine 一直读它、放进队列，再由另一个 goroutine 写给远端：
// 持锁的地方（按键、程序查询的回复）就不会被网络卡住。
type Terminal struct {
	mu         sync.Mutex // 保护 emu、cols、rows
	emu        *cvt.Emulator
	canSend    func() bool
	cols, rows int

	font, bold, italic, boldItalic ui.Font
	cellW, cellH, ascent           float32

	ctx     atomic.Pointer[ui.Context]
	pending atomic.Bool
	out     atomic.Pointer[io.Writer]
	resize  atomic.Pointer[func(cols, rows int)]
	outq    chan []byte
	done    chan struct{}
	closing sync.Once

	// 以下只在主线程用。
	el             ui.Element
	scroll         int // 往回翻了多少行，0 是最底下
	pressing       bool
	dragY          float32
	pressedY       float32
	pinchRemainder float32
	scrollAcc      float32
	cache          []rowCache
	preedit        string
	fontSize       *ui.Signal[float32]
	onFontSize     func(float32)
	draft          *ui.Signal[string]
	editing        *ui.Signal[bool]

	// Title 是程序设的标题（OSC 0/2）。
	Title *ui.Signal[string]
	ctrl  *ui.Signal[bool] // 软键盘上按了 Ctrl，下一个键带上它
	more  *ui.Signal[bool] // 「更多」快捷键面板开着
}

// New 做一个终端。在 view 里调。
func New(o Options) *Terminal {
	if !(o.FontSize >= 10 && o.FontSize <= 22) {
		o.FontSize = 14
	}
	t := &Terminal{
		canSend: o.CanSend, emu: cvt.NewEmulator(80, 24), cols: 80, rows: 24,
		outq: make(chan []byte, 256), done: make(chan struct{}),
		fontSize: ui.NewSignal(o.FontSize), onFontSize: o.OnFontSize,
		draft: ui.NewSignal(""), editing: ui.NewSignal(false),
		Title: ui.NewSignal(""), ctrl: ui.NewSignal(false), more: ui.NewSignal(false),
	}
	if o.Scrollback > 0 {
		t.emu.SetScrollbackSize(o.Scrollback)
	}
	t.emu.SetDefaultForegroundColor(color.RGBA{defaultFg.r, defaultFg.g, defaultFg.b, 0xff})
	t.emu.SetDefaultBackgroundColor(color.RGBA{defaultBg.r, defaultBg.g, defaultBg.b, 0xff})

	t.setFont(o.FontSize)
	t.emu.SetCallbacks(cvt.Callbacks{
		Title: func(title string) { t.post(func() { t.Title.Set(title) }) },
	})
	go t.pump()
	go t.drain()
	return t
}

func (t *Terminal) setFont(size float32) {
	t.font = ui.Font{Family: "monospace", Size: size, Features: "liga=0, calt=0"}
	t.bold, t.italic, t.boldItalic = t.font, t.font, t.font
	t.bold.Weight, t.boldItalic.Weight = 700, 700
	t.italic.Italic, t.boldItalic.Italic = true, true
	m := t.font.Metrics()
	t.ascent = m.Ascent + 1
	t.cellH = float32(math.Ceil(float64(m.Ascent+m.Descent+m.LineGap))) + 2
	t.cellW = 0
	if g := ui.Shape("M", t.font); len(g) > 0 {
		t.cellW = g[0].Advance
	}
	if t.cellW <= 0 {
		t.cellW = size * 0.6
	}
	if t.cellH <= 2 {
		t.cellH, t.ascent = size*1.3, size
	}
}

func (t *Terminal) zoom(delta float32) {
	t.SetFontSize(t.fontSize.Peek() + delta)
	if t.onFontSize != nil {
		t.onFontSize(t.fontSize.Peek())
	}
}

// SetFontSize 调整当前及未显示的会话；重新挂载时根据实际视口重算尺寸。
func (t *Terminal) SetFontSize(size float32) {
	size = min(max(size, 10), 22)
	if size == t.fontSize.Peek() {
		return
	}
	t.setFont(size)
	t.cache = nil
	t.fontSize.Set(size)
	if t.el.Valid() {
		t.fit(t.el.Size().Peek())
		t.el.Repaint()
	}
}

// pump 一直读 cvt 要发给程序的字节（按键、查询的回复），放进队列。
func (t *Terminal) pump() {
	buf := make([]byte, 4096)
	for {
		n, err := t.emu.Read(buf)
		if n > 0 {
			select {
			case t.outq <- append([]byte(nil), buf[:n]...):
			case <-t.done:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// drain 把队列写给远端；还没 Attach 时丢掉。
func (t *Terminal) drain() {
	for {
		select {
		case b := <-t.outq:
			if w := t.out.Load(); w != nil {
				(*w).Write(b)
			}
		case <-t.done:
			return
		}
	}
}

// Close 停掉终端的 goroutine。
func (t *Terminal) Close() {
	t.closing.Do(func() {
		close(t.done)
		t.emu.Close() // 不拿锁：关管道会放开卡在写上的人
	})
}

// Attach 接上远端：w 收输入，resize 收尺寸（在 goroutine 里调）。
// 接上时先把当前尺寸告诉它一次。
func (t *Terminal) Attach(w io.Writer, resize func(cols, rows int)) {
	t.out.Store(&w)
	if resize != nil {
		t.resize.Store(&resize)
		cols, rows := t.Size()
		go resize(cols, rows)
	}
}

// Size 是网格的列数和行数。
func (t *Terminal) Size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cols, t.rows
}

// Feed 把远端的输出喂给终端。任何 goroutine 都可以调。
func (t *Terminal) Feed(p []byte) {
	t.mu.Lock()
	t.emu.Write(p)
	t.mu.Unlock()
	t.wake()
}

// Write 同 Feed，方便 io.Copy(t, stdout)。
func (t *Terminal) Write(p []byte) (int, error) {
	t.Feed(p)
	return len(p), nil
}

// Line 返回一行可见文字，负数从历史末尾回数。
func (t *Terminal) Line(y int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	skip := 0
	for x := 0; x < t.cols; x++ {
		if skip > 0 {
			skip--
			continue
		}
		var c *uv.Cell
		if y < 0 {
			c = t.emu.ScrollbackCellAt(x, t.emu.ScrollbackLen()+y)
		} else {
			c = t.emu.CellAt(x, y)
		}
		if c == nil || c.Content == "" {
			b.WriteByte(' ')
			continue
		}
		b.WriteString(c.Content)
		if c.Width > 1 {
			skip = c.Width - 1
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func (t *Terminal) post(fn func()) {
	if c := t.ctx.Load(); c != nil {
		c.Post(fn)
	}
}

// wake 在下一帧重画；一阵输出只排一次。
func (t *Terminal) wake() {
	c := t.ctx.Load()
	if c == nil {
		return
	}
	if t.pending.CompareAndSwap(false, true) {
		c.Post(func() {
			t.pending.Store(false)
			t.el.Repaint()
		})
	}
}

// Leave 只清除瞬时按键，不清除会话草稿和滚动位置。
func (t *Terminal) Leave() {
	t.ctrl.Set(false)
	t.more.Set(false)
	t.pressing = false
	t.preedit = ""
	t.pinchRemainder = 0
}

func (t *Terminal) ComposeLine() { t.ctrl.Set(false); t.more.Set(false); t.editing.Set(true) }

func (t *Terminal) pinch(ev ui.Pinch) {
	if ev.Scale <= 0 {
		return
	}
	t.pinchRemainder += float32(math.Log(float64(ev.Scale))) * t.fontSize.Peek()
	if delta := float32(int(t.pinchRemainder)); delta != 0 {
		t.pinchRemainder -= delta
		t.zoom(delta)
	}
}

func (t *Terminal) copyRow() {
	if t.pressedY < pad {
		return
	}
	row := int((t.pressedY - pad) / t.cellH)
	t.mu.Lock()
	back := min(t.scroll, t.emu.ScrollbackLen())
	if t.emu.IsAltScreen() {
		back = 0
	}
	rows := t.rows
	t.mu.Unlock()
	if row >= rows {
		return
	}
	line := t.Line(row - back)
	c := ui.Current()
	if line == "" {
		c.Toast("这一行没有文字")
		return
	}
	c.WriteClipboardThen(line, func(err error) {
		if err != nil {
			c.Toast("复制失败")
		} else {
			c.Toast("已复制这一行")
		}
	})
}

// View 做出终端的元素：点它拿到焦点、弹出键盘，手指上下拖翻历史。
func (t *Terminal) View() ui.Element {
	t.ctx.Store(ui.Current())
	el := ui.Box().Ref(&t.el).Label("终端").Role(ui.RoleTextField).FocusRing(false).Style(s.MinHeight(0), s.Overflow(s.Clip)).
		TextClient(t).OnKey(t.onKey).OnPointer(t.onPointer).OnScroll(t.onScroll).OnPinch(t.pinch).OnLongPress(t.copyRow).
		Draw(t.draw)
	ui.Watch(func() ui.Size { return el.Size().Get() }, func(sz, _ ui.Size) { t.fit(sz) })
	return el
}

// fit 按元素大小算出行列，告诉 cvt 和远端。
func (t *Terminal) fit(sz ui.Size) {
	cols := int((sz.Width - 2*pad) / t.cellW)
	rows := int((sz.Height - 2*pad) / t.cellH)
	if cols < 10 || rows < 2 {
		return
	}
	t.mu.Lock()
	same := cols == t.cols && rows == t.rows
	if !same {
		t.emu.Resize(cols, rows)
		t.cols, t.rows = cols, rows
	}
	t.mu.Unlock()
	if same {
		return
	}
	t.cache = nil
	t.el.Repaint()
	if r := t.resize.Load(); r != nil {
		go (*r)(cols, rows)
	}
}

// 输入

func (t *Terminal) ready() bool { return t.canSend == nil || t.canSend() }

func (t *Terminal) sendKey(k cvt.KeyPressEvent) {
	if !t.ready() {
		return
	}
	t.mu.Lock()
	t.emu.SendKey(k)
	t.mu.Unlock()
	t.toBottom()
}

func (t *Terminal) sendText(text string) {
	if text == "" || !t.ready() {
		return
	}
	t.mu.Lock()
	t.emu.SendText(text)
	t.mu.Unlock()
	t.toBottom()
}

// Paste 粘贴文字；程序开了 bracketed paste 时带上括号。
func (t *Terminal) Paste(text string) {
	if text == "" || !t.ready() {
		return
	}
	t.mu.Lock()
	t.emu.Paste(text)
	t.mu.Unlock()
	t.toBottom()
}

func (t *Terminal) toBottom() {
	if t.scroll != 0 {
		t.scroll = 0
		t.el.Repaint()
	}
}

// InsertText 收键盘和输入法打出的字（ui.TextClient）。
func (t *Terminal) InsertText(text string, replace bool, from, to int) {
	if t.preedit != "" {
		t.preedit = ""
		t.el.Repaint()
	}
	if t.ctrl.Peek() {
		t.ctrl.Set(false)
		if r, n := utf8.DecodeRuneInString(text); n == len(text) && r < utf8.RuneSelf {
			t.sendKey(cvt.KeyPressEvent{Code: unicode.ToLower(r), Mod: uv.ModCtrl})
			return
		}
	}
	t.sendText(strings.ReplaceAll(text, "\n", "\r"))
}

// Compose 显示输入法正在拼的字。
func (t *Terminal) Compose(text string, caret int, replace bool, from, to int) {
	t.preedit = text
	t.el.Repaint()
}

// EndComposition 丢掉正在拼的字。
func (t *Terminal) EndComposition() {
	t.preedit = ""
	t.el.Repaint()
}

// TextInputState 告诉输入法光标在哪，候选框跟着它。
func (t *Terminal) TextInputState() ui.TextInputState {
	t.mu.Lock()
	cur := t.emu.CursorPosition()
	t.mu.Unlock()
	b := t.el.Bounds()
	return ui.TextInputState{Caret: ui.Rect{
		X: b.X + pad + float32(cur.X)*t.cellW, Y: b.Y + pad + float32(cur.Y)*t.cellH,
		W: 1, H: t.cellH,
	}}
}

var special = map[ui.Key]rune{
	ui.KeyEnter: uv.KeyEnter, ui.KeyTab: uv.KeyTab, ui.KeyBackspace: uv.KeyBackspace,
	ui.KeyEscape: uv.KeyEscape, ui.KeyUp: uv.KeyUp, ui.KeyDown: uv.KeyDown,
	ui.KeyLeft: uv.KeyLeft, ui.KeyRight: uv.KeyRight, ui.KeyHome: uv.KeyHome,
	ui.KeyEnd: uv.KeyEnd, ui.KeyPageUp: uv.KeyPgUp, ui.KeyPageDown: uv.KeyPgDown,
	ui.KeyDelete: uv.KeyDelete, ui.KeyInsert: uv.KeyInsert,
	ui.KeyF1: uv.KeyF1, ui.KeyF2: uv.KeyF1 + 1, ui.KeyF3: uv.KeyF1 + 2, ui.KeyF4: uv.KeyF1 + 3,
	ui.KeyF5: uv.KeyF1 + 4, ui.KeyF6: uv.KeyF1 + 5, ui.KeyF7: uv.KeyF1 + 6, ui.KeyF8: uv.KeyF1 + 7,
	ui.KeyF9: uv.KeyF1 + 8, ui.KeyF10: uv.KeyF1 + 9, ui.KeyF11: uv.KeyF1 + 10, ui.KeyF12: uv.KeyF1 + 11,
}

var letters = func() map[ui.Key]rune {
	ks := []ui.Key{ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI,
		ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM, ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS,
		ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ}
	m := make(map[ui.Key]rune, len(ks))
	for i, k := range ks {
		m[k] = rune('a' + i)
	}
	return m
}()

// onKey 收特殊键和带 Ctrl/Alt 的字母；普通字符不拿，让它走 InsertText。
func (t *Terminal) onKey(ev ui.KeyEvent) bool {
	// Android 的系统返回先分发一个没有物理键码的 Esc；留给界面处理。
	if runtime.GOOS == "android" && ev.Key == ui.KeyEscape && ev.Code == 0 {
		return false
	}
	if ev.Mods&ui.Super != 0 {
		return false // 留给系统菜单（Cmd+C/V）
	}
	ctrl := ev.Mods&ui.Ctrl != 0 || t.ctrl.Peek()
	var mod uv.KeyMod
	if ev.Mods&ui.Shift != 0 {
		mod |= uv.ModShift
	}
	if ev.Mods&ui.Alt != 0 {
		mod |= uv.ModAlt
	}
	if ctrl {
		mod |= uv.ModCtrl
	}
	if code, ok := special[ev.Key]; ok {
		t.ctrl.Set(false)
		t.sendKey(cvt.KeyPressEvent{Code: code, Mod: mod})
		return true
	}
	if r, ok := letters[ev.Key]; ok && (ctrl || ev.Mods&ui.Alt != 0) {
		t.ctrl.Set(false)
		t.sendKey(cvt.KeyPressEvent{Code: r, Mod: mod &^ uv.ModShift})
		return true
	}
	return false
}

func (t *Terminal) onPointer(ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		t.pressing, t.dragY, t.pressedY = true, ev.Y, ev.Y
		t.el.Focus()
	case ui.PointerMove:
		if !t.pressing {
			return
		}
		if n := int((ev.Y - t.dragY) / t.cellH); n != 0 {
			t.scrollBy(n) // 手指往下拖，看更早的输出
			t.dragY += float32(n) * t.cellH
		}
	case ui.PointerRelease, ui.PointerCancel:
		t.pressing = false
	}
}

func (t *Terminal) onScroll(ev ui.ScrollEvent) bool {
	t.scrollAcc -= ev.DY
	n := int(t.scrollAcc / t.cellH)
	t.scrollAcc -= float32(n) * t.cellH
	return t.scrollBy(n)
}

// scrollBy 往回翻 n 行（负数往下）。全屏程序（备用屏）不翻。
func (t *Terminal) scrollBy(n int) bool {
	t.mu.Lock()
	maxBack, alt := t.emu.ScrollbackLen(), t.emu.IsAltScreen()
	t.mu.Unlock()
	if alt {
		return false
	}
	ns := min(max(t.scroll+n, 0), maxBack)
	if ns != t.scroll {
		t.scroll = ns
		t.el.Repaint()
	}
	return true
}

// 绘制

type look struct {
	fg, bg                                    rgba
	hasBg, bold, italic, faint, under, strike bool
}

// run 是一行里样式相同的一段格子。
type run struct {
	look
	col, width int
	text       string
	cols       []int // text 里每个字符所在的列
}

type rowCache struct {
	key    string
	glyphs [][]ui.Glyph
}

// 提亮终端的基础前景色，保留应用指定的真彩色、背景和反色选区。
var baseInk = [...]rgba{
	{0x9c, 0xab, 0xbb, 255}, {0xff, 0x87, 0x89, 255}, {0x83, 0xd9, 0x99, 255}, {0xef, 0xcd, 0x78, 255},
	{0x85, 0xb6, 0xff, 255}, {0xcd, 0xa3, 0xff, 255}, {0x70, 0xdc, 0xd5, 255}, defaultFg,
	{0x9c, 0xab, 0xbb, 255}, {0xff, 0xa4, 0xa4, 255}, {0xa6, 0xec, 0xb8, 255}, {0xff, 0xe4, 0x99, 255},
	{0xa4, 0xc9, 0xff, 255}, {0xe0, 0xc3, 0xff, 255}, {0x93, 0xf2, 0xe8, 255}, {255, 255, 255, 255},
}

func rgbaOf(c color.Color, def rgba) rgba {
	if c == nil {
		return def
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return def
	}
	return rgba{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
}

func lookOf(st uv.Style) look {
	l := look{fg: rgbaOf(st.Fg, defaultFg), bg: rgbaOf(st.Bg, defaultBg), hasBg: st.Bg != nil}
	at := st.Attrs
	if !l.hasBg && at&uv.AttrReverse == 0 {
		switch fg := st.Fg.(type) {
		case ansi.BasicColor:
			if int(fg) < len(baseInk) {
				l.fg = baseInk[fg]
			}
		case ansi.IndexedColor:
			if int(fg) < len(baseInk) {
				l.fg = baseInk[fg]
			}
		}
	}
	if at&uv.AttrReverse != 0 {
		l.fg, l.bg, l.hasBg = l.bg, l.fg, true
	}
	if at&uv.AttrConceal != 0 {
		l.fg = l.bg
	}
	l.bold = at&uv.AttrBold != 0
	l.italic = at&uv.AttrItalic != 0
	l.faint = at&uv.AttrFaint != 0
	l.strike = at&uv.AttrStrikethrough != 0
	l.under = st.Underline != 0
	return l
}

// rowRuns 把一行格子按样式分段。宽字符占的第二格跳过。
func rowRuns(cols int, at func(x int) *uv.Cell) []run {
	var runs []run
	var cur *run
	var tb strings.Builder
	flush := func() {
		if cur != nil {
			cur.text = tb.String()
			runs = append(runs, *cur)
			cur = nil
			tb.Reset()
		}
	}
	skip := 0
	for x := 0; x < cols; x++ {
		if skip > 0 {
			skip--
			continue
		}
		content, w := " ", 1
		var st uv.Style
		if c := at(x); c != nil {
			if c.Content != "" {
				content = c.Content
			}
			if c.Width > 1 {
				w, skip = c.Width, c.Width-1
			}
			st = c.Style
		}
		l := lookOf(st)
		if cur == nil || cur.look != l {
			flush()
			cur = &run{look: l, col: x}
		}
		for range content {
			cur.cols = append(cur.cols, x)
		}
		tb.WriteString(content)
		cur.width = x + w - cur.col
	}
	flush()
	return runs
}

func (t *Terminal) fontOf(l look) ui.Font {
	switch {
	case l.bold && l.italic:
		return t.boldItalic
	case l.bold:
		return t.bold
	case l.italic:
		return t.italic
	}
	return t.font
}

// shape 排一段字，把每个字形放进它的格子。
func (t *Terminal) shape(rn run) []ui.Glyph {
	if strings.TrimSpace(rn.text) == "" {
		return nil
	}
	gs := ui.Shape(rn.text, t.fontOf(rn.look))
	for i := range gs {
		if c := gs[i].Cluster; c >= 0 && c < len(rn.cols) {
			gs[i].X = float32(rn.cols[c]) * t.cellW
		}
	}
	return gs
}

func rowKey(runs []run) string {
	var b strings.Builder
	for _, rn := range runs {
		b.WriteString(strconv.Itoa(rn.col))
		if rn.bold {
			b.WriteByte('b')
		}
		if rn.italic {
			b.WriteByte('i')
		}
		b.WriteByte(0)
		b.WriteString(rn.text)
		b.WriteByte(0)
	}
	return b.String()
}

func (t *Terminal) draw(p *ui.Painter, r ui.Rect) {
	p.Fill(r, defaultBg.color(), 0)

	// 在锁里只把要画的格子抄出来，排字和绘制放在锁外。
	t.mu.Lock()
	cols, rows := t.cols, t.rows
	sb := t.emu.ScrollbackLen()
	scroll := min(t.scroll, sb)
	if t.emu.IsAltScreen() {
		scroll = 0
	}
	lines := make([][]run, rows)
	for y := range rows {
		if ly := sb - scroll + y; ly < sb {
			lines[y] = rowRuns(cols, func(x int) *uv.Cell { return t.emu.ScrollbackCellAt(x, ly) })
		} else {
			sy := ly - sb
			lines[y] = rowRuns(cols, func(x int) *uv.Cell { return t.emu.CellAt(x, sy) })
		}
	}
	cur, hidden := t.emu.CursorPosition(), t.emu.CursorHidden()
	t.mu.Unlock()

	if len(t.cache) != rows {
		t.cache = make([]rowCache, rows)
	}
	x0, y0, cw, ch := r.X+pad, r.Y+pad, t.cellW, t.cellH
	for y, runs := range lines {
		top := y0 + float32(y)*ch
		for _, rn := range runs {
			if rn.hasBg {
				p.Fill(ui.Rect{X: x0 + float32(rn.col)*cw, Y: top, W: float32(rn.width) * cw, H: ch}, rn.bg.color(), 0)
			}
		}
		rc := &t.cache[y]
		if key := rowKey(runs); key != rc.key || len(rc.glyphs) != len(runs) {
			rc.key, rc.glyphs = key, make([][]ui.Glyph, len(runs))
			for i, rn := range runs {
				rc.glyphs[i] = t.shape(rn)
			}
		}
		for i, rn := range runs {
			fg := rn.fg
			if rn.faint {
				fg.a = uint8(int(fg.a) * 3 / 5)
			}
			if gs := rc.glyphs[i]; len(gs) > 0 {
				p.Glyphs(gs, x0, top+t.ascent, fg.color())
			}
			left, right := x0+float32(rn.col)*cw, x0+float32(rn.col+rn.width)*cw
			if rn.under {
				p.Line(left, top+t.ascent+1.5, right, top+t.ascent+1.5, 1, fg.color())
			}
			if rn.strike {
				p.Line(left, top+ch/2, right, top+ch/2, 1, fg.color())
			}
		}
	}

	if scroll == 0 && cur.Y >= 0 && cur.Y < rows && cur.X >= 0 && cur.X < cols {
		cx, cy := x0+float32(cur.X)*cw, y0+float32(cur.Y)*ch
		if t.preedit != "" {
			gs := ui.Shape(t.preedit, t.font)
			var w float32
			for _, g := range gs {
				w = max(w, g.X+g.Advance)
			}
			p.Fill(ui.Rect{X: cx, Y: cy, W: w, H: ch}, defaultBg.color(), 0)
			p.Glyphs(gs, cx, cy+t.ascent, defaultFg.color())
			p.Line(cx, cy+ch-1, cx+w, cy+ch-1, 1, defaultFg.color())
		} else if !hidden {
			p.Fill(ui.Rect{X: cx, Y: cy, W: cw, H: ch}, s.RGBA(defaultFg.r, defaultFg.g, defaultFg.b, 0.55), 0)
		}
	}

	// 翻历史时右边画一条位置条。
	if scroll > 0 {
		total := float32(sb + rows)
		h := max(r.H*float32(rows)/total, 24)
		top := r.Y + (r.H-h)*float32(sb-scroll)/float32(sb)
		p.Fill(ui.Rect{X: r.X + r.W - 4, Y: top, W: 3, H: h}, s.RGBA(0xff, 0xff, 0xff, 0.35), 1.5)
	}
}
