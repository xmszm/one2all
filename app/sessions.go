package main

import (
	"slices"
	"strings"
	"unicode"

	"app/term"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// 设备 ID + 会话名唯一。只允许单个名称，不把终端内容拼进远端命令。
func validSession(name string) bool {
	if name == "" || len(name) > 96 {
		return false
	}
	for _, ch := range name {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune("_-.", ch) {
			return false
		}
	}
	return true
}

func (a *app) findRoom(n node, name string) *room {
	for _, r := range a.rooms.Peek() {
		if r.device.id() == n.id() && r.name == name {
			return r
		}
	}
	return nil
}

func (a *app) open(n node, code string) { a.activate(n, "main", code) }

func (a *app) activate(n node, name, code string) {
	if !validSession(name) {
		a.ctx.Toast("这个会话名暂不支持")
		return
	}
	if old := a.active.Peek(); old != nil {
		old.term.Leave()
	}
	r := a.findRoom(n, name)
	if r != nil && code != "" {
		a.detach(r)
		r = nil
	}
	if r == nil {
		r = &room{app: a, device: n, name: name, route: ui.NewSignal(""), message: ui.NewSignal(""), busy: ui.NewSignal(false)}
		r.term = term.New(term.Options{
			CanSend:    func() bool { return r.message.Peek() == "" && !r.busy.Peek() && !r.closed },
			FontSize:   float32(a.fontSize.Peek()),
			OnFontSize: func(v float32) { a.fontSize.Set(float64(v)) },
		})
		a.rooms.Set(append(slices.Clone(a.rooms.Peek()), r))
		// 在首次布局后请求正确的 PTY 尺寸。
		if a.live {
			r.message.Set("正在连接…")
			a.ctx.After(0, func() { r.connect(code) })
		}
	} else if r.connected && r.message.Peek() == "" {
		a.used(n)
	}
	a.active.Set(r)
	a.switching.Set(false)
	a.tap()
	switch a.router.Path() {
	case "/":
		a.router.Push("/terminal")
	case "/monitor":
		a.router.Push("/monitor/terminal")
	}
}

func (a *app) detach(r *room) {
	r.close()
	a.rooms.Set(slices.DeleteFunc(slices.Clone(a.rooms.Peek()), func(v *room) bool { return v == r }))
	if a.active.Peek() == r {
		a.active.Set(nil)
	}
}

func (a *app) resumePanel() {
	ui.Show(func() bool { return a.active.Get() != nil && a.query.Get() == "" }, func() {
		ui.ButtonBase().Label("继续上次会话").Style(s.Width(s.Fill), s.Background(resumeInk), s.Radius(18), s.Padding(16), s.Gap(14), s.Pressed(s.Background(s.Hex("#283e77"))), enter).OnClick(func() {
			if r := a.active.Peek(); r != nil {
				a.activate(r.device, r.name, "")
			}
		}).Children(func() {
			glyph(terminalIcon, 28, s.Hex("#acc8ff"))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Text(func() string {
					if r := a.active.Get(); r != nil && r.message.Get() != "" {
						return "上次会话 · 未连接"
					}
					return "继续上次会话"
				}).Style(s.TextColor(s.Hex("#bcd1ff")), small)
				ui.Text(func() string {
					if r := a.active.Get(); r != nil {
						return r.title() + "  /  " + r.name
					}
					return ""
				}).Style(sectionTitle, s.SingleLine(true), s.TextColor(s.Hex("#f6f9ff")))
			})
			glyph(next, 20, s.Hex("#c7d8ff"))
		})
	})
}

var resumeInk = s.Hex("#192e60")

func (a *app) sessionsPage() {
	mode := ui.NewSignal(0)
	ui.Row().Style(s.Padding(12, 18), s.Height(72)).Children(func() {
		ui.Text("会话").Style(heading, s.Grow(1))
		ui.ButtonBase().Hidden(func() bool { return mode.Get() != 0 }).Style(rowPress, s.Padding(0, 12), s.Height(48), s.Gap(6), s.TextColor(brand)).OnClick(func() { a.switching.Set(true) }).Children(func() { glyph(plus, 18, brand); ui.Text("新建会话") })
	})
	ui.Column().Style(s.Padding(0, 18, 6, 18)).Children(func() { segmented(mode, "会话类别", "终端", "AI 对话") })
	ui.Show(func() bool { return mode.Get() == 1 }, func() {
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Text("仅保留本次运行的对话").Style(secondary)
				a.chatHistory()
				ui.PrimaryButton("新对话").Style(action).OnClick(func() { a.ai.reset(); a.tab.Set(agentTab) })
			})
		})
	}, a.terminalSessions)
}

func (a *app) terminalSessions() {
	ui.ScrollView().Children(func() {
		ui.Column().Style(body).Children(func() {
			hasRemote := func() bool {
				for _, n := range a.nodes.Get() {
					if len(a.available(n, false)) > 0 {
						return true
					}
				}
				return false
			}
			ui.Show(func() bool { return len(a.rooms.Get()) == 0 && !hasRemote() }, func() {
				empty(terminalIcon, "没有打开的终端", "选择设备或接入电脑上正在运行的会话。")
				ui.PrimaryButton("选择设备").Style(action).OnClick(func() { a.tab.Set(computerTab) })
			})
			ui.Show(func() bool { return len(a.rooms.Get()) > 0 }, func() { ui.Text("手机已打开").Style(secondary) })
			ui.For(a.rooms, func(r *room) *room { return r }, func(r *room) {
				ui.Row().Style(group, s.Padding(4, 6)).Children(func() {
					ui.ButtonBase().Label(func() string { return r.title() + " / " + r.name }).Style(rowPress, s.Grow(1), s.Gap(12), s.Padding(12), s.Justify(s.Start)).OnClick(func() { a.activate(r.device, r.name, "") }).Children(func() {
						glyph(terminalIcon, 24, brand)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
							ui.Text(r.name).Style(sectionTitle, s.SingleLine(true))
							ui.Text(r.title).Style(secondary, s.SingleLine(true))
							ui.Show(func() bool { return r.message.Get() != "" }, func() { ui.Text(r.message).Style(secondary, s.SingleLine(true)) })
						})
					})
					iconButton("断开 "+r.name, closeIcon, func() { a.detach(r); a.ctx.Toast("已从手机断开，电脑会话不受影响") }).Style(s.TextColor(ink2))
				})
			})
			ui.Show(hasRemote, func() { ui.Text("电脑上可接入").Style(secondary) })
			ui.For(a.nodes, node.id, func(n node) { a.choices(n, false) })
		})
	})
}

func (a *app) available(n node, picker bool) []string {
	m := a.monitors[n.id()]
	if m == nil {
		return nil
	}
	var names []string
	if picker {
		names = append(names, "main")
	}
	if st := m.status.Get(); st != nil && m.online.Get() {
		for _, session := range st.Sessions {
			if validSession(session.Name) && !slices.Contains(names, session.Name) {
				names = append(names, session.Name)
			}
		}
	}
	for _, r := range a.rooms.Get() {
		if r.device.id() != n.id() {
			continue
		}
		if picker {
			if !slices.Contains(names, r.name) {
				names = append(names, r.name)
			}
		} else {
			names = slices.DeleteFunc(names, func(name string) bool { return name == r.name })
		}
	}
	return names
}

// 选择器不因探针每两秒刷新而重建。
func (a *app) choices(n node, picker bool) {
	m := a.monitors[n.id()]
	if m == nil {
		return
	}
	names := ui.NewMemoFunc(func() []string { return a.available(n, picker) }, slices.Equal)
	ui.Show(func() bool { return len(names.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(10)).Children(func() { ui.Text(n.Name).Style(sectionTitle, s.Grow(1), s.SingleLine(true)); stateLabel(m) })
			ui.Column().Style(group).Children(func() {
				ui.For(names, func(name string) string { return name }, func(name string) {
					selected := func() bool {
						r := a.active.Get()
						return picker && r != nil && r.device.id() == n.id() && r.name == name
					}
					mobile.ListRow(mobile.RowOptions{Title: name, Subtitle: n.addr(), Leading: func() { glyph(terminalIcon, 21, brand) }, Trailing: func() { ui.Show(selected, func() { glyph(checkIcon, 20, brand) }) }}).Label("打开 " + n.Name + " / " + name).Style(s.Background(func() s.Color {
						if selected() {
							return brandWash
						}
						return paper
					})).OnClick(func() { a.activate(n, name, "") })
				})
			})
		})
	})
}

func (a *app) switcher() {
	// 单台电脑时收紧选择面板；编辑新会话名时给软键盘预留滚动空间。
	mobile.Sheet(a.switching, mobile.SheetOptions{Label: "切换会话", Detents: []float32{0.68, 0.96}}, func() {
		chosen := ui.NewSignal[node](node{})
		draft := ui.NewSignal("")
		errMsg := ui.NewSignal("")
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Row().Children(func() {
					ui.Text(func() string {
						if a.router.Path() == "/" {
							return "选择设备与会话"
						}
						return "切换会话"
					}).Style(title, s.Grow(1))
					iconButton("关闭会话列表", closeIcon, func() { a.switching.Set(false) })
				})
				ui.Show(func() bool { return len(a.nodes.Get()) == 0 }, func() { ui.Text("请先在设备页添加电脑。").Style(secondary) })
				ui.For(a.ordered, node.id, func(n node) {
					a.choices(n, true)
					ui.Show(func() bool { return chosen.Get().id() == n.id() }, func() {
						submit := func() {
							name := strings.TrimSpace(draft.Peek())
							if !validSession(name) {
								errMsg.Set("请输入会话名，可用中英文、数字和 - _ .")
								return
							}
							a.activate(n, name, "")
						}
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.TextInput(draft).Placeholder("会话名称").Capitalize(ui.CapitalizeNone).Autocorrect(false).OnSubmit(submit).Label("会话名称").Style(s.Grow(1), s.Height(48)).AutoFocus()
							ui.PrimaryButton("打开").Style(s.Height(48)).OnClick(submit)
						})
						ui.Text(errMsg).Style(errStyle)
					}, func() {
						ui.ButtonBase().Style(rowPress, s.Height(48), s.Gap(6), s.TextColor(brand)).Label("新建 " + n.Name + " 会话").OnClick(func() { draft.Set(""); errMsg.Set(""); chosen.Set(n) }).Children(func() { glyph(plus, 18, brand); ui.Text("新建会话") })
					})
				})
			})
		})
	})
}

func (a *app) workspace() {
	ui.Themed(ui.DarkTheme()).Style(fill, s.Background(term.Background)).Children(func() {
		ui.Row().Style(s.Height(56), s.NoShrink(true), s.Padding(0, 6), s.Background(s.Hex("#171f31"))).Children(func() {
			iconButton("返回列表", backIcon, a.router.Back)
			ui.ButtonBase().Label("切换设备和会话").Style(s.Grow(1), s.MinWidth(0), s.Height(48), s.Gap(6), rowPress).OnClick(func() { a.switching.Set(true) }).Children(func() {
				ui.Column().Style(s.MinWidth(0), s.MaxWidth(s.Percent(87)), s.Gap(1)).Children(func() {
					ui.Text(func() string {
						if r := a.active.Get(); r != nil {
							return r.title()
						}
						return "终端"
					}).Style(sectionTitle, s.TextAlign(s.Center), s.SingleLine(true))
					ui.Text(func() string {
						if r := a.active.Get(); r != nil {
							if route := r.route.Get(); route != "" && r.device.Hub != "" {
								return r.name + " · " + route
							}
							return r.name
						}
						return ""
					}).Style(secondary, s.SingleLine(true), s.TextAlign(s.Center))
				})
				glyph(downIcon, 18, s.Hex("#aac5ff"))
			})
			iconButton("编辑整句", pencilIcon, func() {
				if r := a.active.Peek(); r != nil {
					r.term.ComposeLine()
				}
			})
		})
		ui.Dynamic(func() {
			r := a.active.Get()
			if r == nil {
				return
			}
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), enter).Children(func() {
				ui.Show(func() bool { return r.message.Get() != "" }, func() {
					ui.Row().Style(s.Padding(4, 12), s.Gap(8), s.Background(s.Hex("#202b41"))).Children(func() {
						ui.Text(r.message).Style(s.Grow(1), s.FontSize(13), s.BreakAll(true), s.MaxLines(3))
						ui.Show(r.busy, func() { ui.Spinner() }, func() { ui.Button("重连").Style(s.Height(48)).OnClick(func() { r.connect("") }) })
					})
				})
				r.term.View().Style(s.Width(s.Fill), s.Grow(1))
				r.term.Keys()
			})
			r.term.Shortcuts()
		})
	})
}
