// Package agent handles model protocols. No model response has access to SSH
// credentials, a shell, or an arbitrary network address.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
)

type Protocol string

const (
	Responses Protocol = "OpenAI Responses"
	Messages  Protocol = "Anthropic Messages"
	Gemini    Protocol = "Gemini"
	Chat      Protocol = "OpenAI 兼容 (Chat Completions)"
)

var Protocols = []string{string(Responses), string(Messages), string(Gemini), string(Chat)}

func (p Protocol) DefaultBase() string {
	switch p {
	case Responses:
		return "https://api.openai.com/v1"
	case Messages:
		return "https://api.anthropic.com/v1"
	case Gemini:
		return "https://generativelanguage.googleapis.com/v1beta"
	}
	return ""
}

type Config struct {
	Protocol       Protocol
	BaseURL, Model string
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@+-]{0,199}$`)

func (cfg Config) Endpoint() (string, error) {
	b, err := cfg.Root()
	if err != nil {
		return "", err
	}
	if !modelID.MatchString(cfg.Model) || strings.Contains(cfg.Model, "..") {
		return "", errors.New("请填写正确的模型 ID")
	}
	var path string
	switch cfg.Protocol {
	case Responses:
		path = "/responses"
	case Chat:
		path = "/chat/completions"
	case Messages:
		path = "/messages"
	case Gemini:
		model := strings.TrimPrefix(cfg.Model, "models/")
		if model == "" || strings.ContainsAny(model, "/:") {
			return "", errors.New("请填写 Gemini 模型 ID")
		}
		path = "/models/" + model + ":generateContent"
	default:
		return "", errors.New("未知模型协议")
	}
	return b + path, nil
}

type Message struct {
	Role string
	Text string
}
type Client struct {
	Config    Config
	Key       string
	Transport http.RoundTripper
	OnUsage   func(Usage)
}
type object = map[string]any

const toolName = "inspect_device"

type Action struct {
	Device    string `json:"device"`
	Operation string `json:"operation"`
}
type Result struct {
	Text   string
	Action *Action
}

// The only available action is a fixed, read-only device query. The phone
// validates the arguments again even if the provider supports JSON schema.
func toolSchema(ids []string) object {
	return object{
		"name":        toolName,
		"description": "Query a paired computer: connect checks SSH, status reads resource usage, sessions lists terminal sessions.",
		"parameters": object{
			"type": "object",
			"properties": object{
				"device":    object{"type": "string", "enum": ids},
				"operation": object{"type": "string", "enum": []string{"connect", "status", "sessions"}},
			},
			"required": []string{"device", "operation"},
		},
	}
}

func (c Client) request(ctx context.Context, system string, history []Message, ids []string) (*http.Request, error) {
	endpoint, err := c.Config.Endpoint()
	if err != nil {
		return nil, err
	}
	p := c.Config.Protocol
	var turns []object
	for _, m := range history {
		if m.Role != "user" && m.Role != "assistant" {
			return nil, errors.New("无效的对话记录")
		}
		role := m.Role
		if p == Gemini {
			if role == "assistant" {
				role = "model"
			}
			turns = append(turns, object{"role": role, "parts": []object{{"text": m.Text}}})
		} else {
			turns = append(turns, object{"role": role, "content": m.Text})
		}
	}
	body := object{"model": c.Config.Model}
	fn := toolSchema(ids)
	switch p {
	case Chat:
		body["messages"] = append([]object{{"role": "system", "content": system}}, turns...)
		if len(ids) > 0 {
			body["tools"] = []object{{"type": "function", "function": fn}}
		}
	case Responses:
		body["instructions"], body["input"], body["store"] = system, turns, false
		if len(ids) > 0 {
			fn["type"] = "function"
			fn["strict"] = false
			body["tools"] = []object{fn}
		}
	case Messages:
		body["system"], body["messages"], body["max_tokens"] = system, turns, 2048
		if len(ids) > 0 {
			fn["input_schema"] = fn["parameters"]
			delete(fn, "parameters")
			body["tools"] = []object{fn}
		}
	case Gemini:
		body = object{"systemInstruction": object{"parts": []object{{"text": system}}}, "contents": turns}
		if len(ids) > 0 {
			body["tools"] = []object{{"functionDeclarations": []object{fn}}}
		}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("模型地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	if err := c.authenticate(req); err != nil {
		return nil, err
	}
	return req, nil
}

func (c Client) Ask(ctx context.Context, system string, history []Message, ids []string) (Result, error) {
	req, err := c.request(ctx, system, history, ids)
	if err != nil {
		return Result{}, err
	}
	b, err := c.send(req, 2<<20)
	if err != nil {
		return Result{}, err
	}
	if c.OnUsage != nil {
		c.OnUsage(parseUsage(c.Config.Protocol, b))
	}
	result, err := decode(c.Config.Protocol, b)
	if err != nil {
		return Result{}, err
	}
	if result.Action != nil && !valid(*result.Action, ids) {
		return Result{}, errors.New("已拒绝不在本次授权范围内的请求")
	}
	return result, nil
}

// Decode only the final answer and explicit function calls. Do not treat
// free-form assistant text (including code blocks) as instructions.
func decode(p Protocol, b []byte) (Result, error) {
	type call struct {
		Name, Arguments string
		Args            json.RawMessage
	}
	type part struct {
		Type, Text, Name string
		Input            json.RawMessage
		Thought          bool
		FunctionCall     *call
	}
	var data struct {
		Output []struct {
			Type, Name, Arguments string
			Content               []part
		}
		Content []part
		Choices []struct {
			Message struct {
				Content string
				Calls   []struct{ Function call } `json:"tool_calls"`
			}
		}
		Candidates []struct{ Content struct{ Parts []part } }
	}
	var out Result
	bad := errors.New("模型返回格式不匹配，请检查协议或模型的工具调用能力")
	if json.Unmarshal(b, &data) != nil {
		return out, bad
	}
	var parts []part
	switch p {
	case Responses:
		for _, o := range data.Output {
			switch o.Type {
			case "message":
				parts = append(parts, o.Content...)
			case "function_call":
				parts = append(parts, part{Name: o.Name, Input: json.RawMessage(o.Arguments), Type: "tool_use"})
			}
		}
	case Chat:
		if len(data.Choices) == 0 {
			return out, bad
		}
		m := data.Choices[0].Message
		out.Text = m.Content
		for _, tc := range m.Calls {
			parts = append(parts, part{Type: "tool_use", Name: tc.Function.Name, Input: json.RawMessage(tc.Function.Arguments)})
		}
	case Messages:
		parts = data.Content
	case Gemini:
		if len(data.Candidates) > 0 {
			parts = data.Candidates[0].Content.Parts
		}
	}
	for _, v := range parts {
		if v.Thought {
			continue
		}
		if v.FunctionCall != nil {
			v.Type = "tool_use"
			v.Name = v.FunctionCall.Name
			v.Input = v.FunctionCall.Args
		}
		switch v.Type {
		case "text", "output_text", "":
			out.Text += v.Text
		case "tool_use":
			if out.Action != nil || v.Name != toolName {
				return Result{}, errors.New("仅允许每次查询一台已配对电脑")
			}
			var a Action
			d := json.NewDecoder(bytes.NewReader(v.Input))
			d.DisallowUnknownFields()
			if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF {
				return Result{}, bad
			}
			out.Action = &a
		}
	}
	out.Text = strings.TrimSpace(out.Text)
	if out.Text == "" && out.Action == nil {
		return Result{}, bad
	}
	return out, nil
}
