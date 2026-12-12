package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"app/agent"
	"one2all/core/status"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"
)

type chatLine struct {
	ID         int
	Kind, Text string
}
type chat struct {
	lines  *ui.Signal[[]chatLine]
	draft  *ui.Signal[string]
	target *ui.Signal[string]
	last   *ui.Signal[string]
	cfg    agent.Config
	info   agent.ModelInfo
	usage  *ui.Signal[agent.Totals]
}

func newChat(cfg agent.Config) *chat {
	return &chat{usage: ui.NewSignal(agent.Totals{}), lines: ui.NewSignalFunc([]chatLine(nil), slices.Equal), draft: ui.NewSignal(""), target: ui.NewSignal(""), last: ui.NewSignal(""), cfg: cfg}
}

func (c *chat) add(kind, text string) {
	lines := slices.Clone(c.lines.Peek())
	c.lines.Set(append(lines, chatLine{len(lines) + 1, kind, text}))
}

func (c *chat) history() []agent.Message {
	var h []agent.Message
	for _, l := range c.lines.Peek() {
		if l.Kind != "user" && l.Kind != "assistant" {
			continue
		}
		if len(h) > 0 && h[len(h)-1].Role == l.Kind {
			h = h[:len(h)-1]
		}
		h = append(h, agent.Message{Role: l.Kind, Text: l.Text})
	}
	// Unknown windows keep the conservative legacy bound. With a published
	// limit, keep complete turns using a conservative UTF-8 byte budget, leaving
	// space for system instructions, tools and the answer. Never cut the new input.
	if c.info.Context == 0 {
		if len(h) > 13 {
			h = h[len(h)-13:]
		}
	} else if len(h) > 0 {
		budget := min(c.info.Context*3/4, int64(512<<10)) - int64(len(h[len(h)-1].Text))
		start := len(h) - 1
		for start >= 2 {
			size := int64(len(h[start-2].Text) + len(h[start-1].Text) + 24)
			if budget < size {
				break
			}
			budget -= size
			start -= 2
		}
		h = h[start:]
	}
	return h
}

type assistant struct {
	config                         *ui.Signal[agent.Config]
	info                           agent.ModelInfo
	fetch                          func(context.Context, agent.Client) ([]agent.ModelInfo, error)
	current                        *ui.Signal[*chat]
	chats                          *ui.Signal[[]*chat]
	busy, picking, history, forget *ui.Signal[bool]
	issue                          *ui.Signal[string]
	cancel                         context.CancelFunc
	gen                            int
	model                          func(agent.Config) (agent.Model, error)
	query                          func(context.Context, node, string) (string, error)
}

func newAssistant() *assistant {
	return &assistant{
		fetch: func(ctx context.Context, client agent.Client) ([]agent.ModelInfo, error) {
			return client.ListModels(ctx)
		},
		config: ui.NewSignal(agent.Config{}), current: ui.NewSignal(newChat(agent.Config{})),
		chats: ui.NewSignalFunc([]*chat(nil), slices.Equal), busy: ui.NewSignal(false),
		picking: ui.NewSignal(false), history: ui.NewSignal(false), forget: ui.NewSignal(false),
		issue: ui.NewSignal(""), model: loadModel, query: inspectComputer,
	}
}

// Bind credentials to the selected provider and endpoint. Changing the host
// must never forward a previously saved key.
func keyName(cfg agent.Config) string {
	return fmt.Sprintf("agent-%x", sha256.Sum256([]byte(string(cfg.Protocol)+"\x00"+cfg.BaseURL)))
}

func loadModel(cfg agent.Config) (agent.Model, error) {
	b, err := mygo.Secrets.Get(keyName(cfg))
	if errors.Is(err, mygo.ErrSecretNotFound) && cfg.Local() {
		return agent.Client{Config: cfg}, nil
	}
	if err != nil || len(b) == 0 {
		return nil, errors.New("无法读取 API Key，请在模型设置里重新保存")
	}
	return agent.Client{Config: cfg, Key: string(b)}, nil
}

func (b *assistant) stop() {
	b.gen++
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	if b.busy.Peek() {
		b.busy.Set(false)
		b.issue.Set("已停止")
	}
}

func (b *assistant) selectChat(c *chat) {
	b.stop()
	b.current.Set(c)
	b.issue.Set("")
	b.history.Set(false)
}

func (b *assistant) reset() {
	c := newChat(b.config.Peek())
	c.info = b.info
	b.selectChat(c)
}

func (b *assistant) load() {
	var cfg agent.Config
	if preferences.Get("agentModel", &cfg) {
		if _, err := cfg.Endpoint(); err == nil {
			b.config.Set(cfg)
			preferences.Get(infoName(cfg), &b.info)
			b.reset()
		}
	}
}

func infoName(cfg agent.Config) string { return keyName(cfg) + "/" + cfg.Model }

func credentials(cfg agent.Config, key string, reuse bool) (agent.Client, error) {
	key = strings.TrimSpace(key)
	if key == "" && reuse {
		raw, err := mygo.Secrets.Get(keyName(cfg))
		if err == nil {
			key = string(raw)
		} else if !errors.Is(err, mygo.ErrSecretNotFound) {
			return agent.Client{}, errors.New("无法读取已保存的密钥")
		}
	}
	if key == "" && !cfg.Local() {
		return agent.Client{}, errors.New("请为这个地址填写 API Key")
	}
	return agent.Client{Config: cfg, Key: key}, nil
}

func (b *assistant) save(cfg agent.Config, key string, info agent.ModelInfo) error {
	if _, err := cfg.Endpoint(); err != nil {
		return err
	}
	old := b.config.Peek()
	key = strings.TrimSpace(key)
	if strings.ContainsAny(key, "\r\n") {
		return errors.New("API Key 不能包含换行")
	}
	if key == "" {
		if !cfg.Local() && keyName(old) != keyName(cfg) {
			return errors.New("请为这个地址填写 API Key")
		}
		if keyName(old) == keyName(cfg) {
			if _, err := loadModel(cfg); err != nil {
				return err
			}
		} else if cfg.Local() {
			if err := mygo.Secrets.Delete(keyName(cfg)); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
				return errors.New("清除旧密钥失败")
			}
		}
	} else if err := mygo.Secrets.Set(keyName(cfg), []byte(key)); err != nil {
		return errors.New("系统无法保存密钥，请检查安全存储")
	}
	if err := preferences.Set(infoName(cfg), info); err != nil {
		return errors.New("保存模型参数失败")
	}
	if err := preferences.Set("agentModel", cfg); err != nil {
		return errors.New("保存模型配置失败")
	}
	b.info = info
	if old != cfg {
		b.config.Set(cfg)
		previous := b.current.Peek()
		b.reset()
		if old.Model == "" || keyName(old) == keyName(cfg) {
			b.current.Peek().draft.Set(previous.draft.Peek())
			b.current.Peek().target.Set(previous.target.Peek())
		}
		if old.Model != "" && keyName(old) != keyName(cfg) {
			_ = mygo.Secrets.Delete(keyName(old))
		}
	} else if c := b.current.Peek(); c.cfg == cfg {
		c.info = info
	}
	return nil
}

func (b *assistant) clearConfig() {
	b.stop()
	cfg := b.config.Peek()
	if err := mygo.Secrets.Delete(keyName(cfg)); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		ui.Current().Toast("未能清除密钥")
		return
	}
	if err := preferences.Delete("agentModel"); err != nil {
		ui.Current().Toast("未能清除模型配置")
		return
	}
	b.info = agent.ModelInfo{}
	b.config.Set(agent.Config{})
	b.reset()
}

func (a *app) agentTargets(target string) ([]agent.Device, map[string]node) {
	devices := []agent.Device{}
	lookup := map[string]node{}
	for _, n := range a.nodes.Peek() {
		if n.HostKey == "" || target != "" && target != n.id() {
			continue
		}
		m := a.monitors[n.id()]
		if m == nil {
			continue
		}
		id := fmt.Sprintf("d%d", len(devices)+1)
		lookup[id] = n
		name := n.Name
		if name == n.Host || name == n.addr() {
			name = fmt.Sprintf("电脑 %d", len(devices)+1)
		}
		devices = append(devices, agent.Device{ID: id, Name: name, Online: m.online.Peek()})
	}
	return devices, lookup
}

func (a *app) agentSend() {
	b := a.ai
	c := b.current.Peek()
	cfg := b.config.Peek()
	prompt := strings.TrimSpace(c.draft.Peek())
	if b.busy.Peek() || prompt == "" {
		return
	}
	if cfg.Model == "" {
		a.router.Push("/model")
		return
	}
	if cfg != c.cfg {
		b.issue.Set("模型配置已变更，请新建对话")
		return
	}
	devices, lookup := a.agentTargets(c.target.Peek())
	if len(devices) == 0 {
		b.issue.Set("请先选择已配对的电脑")
		return
	}
	first := len(c.lines.Peek()) == 0
	c.add("user", prompt)
	if first {
		b.chats.Set(append([]*chat{c}, b.chats.Peek()...))
	}
	c.last.Set("")
	c.draft.Set("")
	b.issue.Set("")
	b.busy.Set(true)
	b.gen++
	g := b.gen
	history := c.history()
	info := c.info
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	b.cancel = cancel
	post := func(fn func()) {
		a.ctx.Post(func() {
			if g == b.gen && b.current.Peek() == c {
				fn()
			}
		})
	}
	go func() {
		defer cancel()
		model, err := b.model(cfg)
		if client, ok := model.(agent.Client); ok {
			client.OnUsage = func(u agent.Usage) { a.ctx.Post(func() { c.usage.Set(c.usage.Peek().Add(u, info)) }) }
			model = client
		}
		var result string
		if err == nil {
			result, err = agent.Run(ctx, model, devices, history, func(ctx context.Context, action agent.Action) (string, error) {
				n, ok := lookup[action.Device]
				if !ok || n.HostKey == "" {
					return "", errors.New("设备未配对")
				}
				if err := ctx.Err(); err != nil {
					return "", err
				}
				return b.query(ctx, n, action.Operation)
			}, func(action agent.Action, data string) {
				n := lookup[action.Device]
				post(func() { c.last.Set(n.id()); c.add("tool", n.Name+" · "+data) })
			})
		}
		post(func() {
			b.cancel = nil
			b.busy.Set(false)
			if err != nil {
				msg := err.Error()
				if errors.Is(err, context.DeadlineExceeded) {
					msg = "请求超时，请稍后重试"
				}
				b.issue.Set(msg)
				if c.draft.Peek() == "" {
					c.draft.Set(prompt)
				}
				return
			}
			c.add("assistant", result)
		})
	}()
}

// Only use the node's built-in read-only operation, never an AI-provided
// command or terminal stream. The host key must match the paired computer.
func inspectComputer(parent context.Context, n node, op string) (string, error) {
	if n.HostKey == "" || op != "connect" && op != "status" && op != "sessions" {
		return "", errors.New("设备或操作未授权")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	signer, err := clientSigner()
	if err != nil {
		return "", errors.New("无法读取配对密钥")
	}
	cl, _, err := dial(ctx, n, "", signer)
	if err != nil {
		return "", errors.New("无法连接 " + n.Name + "，请检查在线状态和配对")
	}
	defer cl.Close()
	stop := context.AfterFunc(ctx, func() { cl.Close() })
	defer stop()
	if op == "connect" {
		return "SSH 连接验证成功，可手动进入终端", nil
	}
	sess, err := cl.NewSession()
	if err != nil {
		return "", errors.New("无法打开只读查询")
	}
	defer sess.Close()
	out, err := sess.StdoutPipe()
	if err != nil {
		return "", errors.New("无法读取监控数据")
	}
	if err = sess.Start("one2all status"); err != nil {
		return "", errors.New("电脑未接受状态查询")
	}
	var st status.Status
	raw, err := io.ReadAll(io.LimitReader(out, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, &st) != nil || sess.Wait() != nil {
		return "", errors.New("未能读取电脑状态")
	}
	return summaryForModel(st, op), nil
}

func summaryForModel(st status.Status, op string) string {
	if op == "sessions" {
		var names []string
		for _, x := range st.Sessions {
			if validSession(x.Name) && len(names) < 24 {
				names = append(names, x.Name)
			}
		}
		if len(st.Sessions) == 0 {
			return "没有终端会话"
		}
		return fmt.Sprintf("共 %d 个会话：%s", len(st.Sessions), strings.Join(names, "、"))
	}
	text := fmt.Sprintf("CPU %.1f%%，内存 %s / %s，运行 %s", st.CPUPercent, fmtBytes(float64(st.MemUsed)), fmtBytes(float64(st.MemTotal)), fmtUptime(st.UptimeSec))
	for i, d := range st.Disks {
		if i >= 8 {
			break
		}
		if d.Total < d.Used {
			continue
		}
		text += fmt.Sprintf("，磁盘 %d 可用 %s / %s", i+1, fmtBytes(float64(d.Total-d.Used)), fmtBytes(float64(d.Total)))
	}
	return text
}
