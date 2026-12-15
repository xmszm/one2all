package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"one2all/core/online"
	"one2all/core/status"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	paper        = adaptive("#ffffff", "#1c2433")
	okInk        = adaptive("#09734e", "#75e0b4")
	okBg         = adaptive("#def6eb", "#153e34")
	signalIcon   = icon(`M4 8a12 12 0 0 1 16 0M7 12a7.5 7.5 0 0 1 10 0M10 16a3 3 0 0 1 4 0M12 20h.01`)
	settingsIcon = icon(`M3 6h4m4 0h10M3 12h10m4 0h4M3 18h5m4 0h9M7 4v4h4V4zM13 10v4h4v-4zM8 16v4h4v-4z`)
	terminalIcon = icon(`M3 4h18v16H3zM7 9l3 3-3 3m6 0h4`)
	statsIcon    = icon(`M3 18v-5m6 5V6m6 12V9m6 9V3`)
	backIcon     = icon(`M20 12H4m7-7-7 7 7 7`)
	downIcon     = icon(`M5 9l7 7 7-7`)
	pinIcon      = icon(`M8 3h8l-1 7 4 4H5l4-4zM12 14v7`)
	windowsIcon  = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24"><path d="M2 5l8-1v7H2zm10-1.3L22 2v9H12zM2 13h8v7l-8-1zm10 0h10v9l-10-1.7z"/></svg>`))
	linuxIcon    = icon(`M3 3h18v7H3zM3 14h18v7H3zM7 6.5h1M7 17.5h1`)
	macIcon      = icon(`M3 4h18v13H3zM8 21h8m-4-4v4M3 14h18`)
	pencilIcon   = icon(`M4 16L16 4l4 4L8 20l-5 1zM14 6l4 4`)
	trashIcon    = icon(`M3 6h18M9 6V3h6v3m3 0-1 15H7L6 6m4 4v7m4-7v7`)
	closeIcon    = icon(`M6 6l12 12M6 18L18 6`)
	checkIcon    = icon(`M4 12l5 5L20 6`)
	quickMotion  = &ui.Transition{Animation: ui.Animation{Duration: 155 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true, Colors: true}
	enter        = s.Of(s.Enter(s.Opacity(0), s.Y(5)), ui.Animate(quickMotion))
	body         = s.Of(s.Width(s.Fill), s.Padding(12, 18, 30, 18), s.Gap(14))
	group        = s.Of(s.Width(s.Fill), s.Background(paper), s.Radius(18), s.Overflow(s.Clip))
	heading      = s.Of(s.FontSize(28), s.FontWeight(s.Bold))
	rowPress     = s.Of(s.Radius(12), s.Pressed(s.Background(brandWash)), ui.Animate(quickMotion))
)

func glyph(v *ui.SVG, size float32, col s.Color) {
	ui.Icon(v).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(col))
}

func iconButton(label string, v *ui.SVG, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Style(rowPress, s.Width(48), s.Height(48), s.NoShrink(true)).OnClick(fn).Children(func() { ui.Icon(v).Style(s.Width(22), s.Height(22)) })
}

func nav(label string, v *ui.SVG) mobile.BarButton {
	return mobile.BarButton{Label: label, Icon: func(p *ui.Painter, r ui.Rect, c s.Color) { p.Icon(v, r, c) }}
}

func (a *app) tap() {
	if a.live && a.haptics.Peek() {
		mygo.Haptics.Selection()
	}
}

func (a *app) home() {
	pages := []func(){a.devices, a.agentPage, a.sessionsPage, a.settings}
	// 四个主页面保持挂载，保留滚动位置，隐藏页面不接收输入。
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		for i, makePage := range pages {
			hidden := func() bool { return a.tab.Get() != i }
			ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Dynamic(func() s.Attr {
				if hidden() {
					return s.Of(s.Opacity(0), s.Y(6))
				}
				return s.Of(s.Opacity(1), s.Y(0))
			}), ui.Animate(quickMotion)).AccessHidden(hidden).IgnoreInput(hidden).Children(makePage)
		}
	})
	mobile.BottomBar(a.tab, nav("电脑", computer), nav("Agent", aiIcon), nav("会话", terminalIcon), nav("设置", settingsIcon)).Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(separator))
	ui.Watch(a.tab.Get, func(i, prev int) {
		if i != prev {
			a.tap()
		}
	})
}

func (a *app) ordered() []node {
	ns := slices.Clone(a.nodes.Get())
	slices.SortStableFunc(ns, func(l, r node) int {
		if l.Pinned != r.Pinned {
			if l.Pinned {
				return -1
			}
			return 1
		}
		if l.LastUsed > r.LastUsed {
			return -1
		}
		if l.LastUsed < r.LastUsed {
			return 1
		}
		return 0
	})
	return ns
}

func (a *app) devices() {
	results := ui.NewMemoFunc(func() []node {
		q := strings.ToLower(strings.TrimSpace(a.query.Get()))
		return slices.DeleteFunc(a.ordered(), func(n node) bool { return !strings.Contains(strings.ToLower(n.Name+" "+n.addr()), q) })
	}, slices.Equal)
	ui.Column().Style(s.Padding(12, 18, 10, 18), s.Gap(14)).Children(func() {
		ui.Text("电脑").Style(heading)
		ui.Show(func() bool { return len(a.nodes.Get()) > 0 }, func() {
			ui.SearchField(a.query).Placeholder("搜索设备名称或地址").Autocorrect(false).Capitalize(ui.CapitalizeNone).Label("搜索设备").Style(s.Width(s.Fill), s.Height(48), s.FontSize(15), s.Radius(24), s.Background(paper), s.BorderWidth(0), s.Focused(s.BorderWidth(1), s.BorderColor(brand)))
		})
	})
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(body).Children(func() {
			ui.Show(func() bool { return len(a.nodes.Get()) == 0 }, func() {
				empty(computer, "还没有设备", "选择局域网或跨网络，把手机生成的命令复制到电脑上执行。")
			}, func() {
				a.resumePanel()
				ui.Row().Children(func() {
					ui.Text(func() string {
						if a.query.Get() != "" {
							return "搜索结果"
						}
						return "我的电脑"
					}).Style(sectionTitle, s.Grow(1))
					ui.Text(func() string {
						ns := results.Get()
						online := 0
						for _, n := range ns {
							if m := a.monitors[n.id()]; m != nil && m.online.Get() {
								online++
							}
						}
						return fmt.Sprintf("%d / %d 在线", online, len(ns))
					}).Style(secondary)
				})
				ui.Show(func() bool { return len(results.Get()) == 0 }, func() { empty(computer, "没有匹配的设备", "试试设备名称或 IP 地址。") })
				ui.For(results, node.id, a.deviceRow)
			})
		})
	})
	// 放在列表之外，左右手都能按到，也不遮挡最后一台设备。
	ui.Column().Style(s.Padding(8, 18, 14, 18), s.NoShrink(true)).Children(func() {
		ui.PrimaryButton("").Label("添加电脑").Style(action, s.Gap(8)).OnClick(a.openAdd).Children(func() {
			glyph(plus, 20, brandInk)
			ui.Text("添加电脑")
		})
	})
}

func empty(mark *ui.SVG, label, hint string) {
	ui.Column().Style(s.Padding(44, 8, 16, 8), s.Align(s.Center), s.Gap(12)).Children(func() {
		glyph(mark, 42, brand)
		ui.Text(label).Style(s.FontSize(19), s.FontWeight(s.Semibold))
		ui.Text(hint).Style(secondary, s.TextAlign(s.Center))
	})
}

func systemIcon(m *monitor) *ui.SVG {
	if st := m.status.Get(); st != nil {
		switch st.OS {
		case "windows":
			return windowsIcon
		case "linux":
			return linuxIcon
		case "darwin":
			return macIcon
		}
	}
	return computer
}

func (a *app) deviceRow(n node) {
	m := a.monitors[n.id()]
	manage := func() { a.tap(); a.selected = n; a.alias.Set(n.Name); a.managing.Set(true) }
	ui.Row().Style(group, s.Padding(4, 6, 4, 4), s.Gap(4), enter).Children(func() {
		ui.ButtonBase().Label("连接 "+n.Name).Style(rowPress, s.Grow(1), s.MinWidth(0), s.Padding(12, 8), s.Gap(10), s.Justify(s.Start)).OnClick(func() { a.open(n, "") }).OnLongPress(manage).Children(func() {
			ui.Box().Style(s.Width(44), s.Height(44), s.Radius(14), s.Background(brandWash), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(func() *ui.SVG { return systemIcon(m) }).Style(s.Width(23), s.Height(23), s.TextColor(brand))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					if n.Pinned {
						glyph(pinIcon, 14, brand)
					}
					ui.Text(n.Name).Style(sectionTitle, s.Grow(1), s.SingleLine(true))
					stateLabel(m)
				})
				ui.Text(func() string {
					if m.online.Get() && m.route.Get() != "" {
						label := m.route.Get()
						if latency := m.latency.Get(); latency != "" {
							label += " · " + latency
						}
						if local := m.localAddr.Get(); local != "" {
							label += " · " + local
						}
						return label
					}
					return n.addr()
				}).Style(secondary, s.SingleLine(true))
				ui.Show(func() bool { return m.status.Get() != nil }, func() {
					ui.Text(m.text(func(st *status.Status) string {
						if !m.online.Get() {
							return "上次更新 " + st.Time.Local().Format("01-02 15:04")
						}
						ram := "—"
						if st.MemTotal > 0 {
							ram = pct(m.memFrac())
						}
						label := fmt.Sprintf("CPU %s     内存 %s", pct(m.cpuFrac()), ram)
						if v := runningVersion(st); v != "" {
							label = v + "  ·  " + label
						}
						return label
					})).Style(secondary, s.SingleLine(true))
				})
			})
		})
		ui.ButtonBase().Label("监控 "+n.Name).Style(rowPress, s.Width(52), s.MinHeight(64), s.Direction(s.Vertical), s.Gap(4), s.TextColor(brand)).OnClick(func() { a.detail = m; a.router.Push("/monitor") }).OnLongPress(manage).Children(func() { glyph(statsIcon, 21, brand); ui.Text("监控").Style(s.FontSize(12)) })
	})
}

func (a *app) deviceDialogs() {
	mobile.Sheet(a.managing, mobile.SheetOptions{Label: "设备管理", Detents: []float32{0.54, 0.95}, Background: paper}, func() {
		n := a.selected
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Text(n.Name).Style(title, s.SingleLine(true))
				ui.Text(n.addr()).Style(secondary)
				item := func(label string, mark *ui.SVG, act func()) {
					mobile.ListRow(mobile.RowOptions{Title: label, Leading: func() { glyph(mark, 20, ink2) }}).OnClick(func() { a.managing.Set(false); act() })
				}
				item("重命名", pencilIcon, func() { a.renaming.Set(true) })
				pin := "置顶"
				if n.Pinned {
					pin = "取消置顶"
				}
				item(pin, pinIcon, func() { a.updateDevice(n.id(), func(v *node) { v.Pinned = !v.Pinned }) })
				if n.V3 && n.Hub != a.network.preferred.Peek().endpoint() {
					item("使用新的连接设置", signalIcon, func() { a.moving.Set(true) })
				}
				item("移除设备", trashIcon, func() { a.removing.Set(true) })
			})
		})
	})
	ui.Dialog(a.renaming, func(panel ui.Element) {
		submit := func() {
			if text := strings.TrimSpace(a.alias.Peek()); text != "" {
				a.updateDevice(a.selected.id(), func(n *node) { n.Name = text })
				a.renaming.Set(false)
			}
		}
		panel.Style(s.Gap(16), s.Padding(20), s.Width(s.Percent(88)), s.MinWidth(0))
		ui.Text("重命名设备").Style(sectionTitle)
		ui.TextInput(a.alias).OnSubmit(submit).Label("设备名称").Style(s.Height(48), s.Width(s.Fill)).AutoFocus()
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			ui.Button("取消").Style(s.Height(48)).OnClick(func() { a.renaming.Set(false) })
			ui.PrimaryButton("保存").Style(s.Height(48)).Disabled(func() bool { return strings.TrimSpace(a.alias.Get()) == "" }).OnClick(submit)
		})
	})
	ui.AlertDialog(a.moving, "更换这台电脑的连接设置？", func() string {
		dest := a.network.preferred.Get().endpoint()
		if dest == online.DefaultHub {
			dest = "default"
		}
		return "保留原有授权。请先在电脑执行 one2all signal use " + dest
	}, ui.AlertButton{Label: "取消"}, ui.AlertButton{Label: "更换", OnClick: func() { a.moveSignal(a.selected.id()) }})
	ui.AlertDialog(a.removing, "移除这台设备？", "将断开本机连接并清除本机草稿，不会终止电脑上的会话或撤销公钥。", ui.AlertButton{Label: "取消"}, ui.AlertButton{Label: "移除", Destructive: true, OnClick: func() { a.remove(a.selected.id()) }})
}

func (a *app) updateDevice(id string, edit func(*node)) {
	ns := slices.Clone(a.nodes.Peek())
	for i, n := range ns {
		if n.id() == id {
			edit(&ns[i])
			a.monitorFor(ns[i])
			a.persist(ns)
			return
		}
	}
}

func (a *app) release(id string) {
	a.ai.stop()
	for _, c := range a.ai.chats.Peek() {
		if c.last.Peek() == id {
			c.last.Set("")
		}
	}
	if m := a.monitors[id]; m != nil {
		m.stop()
		delete(a.monitors, id)
	}
	for _, r := range a.rooms.Peek() {
		if r.device.id() == id {
			a.detach(r)
		}
	}
}

func (a *app) remove(id string) {
	if m := a.monitors[id]; a.live && m != nil && m.node().V3 {
		forgetBinding(id)
	}
	a.release(id)
	if len(a.nodes.Peek()) == 1 {
		a.query.Set("")
	}
	a.persist(slices.DeleteFunc(slices.Clone(a.nodes.Peek()), func(n node) bool { return n.id() == id }))
}

type options struct {
	Appearance         int
	Font               float64
	AutoRetry, Haptics bool
}

func (a *app) loadPreferences() {
	o := options{AutoRetry: true, Haptics: true, Font: 14}
	if !preferences.Get("options", &o) {
		preferences.Get("terminalFontSize", &o.Font)
	}
	a.fontSize.Set(min(max(o.Font, 10), 22))
	a.appearance.Set(min(max(o.Appearance, 0), 2))
	a.autoRetry.Set(o.AutoRetry)
	a.haptics.Set(o.Haptics)
}

func (a *app) setupPreferences() {
	light := ui.LightTheme().WithAccent(s.Hex("#2657ce"))
	dark := ui.DarkTheme().WithAccent(s.Hex("#a7c4ff"))
	light.Background = s.Hex("#f2f5fb")
	light.Surface = s.Hex("#ffffff")
	light.Text = s.Hex("#121d35")
	light.TextMuted = s.Hex("#54637c")
	dark.Background = s.Hex("#101623")
	dark.Surface = s.Hex("#1c2433")
	dark.Text = s.Hex("#eaf1ff")
	dark.TextMuted = s.Hex("#b2c0d8")
	ui.Watch(a.appearance.Get, func(mode, _ int) {
		switch mode {
		case 1:
			a.ctx.SetTheme(light)
		case 2:
			a.ctx.SetTheme(dark)
		default:
			a.ctx.SetThemes(light, dark)
		}
	})
	ui.Watch(func() options {
		return options{a.appearance.Get(), a.fontSize.Get(), a.autoRetry.Get(), a.haptics.Get()}
	}, func(o, prev options) {
		for _, r := range a.rooms.Peek() {
			r.term.SetFontSize(float32(o.Font))
			if o.AutoRetry != prev.AutoRetry {
				r.retryChanged(o.AutoRetry)
			}
		}
		if a.live && prev.Font != 0 {
			ui.OnCleanup(a.ctx.After(250*time.Millisecond, func() {
				if err := preferences.Set("options", o); err != nil {
					a.ctx.Toast("设置保存失败")
				}
			}))
		}
	})
}

func (a *app) settings() {
	ui.ScrollView().Children(func() {
		ui.Column().Style(body, s.Gap(14)).Children(func() {
			ui.Text("设置").Style(heading)
			ui.Column().Style(group).Children(func() {
				mobile.ListRow(mobile.RowOptions{Title: "连接设置", Leading: func() { glyph(signalIcon, 23, brand) }, Trailing: func() {
					ui.Text(func() string { return a.network.preferred.Get().label() }).Style(secondary)
					glyph(next, 18, ink2)
				}}).OnClick(func() { a.router.Push("/signaling") })
				ui.ButtonBase().Label("配置模型").Style(rowPress, s.Padding(16), s.Gap(12), s.Width(s.Fill)).Disabled(a.ai.busy).OnClick(func() { a.router.Push("/model") }).Children(func() {
					glyph(aiIcon, 23, brand)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("AI 模型").Style(sectionTitle)
						ui.Text(func() string {
							cfg := a.ai.config.Get()
							if cfg.Model == "" {
								return "选择协议，设置模型和密钥"
							}
							return cfg.Model
						}).Style(secondary, s.SingleLine(true))
					})
					glyph(next, 18, ink2)
				})
			})
			ui.Column().Style(group, s.Padding(16), s.Gap(14)).Children(func() {
				ui.Text("外观").Style(sectionTitle)
				segmented(a.appearance, "主题", "跟随系统", "浅色", "深色")
				ui.Row().Children(func() {
					ui.Text("终端字号").Style(s.Grow(1))
					ui.Textf("%.0f", a.fontSize).Style(s.TextColor(brand), sectionTitle)
				})
				ui.Text("$ pi  /  终端预览").Style(s.Background(s.Hex("#101624")), s.TextColor(s.Hex("#cbdcff")), s.Font("monospace"), s.FontSize(func() float32 { return float32(a.fontSize.Get()) }), s.Padding(14), s.Radius(12), s.SingleLine(true))
				ui.StepSlider(a.fontSize, 10, 22, 1).Label("终端字号").Style(s.Height(48), s.Width(s.Fill))
			})
			ui.Column().Style(group).Children(func() {
				mobile.ListRow(mobile.RowOptions{Title: "终端自动重连", Subtitle: "网络恢复后重试", Trailing: func() { mobile.Switch(a.autoRetry, "终端自动重连") }}).OnClick(func() { a.autoRetry.Set(!a.autoRetry.Peek()) })
				mobile.ListRow(mobile.RowOptions{Title: "切换时振动", Trailing: func() { mobile.Switch(a.haptics, "切换时振动") }}).OnClick(func() { a.haptics.Set(!a.haptics.Peek()) })
			})
			ui.ButtonBase().Label("版本更新").Style(rowPress, s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Background(paper), s.Radius(18)).OnClick(func() {
				a.router.Push("/updates")
				if a.live && a.updates.latest.Peek().Tag == "" {
					a.checkUpdates(false)
				}
			}).Children(func() {
				brandMark()
				ui.Text("版本更新").Style(sectionTitle, s.Grow(1))
				ui.Text(func() string {
					if r := a.updates.latest.Get(); r.Tag != "" {
						return "发现 " + r.Tag
					}
					return releaseTag
				}).Style(secondary)
				glyph(next, 18, ink2)
			})
		})
	})
}

func segmented(selected *ui.Signal[int], name string, labels ...string) {
	seg := ui.Segmented(selected, labels...).FillEqually()
	seg.Label(name).Style(s.Radius(14), s.Background(panel), s.BorderWidth(0), s.Padding(3))
	for i := range labels {
		seg.Choice(i).Style(s.Height(48), s.Radius(11), s.Padding(0, 2), s.FontSize(14), s.Checked(s.TextColor(brand), s.Background(paper)), ui.Animate(quickMotion))
	}
}
