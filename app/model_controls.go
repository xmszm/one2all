package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"app/agent"

	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

func priceText(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func limitText(n int64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func modelDetails(m agent.ModelInfo) string {
	fields := []string{}
	if m.Context > 0 {
		fields = append(fields, "上下文 "+limitText(m.Context))
	}
	if m.OutputLimit > 0 {
		fields = append(fields, "最大输出 "+limitText(m.OutputLimit))
	}
	if m.InputPrice != nil || m.OutputPrice != nil {
		if m.InputPrice != nil {
			fields = append(fields, "输入 $"+priceText(m.InputPrice)+"/M")
		}
		if m.OutputPrice != nil {
			fields = append(fields, "输出 $"+priceText(m.OutputPrice)+"/M")
		}
	}
	if len(fields) == 0 {
		return "上游未提供上下文和价格"
	}
	return strings.Join(fields, " · ")
}

func optionalPrice(raw string) (*float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) || f > 1e9 {
		return nil, errors.New("单价请填非负数字，未知请留空")
	}
	return &f, nil
}

// This state belongs to the settings route. No credential is retained in the
// catalog. Changing the endpoint, protocol or key invalidates an in-flight list.
type modelForm struct {
	protocol, base, key, model, issue *ui.Signal[string]
	limit, input, output              *ui.Signal[string]
	outputLimit                       *ui.Signal[int64]
	models                            *ui.Signal[[]agent.ModelInfo]
	loading, picker                   *ui.Signal[bool]
	search                            *ui.Signal[string]
	cancel                            context.CancelFunc
	generation                        int
}

func newModelForm(cfg agent.Config, m agent.ModelInfo) *modelForm {
	return &modelForm{protocol: ui.NewSignal(string(cfg.Protocol)), base: ui.NewSignal(cfg.BaseURL), key: ui.NewSignal(""), model: ui.NewSignal(cfg.Model), issue: ui.NewSignal(""),
		limit: ui.NewSignal(limitText(m.Context)), input: ui.NewSignal(priceText(m.InputPrice)), output: ui.NewSignal(priceText(m.OutputPrice)), outputLimit: ui.NewSignal(m.OutputLimit),
		models: ui.NewSignalFunc[[]agent.ModelInfo](nil, nil), loading: ui.NewSignal(false), picker: ui.NewSignal(false), search: ui.NewSignal("")}
}

func (f *modelForm) config() agent.Config {
	return agent.Config{Protocol: agent.Protocol(f.protocol.Peek()), BaseURL: strings.TrimRight(strings.TrimSpace(f.base.Peek()), "/"), Model: strings.TrimSpace(f.model.Peek())}
}

func (f *modelForm) info() (agent.ModelInfo, error) {
	m := agent.ModelInfo{ID: f.config().Model, OutputLimit: f.outputLimit.Peek()}
	var err error
	if val := strings.TrimSpace(f.limit.Peek()); val != "" {
		m.Context, err = strconv.ParseInt(val, 10, 64)
		if err != nil || m.Context < 1 || m.Context > 1e12 {
			return m, errors.New("上下文请填写正整数，未知请留空")
		}
	}
	m.InputPrice, err = optionalPrice(f.input.Peek())
	if err != nil {
		return m, err
	}
	m.OutputPrice, err = optionalPrice(f.output.Peek())
	return m, err
}

func (f *modelForm) selectInfo(m agent.ModelInfo) {
	f.limit.Set(limitText(m.Context))
	f.outputLimit.Set(m.OutputLimit)
	f.input.Set(priceText(m.InputPrice))
	f.output.Set(priceText(m.OutputPrice))
}

func (f *modelForm) choose(m agent.ModelInfo) {
	// A manual per-model rate fills a missing upstream rate, never another model's.
	var saved agent.ModelInfo
	if preferences.Get(infoName(f.configFor(m.ID)), &saved) && saved.ID == m.ID {
		if m.Context == 0 {
			m.Context = saved.Context
		}
		if m.InputPrice == nil {
			m.InputPrice = saved.InputPrice
		}
		if m.OutputPrice == nil {
			m.OutputPrice = saved.OutputPrice
		}
	}
	f.model.Set(m.ID)
	f.selectInfo(m)
	f.picker.Set(false)
	f.issue.Set("")
}

func (f *modelForm) configFor(id string) agent.Config { cfg := f.config(); cfg.Model = id; return cfg }

func (f *modelForm) cancelFetch() {
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
}

func (f *modelForm) invalidate() {
	f.cancelFetch()
	f.loading.Set(false)
	f.picker.Set(false)
	f.models.Set(nil)
	f.issue.Set("")
}

func (f *modelForm) fetchModels(b *assistant) {
	cfg := f.config()
	if _, err := cfg.Root(); err != nil {
		f.issue.Set(err.Error())
		return
	}
	f.invalidate()
	f.loading.Set(true)
	key := f.key.Peek()
	gen := f.generation
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	c := ui.Current()
	// Snapshot the credential namespace on the UI thread; never read signals from a worker.
	reuse := keyName(cfg) == keyName(b.config.Peek())
	go func() {
		defer cancel()
		client, err := credentials(cfg, key, reuse)
		var models []agent.ModelInfo
		if err == nil {
			models, err = b.fetch(ctx, client)
		}
		c.Post(func() {
			if gen != f.generation {
				return
			}
			f.loading.Set(false)
			f.cancel = nil
			if err != nil {
				msg := err.Error()
				if errors.Is(err, context.DeadlineExceeded) {
					msg = "获取模型超时，请检查上游地址"
				}
				f.issue.Set(msg)
				return
			}
			f.models.Set(models)
			f.search.Set("")
			f.picker.Set(true)
		})
	}()
}

func (f *modelForm) modelPicker() {
	mobile.Sheet(f.picker, mobile.SheetOptions{Label: "选择模型", Detents: []float32{.86, .96}}, func() {
		filtered := ui.NewMemoFunc(func() []agent.ModelInfo {
			needle := strings.ToLower(strings.TrimSpace(f.search.Get()))
			var out []agent.ModelInfo
			for _, m := range f.models.Get() {
				if strings.Contains(strings.ToLower(m.ID), needle) {
					out = append(out, m)
				}
			}
			return out
		}, nil)
		ui.Column().Style(s.Padding(12, 18), s.Gap(10), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Row().Children(func() {
				ui.Text(func() string { return fmt.Sprintf("选择模型 · %d", len(filtered.Get())) }).Style(title, s.Grow(1))
				iconButton("关闭模型列表", closeIcon, func() { f.picker.Set(false) })
			})
			ui.SearchField(f.search).Placeholder("搜索模型 ID").Autocorrect(false).Capitalize(ui.CapitalizeNone).Label("搜索模型").Style(inputStyle)
			ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() { ui.Text("没有匹配的模型").Style(secondary) })
			ui.List(filtered, func(m agent.ModelInfo) string { return m.ID }, func(m agent.ModelInfo, _ ui.ListRow) {
				ui.ButtonBase().Label("选用 "+m.ID).Style(rowPress, s.Width(s.Fill), s.MinHeight(68), s.Padding(10, 8), s.Gap(8)).OnClick(func() { f.choose(m) }).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(m.ID).Style(sectionTitle, s.BreakAll(true))
						ui.Text(modelDetails(m)).Style(secondary, s.BreakAll(true))
					})
					ui.Show(func() bool { return f.model.Get() == m.ID }, func() { glyph(checkIcon, 20, brand) })
				})
			}).Label("上游模型").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		})
	})
}

func (f *modelForm) parameters() {
	ui.Text("上下文窗口（Token）").Style(sectionTitle)
	ui.TextInput(f.limit).Keyboard(ui.KeyboardNumber).Placeholder("上游未提供时可手填").Label("上下文窗口").Style(inputStyle)
	ui.Show(func() bool { return f.outputLimit.Get() > 0 }, func() { ui.Textf("上游最大输出：%d Token", f.outputLimit).Style(secondary) })
	ui.Text("估算单价（美元 / 百万 Token）").Style(sectionTitle)
	ui.Row().Style(s.Gap(10)).Children(func() {
		for _, x := range []struct {
			name string
			v    *ui.Signal[string]
		}{{"输入", f.input}, {"输出", f.output}} {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(x.name).Style(secondary)
				ui.TextInput(x.v).Keyboard(ui.KeyboardDecimal).Placeholder("未知").Label(x.name + "单价").Style(inputStyle)
			})
		}
	})
	ui.Text("优先显示上游返回的费用。缺少金额时按输入、输出单价估算，不含缓存折扣或阶梯定价。留空表示未知。").Style(secondary)
}

func costLabel(t agent.Totals) string {
	if t.Requests == 0 || t.MissingPrices == t.Requests {
		return "费用未知"
	}
	prefix := ""
	if t.MissingPrices > 0 {
		prefix = "部分 "
	}
	if t.Estimates > 0 {
		prefix += "约 "
	}
	return fmt.Sprintf("%s%s %.6f", prefix, t.Currency, t.Cost)
}

func contextLabel(u agent.Usage, limit int64) string {
	if !u.HasInput {
		return "未返回"
	}
	if limit <= 0 {
		return fmt.Sprintf("%d / 未知", u.Input)
	}
	return fmt.Sprintf("%d / %d (%.1f%%)", u.Input, limit, 100*float64(u.Input)/float64(limit))
}

func (c *chat) usagePanel() {
	open := ui.NewSignal(false)
	ui.Show(func() bool { return c.usage.Get().Requests > 0 }, func() {
		ui.ButtonBase().Label("用量与费用").Style(rowPress, s.Height(48), s.Width(s.Fill), s.Gap(6)).OnClick(func() { open.Set(true) }).Children(func() {
			ui.Text(func() string {
				t := c.usage.Get()
				if t.MissingTokens == t.Requests && t.Total == 0 {
					return "用量未知"
				}
				label := fmt.Sprintf("%d Token", t.Total)
				if t.MissingTokens > 0 {
					label = "部分 " + label
				}
				if t.Last.HasInput && c.info.Context > 0 {
					label += fmt.Sprintf(" · 上下文 %.0f%%", 100*float64(t.Last.Input)/float64(c.info.Context))
				}
				return label
			}).Style(secondary, s.Grow(1), s.SingleLine(true))
			ui.Text(func() string { return costLabel(c.usage.Get()) }).Style(secondary, s.SingleLine(true))
			glyph(next, 16, ink2)
		})
	})
	mobile.Sheet(open, mobile.SheetOptions{Label: "用量详情", Detents: []float32{.72, .95}}, func() {
		ui.ScrollView().Children(func() {
			ui.Column().Style(body).Children(func() {
				ui.Row().Children(func() {
					ui.Text("本次对话").Style(title, s.Grow(1))
					iconButton("关闭用量详情", closeIcon, func() { open.Set(false) })
				})
				ui.Text(c.cfg.Model).Style(secondary, s.BreakAll(true))
				ui.Dynamic(func() {
					t := c.usage.Get()
					limit := c.info.Context
					ui.Text("最近请求 · 输入上下文").Style(sectionTitle)
					ui.Text(contextLabel(t.Last, limit)).Style(secondary)
					if limit > 0 && t.Last.HasInput {
						meter("上下文占用", func() float64 { return clamp01(float64(t.Last.Input) / float64(limit)) }, brand)
					}
					ui.Text(fmt.Sprintf("累计用量 · %d 次请求", t.Requests)).Style(sectionTitle)
					if t.MissingTokens > 0 {
						ui.Text(fmt.Sprintf("%d 次请求的用量不完整，仅统计已返回的数据。", t.MissingTokens)).Style(secondary)
					}
					if t.MissingTokens < t.Requests || t.Total > 0 || t.Input+t.Output > 0 {
						ui.Text(fmt.Sprintf("输入 %d   ·   输出 %d   ·   合计 %d", t.Input, t.Output, t.Total))
						if t.Cached+t.CacheWrite+t.Reasoning > 0 {
							ui.Text(fmt.Sprintf("其中：缓存读取 %d，写入 %d，推理 %d", t.Cached, t.CacheWrite, t.Reasoning)).Style(secondary)
						}
					}
					ui.Text(costLabel(t)).Style(sectionTitle)
					if t.MissingPrices > 0 {
						ui.Text(fmt.Sprintf("%d 次请求未返回可合并的费用或缺少单价。", t.MissingPrices)).Style(secondary)
					}
					if t.Estimates > 0 {
						ui.Text("估算基于输入、输出单价，实际收费以上游账单为准。").Style(secondary)
					} else if t.MissingPrices == 0 {
						ui.Text("费用来自上游响应，未标注币种时按 USD 展示。").Style(secondary)
					}
				})
			})
		})
	})
}
