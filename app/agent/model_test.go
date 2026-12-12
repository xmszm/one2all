package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func TestProtocols(t *testing.T) {
	for _, tc := range []struct {
		p                                       Protocol
		path, header, auth, field, tool, answer string
	}{
		{Responses, "/v1/responses", "Authorization", "Bearer test-key", "input", `{"output":[{"type":"function_call","name":"inspect_device","arguments":"{\"device\":\"d1\",\"operation\":\"status\"}"}]}`, `{"output":[{"type":"message","content":[{"type":"output_text","text":"正常"}]}]}`},
		{Messages, "/v1/messages", "x-api-key", "test-key", "messages", `{"content":[{"type":"tool_use","name":"inspect_device","input":{"device":"d1","operation":"status"}}]}`, `{"content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"正常"}]}`},
		{Gemini, "/v1/models/model:generateContent", "x-goog-api-key", "test-key", "contents", `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"inspect_device","args":{"device":"d1","operation":"status"}}}]}}]}`, `{"candidates":[{"content":{"parts":[{"thought":true,"text":"hidden"},{"text":"正常"}]}}]}`},
		{Chat, "/v1/chat/completions", "Authorization", "Bearer test-key", "messages", `{"choices":[{"message":{"content":null,"tool_calls":[{"type":"function","function":{"name":"inspect_device","arguments":"{\"device\":\"d1\",\"operation\":\"status\"}"}}]}}]}`, `{"choices":[{"message":{"content":"正常"}}]}`},
	} {
		t.Run(string(tc.p), func(t *testing.T) {
			requests := 0
			queries := 0
			reports := 0
			client := Client{Config: Config{tc.p, "https://model.test/v1/", "model"}, Key: "test-key", Transport: transport(func(r *http.Request) (*http.Response, error) {
				requests++
				if r.Method != "POST" || r.URL.Path != tc.path || r.Header.Get(tc.header) != tc.auth || r.URL.RawQuery != "" {
					t.Fatalf("bad request: %s %s", r.Method, r.URL.Path)
				}
				raw, _ := io.ReadAll(r.Body)
				var body object
				if json.Unmarshal(raw, &body) != nil || body[tc.field] == nil || strings.Contains(string(raw), "test-key") {
					t.Fatal("invalid envelope")
				}
				if requests == 1 {
					if body["tools"] == nil || !strings.Contains(string(raw), "inspect_device") {
						t.Fatal("missing tool")
					}
					return reply(tc.tool), nil
				}
				if body["tools"] != nil || !strings.Contains(string(raw), "cpu=15%") {
					t.Fatal("missing observation or repeated tool")
				}
				return reply(tc.answer), nil
			})}
			got, err := Run(context.Background(), client, []Device{{"d1", "电脑", true}}, []Message{{"user", "查看状态"}}, func(ctx context.Context, a Action) (string, error) {
				queries++
				if a.Device != "d1" || a.Operation != "status" {
					t.Fatal(a)
				}
				return "cpu=15%", nil
			}, func(a Action, data string) { reports++ })
			if err != nil || got != "正常" || queries != 1 || requests != 2 || reports != 1 {
				t.Fatal(err, got, requests, queries, reports)
			}
		})
	}
}

func TestRejectUnsafe(t *testing.T) {
	for _, base := range []string{"http://remote.test", "https://name:pw@host.test", "https://host.test/?key=test", "https://host.test/#abc"} {
		if _, err := (Config{Chat, base, "m"}).Endpoint(); err == nil {
			t.Fatal(base)
		}
	}
	for _, args := range []string{`{"device":"d2","operation":"status"}`, `{"device":"d1","operation":"exec"}`, `{"device":"d1","operation":"sessions","command":"test"}`} {
		c := Client{Config: Config{Messages, Messages.DefaultBase(), "m"}, Key: "test-key", Transport: transport(func(*http.Request) (*http.Response, error) {
			return reply(`{"content":[{"type":"tool_use","name":"inspect_device","input":` + args + `}]}`), nil
		})}
		if _, err := c.Ask(context.Background(), "", []Message{{"user", "hello"}}, []string{"d1"}); err == nil {
			t.Fatal(args)
		}
	}
}

func TestRedirectAndErrors(t *testing.T) {
	c := Client{Config: Config{Chat, "https://model.test/v1/chat/completions", "model"}, Key: "test-key"}
	calls := 0
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatal(r.URL.Path)
		}
		resp := reply("test-key")
		resp.StatusCode = 307
		resp.Header = http.Header{"Location": []string{"https://other.test"}}
		return resp, nil
	})
	_, err := c.Ask(context.Background(), "", []Message{{"user", "test"}}, nil)
	if err == nil || strings.Contains(err.Error(), "test-key") || calls != 1 {
		t.Fatal(err, calls)
	}
}
