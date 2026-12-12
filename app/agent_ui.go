package main

import (
	"strings"

	"app/agent"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

const (
	computerTab = iota
	agentTab
	sessionsTab
	settingsTab
)

var (
	aiIcon      = icon(`M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H9l-6 4zM8 10h8m-4-4v8`)
	historyIcon = icon(`M3 11a9 9 0 1 1 2 7M3 5v6h6m3-4v5l4 2`)
	inputStyle  = s.Of(s.Width(s.Fill), s.Height(48), s.FontSize(15), s.Radius(12), s.Background(paper), s.BorderWidth(1), s.BorderColor(separator), s.Focused(s.BorderColor(brand)))
)

func (a *app) agentPage() {
	b := a.ai
	ui.Row().Style(s.Padding(8, 14, 6, 18), s.NoShrink(true)).Children(func() {
		ui.Text("Agent").Style(heading, s.Grow(1))
		iconButton("对话记录", historyIcon, func() { b.history.Set(true) })
		iconButton("新对话", plus, b.reset)
	})
	ui.Dynamic(func() {
		c := b.current.Get()
		ui.Show(func() bool { return len(c.lines.Get()) == 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(body, s.Gap(12)).Children(func() {
					ui.Text("想了解哪台电脑？").Style(title)
					ui.Text("我可以验证连接、查看资源用量和会话。查询后点终端图标可手动接管。").Style(secondary)

					ui.Column().Style(group).Children(func() {
						for _, hint := range []string{"哪些电脑在线？", "检查 CPU、内存和磁盘空间", "有哪些终端会话？"} {
							mobile.ListRow(mobile.RowOptions{Title: hint, Trailing: func() { glyph(next, 18, ink2) }}).OnClick(func() { c.draft.Set(hint) })
						}
					})
					ui.Text("发送时，模型会收到对话、设备名称、在线状态及查询结果。自动选择包含所有已配对电脑。").Style(secondary)
				})
			})
		}, func() {
			ui.List(c.lines, func(l chatLine) int { return l.ID }, func(l chatLine, _ ui.ListRow) {
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 18)).Children(func() {
					switch l.Kind {
					case "user":
						ui.Text(l.Text).Selectable().Style(s.AlignSelf(s.End), s.MaxWidth(s.Percent(88)), s.Padding(12, 14), s.Radius(16), s.Background(brandWash), s.FontSize(16), s.BreakAll(true))
					case "tool":
						ui.Text("设备返回 · "+l.Text).Selectable().Style(secondary, s.BreakAll(true), s.Padding(10), s.Background(paper), s.Radius(12))
					default:
						ui.Text(l.Text).Selectable().Style(s.FontSize(16), s.BreakAll(true))
					}
				})
			}).FollowEnd().Label("Agent 消息").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		})
		ui.Column().Style(s.Padding(4, 14, 10, 14), s.NoShrink(true), s.Gap(4)).Children(func() {
			c.usagePanel()
			ui.Show(func() bool { return b.config.Get().Model == "" }, func() { ui.PrimaryButton("配置 AI 模型").Style(action).OnClick(func() { a.router.Push("/model") }) })
			ui.Show(b.busy, func() {
				ui.Row().Style(s.Gap(8)).Children(func() { ui.Spinner(); ui.Text("正在处理…").Style(secondary) })
			})
			ui.Show(func() bool { return b.issue.Get() != "" }, func() { ui.Text(b.issue).Style(errStyle, small, s.BreakAll(true), s.MaxLines(3)) })
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.ButtonBase().Label("选择目标电脑").Disabled(b.busy).Style(rowPress, s.Height(48), s.Grow(1), s.Gap(6), s.Justify(s.Start)).OnClick(func() { b.picking.Set(true) }).Children(func() {
					glyph(computer, 19, brand)
					ui.Text(func() string {
						if c.target.Get() == "" {
							return "自动选择"
						}
						for _, n := range a.nodes.Get() {
							if n.id() == c.target.Get() {
								return n.Name
							}
						}
						return "设备已移除"
					}).Style(s.SingleLine(true), s.MinWidth(0), s.TextColor(brand))
					glyph(downIcon, 16, brand)
				})
				ui.Show(func() bool { return c.last.Get() != "" }, func() {
					iconButton("打开终端", terminalIcon, func() {
						for _, n := range a.nodes.Peek() {
							if n.id() == c.last.Peek() {
								a.open(n, "")
								return
							}
						}
						a.ctx.Toast("设备已移除")
					})
				})
				ui.ButtonBase().Hidden(func() bool { return b.config.Get().Model == "" }).Style(rowPress, s.Height(48), s.MaxWidth(s.Percent(38)), s.Padding(0, 6)).Label("模型设置").Disabled(b.busy).OnClick(func() { a.router.Push("/model") }).Children(func() {
					ui.Text(func() string {
						if model := b.config.Get().Model; model != "" {
							return model
						}
						return "未配置模型"
					}).Style(secondary, s.SingleLine(true), s.MinWidth(0))
					glyph(downIcon, 16, ink2)
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
				ui.TextArea(c.draft).Lines(1, 3).MaxLength(4096).Placeholder("输入任务…").OnSubmit(a.agentSend).Label("输入任务").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(48), s.Padding(12), s.FontSize(16), s.Background(paper), s.Radius(16), s.BorderColor(separator), s.Focused(s.BorderColor(brand)))
				ui.Show(b.busy, func() { ui.Button("停止").Style(s.Height(48), s.Width(68)).OnClick(b.stop) }, func() {
					ui.PrimaryButton("发送").Style(action, s.Width(68), s.Height(48)).Disabled(func() bool { return strings.TrimSpace(c.draft.Get()) == "" }).OnClick(a.agentSend)
				})
			})
		})
	})
}

func (a *app) agentDialogs() {
	b := a.ai
	mobile.Sheet(b.picking, mobile.SheetOptions{Label: "选择目标电脑", Detents: []float32{.6, .94}}, func() {
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Text("选择目标电脑").Style(title)
				ui.Text("更换目标会开启新对话，不会带入上一台电脑的消息。").Style(secondary)
				choose := func(id string) {
					c := b.current.Peek()
					if c.target.Peek() != id && len(c.lines.Peek()) > 0 {
						b.reset()
						b.current.Peek().draft.Set(c.draft.Peek())
						c = b.current.Peek()
					}
					c.target.Set(id)
					c.last.Set("")
					b.issue.Set("")
					b.picking.Set(false)
				}
				row := func(name, sub, id string) {
					mobile.ListRow(mobile.RowOptions{Title: name, Subtitle: sub, Trailing: func() {
						ui.Show(func() bool { return b.current.Get().target.Get() == id }, func() { glyph(checkIcon, 20, brand) })
					}}).Label("目标 " + name).OnClick(func() { choose(id) })
				}
				row("自动选择", "由模型从已配对的电脑中选择", "")
				ui.For(a.ordered, node.id, func(n node) {
					if n.HostKey != "" {
						row(n.Name, n.addr(), n.id())
					}
				})
			})
		})
	})
	mobile.Sheet(b.history, mobile.SheetOptions{Label: "对话记录", Detents: []float32{.72, .96}}, func() {
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Text("对话记录").Style(title)
				ui.Text("对话只保留在本次运行中。切换对话会停止当前请求。").Style(secondary)
				a.chatHistory()
				ui.PrimaryButton("新对话").Style(action).OnClick(b.reset)
			})
		})
	})
	ui.AlertDialog(b.forget, "移除模型配置？", "将从手机删除当前模型的 API Key，并停止当前请求。", ui.AlertButton{Label: "取消"}, ui.AlertButton{Label: "移除模型", Destructive: true, OnClick: b.clearConfig})
}

func (a *app) chatHistory() {
	b := a.ai
	ui.For(b.chats, func(c *chat) *chat { return c }, func(c *chat) {
		label := []rune(c.lines.Peek()[0].Text)
		name := string(label[:min(40, len(label))])
		mobile.ListRow(mobile.RowOptions{Title: name, Subtitle: c.cfg.Model, Leading: func() { glyph(aiIcon, 21, brand) }}).Style(s.Background(paper), s.Radius(14)).OnClick(func() { b.selectChat(c); a.tab.Set(agentTab) })
	})
}

func (a *app) modelPage() {
	b := a.ai
	cfg := b.config.Peek()
	if cfg.Protocol == "" {
		cfg.Protocol = agent.Responses
		cfg.BaseURL = cfg.Protocol.DefaultBase()
	}
	f := newModelForm(cfg, b.info)
	protocol, base, model, key, issue := f.protocol, f.base, f.model, f.key, f.issue
	ui.Watch(protocol.Get, func(next, prev string) {
		if prev != "" {
			base.Set(agent.Protocol(next).DefaultBase())
			key.Set("")
			model.Set("")
			f.invalidate()
			f.selectInfo(agent.ModelInfo{})
		}
	})
	ui.Watch(base.Get, func(next, prev string) {
		if next != prev {
			f.invalidate()
			if prev != "" {
				key.Set("")
				f.selectInfo(agent.ModelInfo{})
			}
		}
	})
	ui.Watch(key.Get, func(next, prev string) {
		if next != prev {
			f.invalidate()
		}
	})
	ui.Watch(a.router.Path, func(path, _ string) {
		if path != "/model" {
			f.invalidate()
			key.Set("")
		}
	})
	ui.OnCleanup(f.cancelFetch)
	f.modelPicker()
	ui.Row().Style(s.Padding(6, 8), s.Gap(6)).Children(func() { iconButton("返回", backIcon, a.router.Back); ui.Text("AI 模型").Style(title, s.Grow(1)) })
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(body, s.Gap(10)).Children(func() {
			ui.Text("接口协议").Style(sectionTitle)
			sel := ui.SelectBase(protocol)
			sel.Trigger.Label("选择接口协议").Style(inputStyle, s.Padding(0, 12), s.Gap(6)).Children(func() { ui.Text(protocol).Style(s.Grow(1), s.SingleLine(true)); glyph(downIcon, 18, ink2) })
			sel.Popup(func(panel ui.Element) {
				panel.Style(s.Width(sel.Trigger.Bounds().W), s.Background(paper), s.Padding(4), s.Radius(14), s.BorderWidth(1), s.BorderColor(separator), s.Overflow(s.Scroll), s.MaxHeight(224))
				for _, p := range agent.Protocols {
					sel.Item(p).Label(p).Style(s.Width(s.Fill), s.MinHeight(48), s.Padding(6, 10), s.Radius(10), s.Focused(s.Background(brandWash)), s.Checked(s.TextColor(brand))).Children(func() {
						ui.Text(p).Style(s.FontSize(14), s.Grow(1))
						ui.Show(func() bool { return protocol.Get() == p }, func() { glyph(checkIcon, 18, brand) })
					})
				}
			})
			ui.Text("Base URL").Style(sectionTitle)
			ui.TextInput(base).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("https://example.com/v1").Label("接口地址").Style(inputStyle)
			ui.Show(func() bool { return strings.HasPrefix(strings.ToLower(strings.TrimSpace(base.Get())), "http://") }, func() {
				ui.Text("HTTP 明文传输，请仅在可信内网使用。localhost 指这部手机。").Style(small, s.TextColor(txColor))
			})
			ui.Text("API Key").Style(sectionTitle)
			ui.TextInput(key).Password(true).Autocorrect(false).Capitalize(ui.CapitalizeNone).Placeholder(func() string {
				if cfg.Model != "" && base.Get() == cfg.BaseURL && protocol.Get() == string(cfg.Protocol) {
					return "已保存，留空沿用"
				}
				if (agent.Config{BaseURL: base.Get()}).Local() {
					return "内网免鉴权时可留空"
				}
				return "仅保存在手机安全存储中"
			}).Label("模型密钥").Style(inputStyle)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text("模型 ID").Style(sectionTitle, s.Grow(1))
				ui.Show(func() bool { return len(f.models.Get()) > 0 }, func() {
					ui.Button("选择模型").Style(s.Height(48)).OnClick(func() { f.search.Set(""); f.picker.Set(true) })
				})
				ui.Button(func() string {
					if f.loading.Get() {
						return "取消获取"
					}
					if len(f.models.Get()) > 0 {
						return "刷新"
					}
					return "获取模型"
				}).Style(s.Height(48), s.TextColor(brand)).OnClick(func() {
					if f.loading.Peek() {
						f.invalidate()
						return
					}
					f.fetchModels(b)
				})
			})
			ui.TextInput(model).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("从上游选择，或手动输入").OnChange(func() { f.selectInfo(agent.ModelInfo{}); f.issue.Set("") }).Label("模型名称").Style(inputStyle)
			ui.Text(func() string {
				c := agent.Config{Protocol: agent.Protocol(protocol.Get()), BaseURL: base.Get(), Model: model.Get()}
				if endpoint, err := c.Endpoint(); err == nil {
					return "请求地址：" + endpoint
				}
				if root, err := c.Root(); err == nil {
					return "模型列表：" + root + "/models"
				}
				return "内网可用 http://192.168.1.10:11434/v1，公网请用 HTTPS。"
			}).Style(secondary, s.BreakAll(true))
			f.parameters()
			if cfg.Model != "" {
				ui.Button("移除模型配置").Style(s.Height(48), s.TextColor(s.Palette.Danger)).OnClick(func() { a.router.Back(); b.forget.Set(true) })
			}
		})
	})
	ui.Column().Style(s.NoShrink(true), s.Padding(8, 18, 12, 18), s.Gap(6)).Children(func() {
		ui.Show(func() bool { return issue.Get() != "" }, func() { ui.Text(issue).Style(errStyle, small) })
		ui.PrimaryButton("保存模型").Style(action).Disabled(f.loading).OnClick(func() {
			nextCfg := f.config()
			meta, err := f.info()
			if err != nil {
				issue.Set(err.Error())
				return
			}
			if err := b.save(nextCfg, key.Peek(), meta); err != nil {
				issue.Set(err.Error())
				return
			}
			key.Set("")
			a.router.Back()
			a.ctx.Toast("模型已保存")
		})
	})
}
