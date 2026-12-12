package main

import (
	"fmt"
	"math"
	"time"

	"one2all/core/status"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

func adaptive(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

var (
	brand        = adaptive("#2657ce", "#a7c4ff")
	brandWash    = adaptive("#e5eeff", "#233760")
	brandInk     = adaptive("#ffffff", "#122448")
	ink2         = adaptive("#536277", "#adbdcb")
	cpuColor     = adaptive("#1364c2", "#80bbff")
	memColor     = adaptive("#7950b2", "#c89afa")
	txColor      = adaptive("#ac500d", "#ffb67c")
	panel        = adaptive("#e9eef8", "#283348")
	separator    = adaptive("#dde5ea", "#38434e")
	small        = s.FontSize(13)
	secondary    = s.Of(small, s.TextColor(ink2))
	sectionTitle = s.Of(s.FontWeight(s.Semibold), s.FontSize(16))
	section      = s.Of(s.Width(s.Fill), s.Gap(12), s.Padding(16), s.Background(paper), s.Radius(18))
	action       = s.Of(s.Height(52), s.Width(s.Fill), s.Radius(26), s.FontSize(16), s.FontWeight(s.Semibold), s.Background(brand), s.TextColor(brandInk), s.Pressed(s.Background(adaptive("#183eaa", "#7aaaff"))))
	computer     = icon(`M4 4h16a1 1 0 0 1 1 1v11H3V5a1 1 0 0 1 1-1ZM2 19h20`)
	prompt       = icon(`M4 5l7 7-7 7M13 19h7`)
	next         = icon(`M9 5l7 7-7 7`)
	plus         = icon(`M5 12h14M12 5v14`)
)

func icon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path fill="none" stroke="black" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="` + path + `"/></svg>`))
}

func stateLabel(m *monitor) {
	ui.Badge(func() string {
		state := m.state.Get()
		if len([]rune(state)) > 8 {
			return "连接异常"
		}
		return state
	}).Style(s.Padding(4, 8), s.Background(func() s.Color {
		if m.online.Get() {
			return okBg
		}
		return panel
	}), s.FontSize(12), s.FontWeight(s.Semibold), s.NoShrink(true), s.TextColor(func() s.Color {
		if m.online.Get() {
			return okInk
		}
		return ink2
	}))
}

func meter(label string, v func() float64, color s.Color) {
	levels := &ui.MeterLevels{NormalColor: color}
	ui.Meter(v, 0, 1, levels).Label(label).Style(s.Width(s.Fill), s.Height(5), s.Background(separator))
}

// 缺少相邻采样时，网速用空值表示，不画成零流量。
type series struct {
	name   string
	color  s.Color
	value  func(sample) float64
	format func(float64) string
}

var (
	processor = series{"CPU", cpuColor, func(x sample) float64 { return x.cpu }, pctText}
	memory    = series{"内存", memColor, func(x sample) float64 { return x.mem }, pctText}
	download  = series{"下载", brand, func(x sample) float64 { return x.rx }, fmtRate}
	upload    = series{"上传", txColor, func(x sample) float64 { return x.tx }, fmtRate}
)

func pctText(v float64) string { return pct(v / 100) }
func (sr series) reading(m *monitor) func() string {
	return func() string {
		h := m.hist.Get()
		if len(h) == 0 {
			return "—"
		}
		v := sr.value(h[len(h)-1])
		if math.IsNaN(v) {
			return "—"
		}
		return sr.format(v)
	}
}
func pctScale([]sample) chart.Linear { return chart.NewLinear(0, 100) }
func netScale(h []sample) chart.Linear {
	hi := 1024.0
	for _, x := range h {
		if !math.IsNaN(x.rx) {
			hi = max(hi, x.rx, x.tx)
		}
	}
	return chart.NewLinear(0, hi).Nice(3)
}

// 用实际采样跨度标注横轴。
func span(h []sample) time.Duration {
	if len(h) < 2 {
		return 0
	}
	return h[len(h)-1].at.Sub(h[0].at)
}
func historyLabel(h []sample) string {
	d := span(h).Round(time.Second)
	if d <= 0 {
		return "正在采样"
	}
	if d < time.Minute {
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	}
	return fmt.Sprintf("%d 分 %d 秒前", int(d.Minutes()), int(d.Seconds())%60)
}

// 只在采样变化时重算坐标，不在绘制时重复计算。
func trace(area ui.Element, m *monitor, lines []series, scale func([]sample) chart.Linear, grid bool) {
	var xs []float32
	var ys [][]float32
	var ticks []chart.Tick
	ui.Effect(func() {
		h := m.hist.Get()
		y := scale(h)
		ticks = y.Ticks(3)
		xs = make([]float32, len(h))
		ys = make([][]float32, len(lines))
		d := span(h)
		for i, v := range h {
			xs[i] = 1
			if d > 0 {
				xs[i] = float32(v.at.Sub(h[0].at)) / float32(d)
			}
		}
		for i, sr := range lines {
			for _, v := range h {
				ys[i] = append(ys[i], min(max(y.At(sr.value(v)), 0), 1))
			}
		}
		area.Repaint()
	})
	area.Draw(func(p *ui.Painter, r ui.Rect) {
		if grid {
			for _, tk := range ticks {
				py := chart.Y(r, tk.At)
				p.Line(r.X, py, r.X+r.W, py, 1, separator)
			}
		}
		for i, sr := range lines {
			n := len(xs)
			if n == 0 {
				continue
			}
			if n >= 2 {
				if i == 0 {
					p.FillPath(chart.Area(r, xs, nil, ys[i], chart.CurveLinear), sr.color.Alpha(0.08))
				}
				p.StrokePath(chart.Line(r, xs, ys[i], chart.CurveLinear), 1.8, sr.color)
			}
			if v := ys[i][n-1]; !math.IsNaN(float64(v)) {
				p.Fill(ui.Rect{X: r.X + r.W - 3, Y: chart.Y(r, v) - 2.5, W: 5, H: 5}, sr.color, 2.5)
			}
		}
	})
}
func trend(m *monitor, lines []series, scale func([]sample) chart.Linear) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(14), enter).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			for _, sr := range lines {
				ui.Row().Style(s.Width(0), s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text(sr.name).Style(s.TextColor(sr.color), s.FontWeight(s.Semibold), small)
					ui.Text(sr.reading(m)).Style(s.FontWeight(s.Semibold), s.FontSize(15), s.SingleLine(true))
				})
			}
		})
		axes := chart.Axes{Gap: 8, Label: func(_ chart.Side, t chart.Tick) {
			ui.Text(t.Label).Style(s.NoWrap(true), s.FontSize(11), s.TextColor(ink2))
		}, Ticks: func(side chart.Side) []chart.Tick {
			if side != chart.Left {
				return nil
			}
			ticks := scale(m.hist.Get()).Ticks(3)
			for i := range ticks {
				ticks[i].Label = lines[0].format(ticks[i].Value)
			}
			return ticks
		}}
		chart.Plot(axes, func(area ui.Element) { trace(area, m, lines, scale, true) }).Label(lines[0].name+"趋势").Style(s.Width(s.Fill), s.Height(148))
		ui.Row().Children(func() {
			ui.Text(func() string { return historyLabel(m.hist.Get()) }).Style(secondary, s.Grow(1))
			ui.Text(m.text(func(st *status.Status) string { return st.Time.Local().Format("15:04:05") })).Style(secondary)
		})
	})
}
