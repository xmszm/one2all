// The lab is a separate, ephemeral app. It deliberately has no terminal,
// device store, update installer or access to the main app's secrets.
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"one2all/lab/bench"
)

func ms(d time.Duration) string {
	if d < time.Millisecond {
		return "<1"
	}
	return fmt.Sprintf("%.0f", d.Seconds()*1000)
}
func report(mode int, results [3]bench.Result) string {
	title := "手机与电脑 · IPv4"
	if mode == 1 {
		title = "本机模拟 · IPv4 · RTT 40 ms · 每方向丢包 1%"
	}
	lines := []string{"one2all Lab · " + title}
	for _, r := range results {
		if r.Engine != "" {
			lines = append(lines, r.String())
		}
	}
	return strings.Join(lines, "\n")
}
func run(ctx context.Context, mode int, ev bench.Events) error {
	if mode == 0 {
		return bench.Phone(ctx, ev)
	}
	return bench.Local(ctx, bench.Profile{RTT: 40 * time.Millisecond, Loss: .01, Seed: 1}, 40, ev.Result)
}
func view() { screen(run) }
func screen(test func(context.Context, int, bench.Events) error) {
	c := ui.Current()
	mode := ui.NewSignal(0)
	busy := ui.NewSignal(false)
	code := ui.NewSignal("")
	msg := ui.NewSignal("")
	rows := ui.NewSignal([3]bench.Result{})
	count := ui.NewSignal(0)
	clear := func() { rows.Set([3]bench.Result{}); count.Set(0); code.Set(""); msg.Set("") }
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(mode.Get, func(_, _ int) { stop(); busy.Set(false); clear() })
	start := func() {
		if busy.Peek() {
			stop()
			busy.Set(false)
			code.Set("")
			msg.Set("测试已停止")
			return
		}
		clear()
		busy.Set(true)
		m := mode.Peek()
		ctx, end := context.WithCancel(context.Background())
		cancel = end
		msg.Set("正在创建临时测试码…")
		if m == 1 {
			msg.Set("正在模拟网络…")
		}
		post := func(fn func()) {
			c.Post(func() {
				if ctx.Err() == nil {
					fn()
				}
			})
		}
		ev := bench.Events{Invite: func(text string) {
			post(func() {
				code.Set(text)
				if text != "" {
					msg.Set("等待电脑加入 · 5 分钟内有效")
				}
			})
		}, Status: func(text string) { post(func() { msg.Set(text) }) }, Result: func(r bench.Result) {
			post(func() {
				i := count.Peek()
				if i >= 3 {
					return
				}
				values := rows.Peek()
				values[i] = r
				rows.Set(values)
				count.Set(i + 1)
			})
		}}
		go func() {
			e := test(ctx, m, ev)
			post(func() {
				stop()
				busy.Set(false)
				code.Set("")
				if e == nil {
					msg.Set("测试完成，三条线路均已校验")
				} else if count.Peek() > 0 {
					msg.Set("部分测试未通过，请查看下方结果")
				} else {
					msg.Set("连接未完成，请检查网络后重试")
				}
			})
		}()
	}
	colour := func(a, b string) s.Color { return s.LightDark(s.Hex(a), s.Hex(b)) }
	brand := colour("#2657ce", "#acc6fe")
	surface := colour("#ffffff", "#202835")
	hint := s.Of(s.FontSize(14), s.TextColor(colour("#4e5f78", "#b1bfce")), s.BreakAll(true))
	title := s.Of(s.FontSize(17), s.FontWeight(s.Semibold))
	wide := s.Width(s.Fill)
	ui.Column().Style(wide, s.Height(s.Fill), s.Background(colour("#f2f5fb", "#10151d"))).Children(func() {
		ui.ScrollView().Style(wide, s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(wide, s.Padding(22, 18), s.Gap(16)).Children(func() {
				ui.Row().Style(wide, s.Align(s.Center)).Children(func() {
					ui.Text("直连实验").Style(s.FontSize(26), s.FontWeight(s.Bold), s.Grow(1))
					ui.Text("one2all Lab").Style(s.FontSize(15), s.TextColor(brand), s.FontWeight(s.Semibold))
				})
				seg := ui.Segmented(mode, "手机与电脑", "本机模拟").FillEqually()
				seg.Label("实验环境").Disabled(busy).IgnoreInput(busy).Style(s.Padding(3), s.Radius(14), s.BorderWidth(0), s.Background(colour("#e4eaf5", "#2a3444")))
				for i := range 2 {
					seg.Choice(i).Style(s.Height(46), s.Radius(11), s.Checked(s.Background(surface), s.TextColor(brand)))
				}
				ui.Column().Style(wide, s.Padding(16), s.Radius(16), s.Gap(10), s.Background(surface)).Children(func() {
					ui.Show(func() bool { return mode.Get() == 0 }, func() {
						ui.Text("在电脑上运行").Style(title)
						ui.Text(".\\one2all-lab.exe -phone").Style(s.Font("monospace"), s.FontSize(16), s.TextColor(brand), s.BreakAll(true))
						ui.Show(func() bool { return code.Get() != "" }, func() { ui.Text(code).Style(s.Font("monospace"), s.FontSize(28), s.FontWeight(s.Semibold)) })
						ui.Text("将本页测试码输入电脑。验证跨网请用移动数据，并保持本页打开。").Style(hint)
					}, func() {
						ui.Text("模拟移动网络").Style(title)
						ui.Text("仅在本机回环运行，模拟 40 ms 往返、每个方向 1% 丢包。无需电脑，不代表真实移动网络。").Style(hint)
					})
				})
				ui.Text("测试结果 · 毫秒").Style(title)
				cols := []ui.TableColumn{{Title: "协议", Width: 85, RowHeader: true, Fixed: true}, {Title: "就绪", Align: s.End, Fixed: true}, {Title: "中位", Align: s.End, Fixed: true}, {Title: "P95", Align: s.End, Fixed: true}}
				ui.Table([]int{0, 1, 2}, func(i int) int { return i }, cols, func(i, j int) {
					ui.Text(func() string {
						if j == 0 {
							return []string{"WebRTC", "QUIC", "KCP"}[i]
						}
						r := rows.Get()[i]
						if r.Engine == "" {
							return "—"
						}
						if r.Failure != "" {
							if j == 1 {
								return "失败"
							}
							return "—"
						}
						return ms([]time.Duration{r.Ready, r.Median, r.P95}[j-1])
					}).Style(s.FontSize(14))
				}).RowHeight(43).Style(wide, s.Height(170), s.Radius(12), s.Background(surface))
				for i := range 3 {
					ui.Show(func() bool { return rows.Get()[i].Failure != "" }, func() {
						ui.Text(func() string { r := rows.Get()[i]; return string(r.Engine) + " · " + r.Failure }).Style(hint)
					})
				}
				ui.Text("就绪包含 SSH 验证。每条线路测 40 次回显，再校验 256 KiB 数据。仅回送随机数据，不开放终端，不保存授权。").Style(hint)
				ui.Show(func() bool { return count.Get() > 0 }, func() {
					ui.Button("复制详细结果").Style(wide, s.Height(48)).OnClick(func() { c.Clipboard().SetText(report(mode.Peek(), rows.Peek())); c.Toast("已复制测试结果") })
				})
			})
		})
		ui.Column().Style(wide, s.NoShrink(true), s.Padding(12, 18), s.Gap(9), s.Background(surface)).Children(func() {
			ui.Show(func() bool { return msg.Get() != "" }, func() { ui.Text(msg).Style(hint) })
			ui.Show(busy, func() {
				ui.ProgressBar(func() float64 { return float64(count.Get()) / 3 }).Label("测试进度").Style(wide, s.Height(4))
			})
			ui.PrimaryButton(func() string {
				if busy.Get() {
					return "停止测试"
				}
				if mode.Get() == 1 {
					return "开始模拟"
				}
				return "生成测试码"
			}).Style(wide, s.Height(52), s.Radius(26), s.Background(brand), s.TextColor(colour("#ffffff", "#10151d")), s.FontSize(16)).OnClick(start)
		})
	})
}
func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "one2all Lab", Width: 390, Height: 810, Content: ui.View(view)})
	})
	if e := mygo.App.Run(); e != nil {
		log.Fatal(e)
	}
}
