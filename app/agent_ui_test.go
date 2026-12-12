package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"app/agent"
	"one2all/core/status"

	"github.com/egoist/mygo/ui"
)

type testModel func(context.Context, string, []agent.Message, []string) (agent.Result, error)

func (f testModel) Ask(ctx context.Context, system string, h []agent.Message, ids []string) (agent.Result, error) {
	return f(ctx, system, h, ids)
}

func agentScreen(t *testing.T) (*app, *ui.Tester) {
	a := newApp([]node{{Name: "书房", Host: "10.0.0.1", Port: 2222, HostKey: "PIN-A"}, {Name: "工作站", Host: "10.0.0.2", Port: 2222, HostKey: "PIN-B"}}, nil)
	a.ai.config.Set(agent.Config{Protocol: agent.Chat, BaseURL: "https://model.test/v1", Model: "demo"})
	a.ai.reset()
	tt := ui.NewTester(a.view, 390, 810)
	tt.SetInsets(24, 0, 20, 0)
	press(t, tt, "Agent")
	if a.tab.Peek() != agentTab {
		t.Fatal("未打开 Agent")
	}
	t.Cleanup(func() {
		a.ai.stop()
		for _, r := range a.rooms.Peek() {
			r.close()
		}
	})
	return a, tt
}

func TestAgentSwitchAndRead(t *testing.T) {
	a, tt := agentScreen(t)
	b := a.ai
	b.model = func(agent.Config) (agent.Model, error) {
		return testModel(func(ctx context.Context, sys string, h []agent.Message, ids []string) (agent.Result, error) {
			if strings.Contains(sys, "10.0.") || strings.Contains(sys, "PIN-") || strings.Contains(sys, "书房") || !strings.Contains(sys, "工作站") {
				return agent.Result{}, errors.New("目录包含未授权数据")
			}
			if len(ids) > 0 {
				return agent.Result{Action: &agent.Action{Device: ids[0], Operation: "status"}}, nil
			}
			return agent.Result{Text: "查询已完成"}, nil
		}), nil
	}
	b.query = func(_ context.Context, n node, op string) (string, error) {
		if n.HostKey != "PIN-B" || op != "status" {
			return "", errors.New("目标错误")
		}
		return "CPU 18%", nil
	}
	press(t, tt, "选择目标电脑")
	press(t, tt, "目标 工作站")
	press(t, tt, "输入任务")
	tt.Type("查看当前负载")
	press(t, tt, "发送")
	for until := time.Now().Add(3 * time.Second); b.busy.Peek() && time.Now().Before(until); {
		tt.Frame()
	}
	tt.Advance(time.Second)
	if b.busy.Peek() || !tt.HasText("查询已完成") || !tt.HasText("CPU 18%") || a.active.Peek() != nil {
		t.Fatal(b.issue.Peek(), tt.Texts())
	}
	press(t, tt, "打开终端")
	if r := a.active.Peek(); r == nil || r.device.Name != "工作站" {
		t.Fatal("手动接管目标不对")
	}
	press(t, tt, "返回列表")
	press(t, tt, "会话")
	press(t, tt, "AI 对话")
	press(t, tt, "查看当前负载")
	if a.tab.Peek() != agentTab || !tt.HasText("查询已完成") {
		t.Fatal(tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}

func TestAgentConfig(t *testing.T) {
	a, tt := screen(t)
	press(t, tt, "Agent")
	press(t, tt, "配置 AI 模型")
	press(t, tt, "保存模型")
	if !tt.HasText("请填写正确的模型 ID") || a.router.Path() != "/model" {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "OpenAI Responses")
	press(t, tt, string(agent.Gemini))
	if tt.Focus("接口地址") != nil || tt.TextInputState().Text != agent.Gemini.DefaultBase() {
		t.Fatal(tt.TextInputState().Text)
	}
	press(t, tt, "返回")
	press(t, tt, "设置")
	press(t, tt, "配置模型")
	if !tt.HasText("OpenAI Responses") {
		t.Fatal(tt.Texts())
	}
}

func TestAgentCancel(t *testing.T) {
	a, tt := agentScreen(t)
	done := make(chan struct{})
	a.ai.model = func(agent.Config) (agent.Model, error) {
		return testModel(func(ctx context.Context, _ string, _ []agent.Message, _ []string) (agent.Result, error) {
			<-ctx.Done()
			close(done)
			return agent.Result{Text: "错误的迟到消息"}, nil
		}), nil
	}
	press(t, tt, "哪些电脑在线？")
	press(t, tt, "发送")
	press(t, tt, "停止")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("未取消模型请求")
	}
	tt.Frame()
	if a.ai.busy.Peek() || tt.HasText("错误的迟到消息") {
		t.Fatal(tt.Texts())
	}
}

func TestAgentScopeAndSummary(t *testing.T) {
	a, _ := agentScreen(t)
	if ds, _ := a.agentTargets("removed"); len(ds) != 0 {
		t.Fatal("目标消失不应扩大范围")
	}
	for _, n := range []node{{HostKey: ""}, {HostKey: "pin"}} {
		if _, err := inspectComputer(context.Background(), n, "exec"); err == nil {
			t.Fatal("不应执行模型命令")
		}
	}
	s := summaryForModel(status.Status{Hostname: "hidden", Sessions: []status.Session{{Command: "private", Name: "main"}}}, "sessions")
	if strings.Contains(s, "hidden") || strings.Contains(s, "private") || !strings.Contains(s, "main") {
		t.Fatal(s)
	}
}

func TestAgentScopeChangeIsolatesConversation(t *testing.T) {
	a, tt := agentScreen(t)
	old := a.ai.current.Peek()
	old.add("user", "old")
	old.add("assistant", "private answer")
	old.draft.Set("next")
	tt.Frame()
	press(t, tt, "选择目标电脑")
	press(t, tt, "目标 工作站")
	cur := a.ai.current.Peek()
	if cur == old || len(cur.history()) != 0 || cur.draft.Peek() != "next" || cur.target.Peek() != "PIN-B" {
		t.Fatal("更改设备后没有隔离历史或丢失草稿")
	}
	ds, _ := a.agentTargets(cur.target.Peek())
	if len(ds) != 1 || ds[0].Name != "工作站" {
		t.Fatal(ds)
	}
}

func TestAgentSecretNamespace(t *testing.T) {
	cfg := agent.Config{Protocol: agent.Chat, BaseURL: "https://one.test/v1", Model: "one"}
	key := keyName(cfg)
	cfg.BaseURL = "https://two.test/v1"
	if keyName(cfg) == key {
		t.Fatal("不同主机不能复用凭据")
	}
	cfg.BaseURL = "https://one.test/v1"
	cfg.Protocol = agent.Messages
	if keyName(cfg) == key {
		t.Fatal("不同协议不能复用凭据")
	}
}

func TestModelPickerAndUsage(t *testing.T) {
	a, tt := screen(t)
	b := a.ai
	b.fetch = func(ctx context.Context, c agent.Client) ([]agent.ModelInfo, error) {
		if c.Config.Model != "" || c.Key != "fixture" || c.Config.Protocol != agent.Responses {
			return nil, errors.New("渠道错误")
		}
		return []agent.ModelInfo{{ID: "alpha", Context: 4096}, {ID: "beta", Context: 8192, OutputLimit: 1000}}, nil
	}
	press(t, tt, "Agent")
	press(t, tt, "配置 AI 模型")
	press(t, tt, "模型密钥")
	tt.Type("fixture")
	press(t, tt, "获取模型")
	for until := time.Now().Add(2 * time.Second); !tt.HasText("选用 beta") && time.Now().Before(until); {
		tt.Frame()
	}
	tt.Advance(time.Second)
	press(t, tt, "搜索模型")
	tt.Type("BET")
	if tt.HasText("选用 alpha") {
		t.Fatal("搜索未过滤")
	}
	press(t, tt, "选用 beta")
	for label, want := range map[string]string{"模型名称": "beta", "上下文窗口": "8192"} {
		if tt.Focus(label) != nil || tt.TextInputState().Text != want {
			t.Fatal(label, tt.TextInputState().Text)
		}
	}
	press(t, tt, "返回")
	c := b.current.Peek()
	c.info.Context = 8192
	cost := 0.03
	c.usage.Set(agent.Totals{}.Add(agent.Usage{HasInput: true, HasOutput: true, HasTotal: true, Input: 4096, Output: 10, Total: 4106, Cost: &cost, Currency: "USD"}, c.info))
	tt.Frame()
	press(t, tt, "用量与费用")
	if !tt.HasText("50.0%") || !tt.HasText("0.030000") {
		t.Fatal(tt.Texts())
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatal(tt.OwnedWrites(), tt.Untracked())
	}
}

func TestHistoryBudgetKeepsLatestAndCompleteTurns(t *testing.T) {
	c := newChat(agent.Config{})
	c.info.Context = 8192
	for range 10 {
		c.add("user", "q")
		c.add("assistant", "a")
	}
	c.add("user", "latest")
	if len(c.history()) != 21 {
		t.Fatal("published context still limited to 13")
	}
	c.info.Context = 50
	h := c.history()
	if len(h) != 3 || h[0].Role != "user" || h[2].Text != "latest" {
		t.Fatal(h)
	}
	c.info.Context = 1
	if len(c.history()) != 1 {
		t.Fatal("split turn")
	}
}
