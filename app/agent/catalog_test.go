package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalHTTPListAndChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected auth")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			fmt.Fprint(w, `{"data":[{"id":"z"},{"id":"a","context_length":128000,"pricing":{"prompt":"0.000002","completion":"0.000008"}},{"id":"a"},{"id":""}]}`)
		case "POST /v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":120,"completion_tokens":25,"total_tokens":145,"cost":"0.0042"}}`)
		default:
			t.Errorf("unexpected URL %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := Client{Config: Config{Chat, srv.URL, ""}}
	models, err := c.ListModels(context.Background())
	if err != nil || len(models) != 2 {
		t.Fatal(models, err)
	}
	m := models[0]
	if m.ID != "a" || m.Context != 128000 || *m.InputPrice != 2 || *m.OutputPrice != 8 {
		t.Fatal(m)
	}
	var totals Totals
	c.OnUsage = func(u Usage) { totals = totals.Add(u, m) }
	c.Config.Model = m.ID
	res, err := c.Ask(context.Background(), "test", []Message{{"user", "test"}}, nil)
	if err != nil || res.Text != "ok" || totals.Total != 145 || totals.Cost != 0.0042 || totals.Estimates != 0 {
		t.Fatal(res, totals, err)
	}
}

func TestCatalogProtocols(t *testing.T) {
	for _, tc := range []struct {
		p                                 Protocol
		path, header, value, body, cursor string
	}{
		{Responses, "/v1/models", "Authorization", "Bearer dummy", `{"data":[{"id":"first","context_window":8000}]}`, ""},
		{Chat, "/v1/models", "Authorization", "Bearer dummy", `{"data":[{"id":"first","context_length":8000}]}`, ""},
		{Messages, "/v1/models", "x-api-key", "dummy", `{"data":[{"id":"first","max_input_tokens":8000}],"has_more":true,"last_id":"abc"}`, "after_id"},
		{Gemini, "/v1beta/models", "x-goog-api-key", "dummy", `{"models":[{"name":"models/first","inputTokenLimit":8000,"outputTokenLimit":2048},{"name":"models/embed","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"abc"}`, "pageToken"},
	} {
		t.Run(string(tc.p), func(t *testing.T) {
			calls := 0
			c := Client{Config: Config{tc.p, "https://model.test", ""}, Key: "dummy", Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Path != tc.path || r.Header.Get(tc.header) != tc.value || strings.Contains(r.URL.String(), "dummy") {
					t.Fatal(r.URL.Path)
				}
				if tc.p == Messages && r.Header.Get("anthropic-version") == "" {
					t.Fatal("version missing")
				}
				calls++
				if calls == 1 {
					return reply(tc.body), nil
				}
				if r.URL.Query().Get(tc.cursor) != "abc" {
					t.Fatal("bad cursor")
				}
				return reply(`{"data":[{"id":"second"}]}`), nil
			})}
			rows, err := c.ListModels(context.Background())
			if err != nil || len(rows) != calls || rows[0].Context != 8000 || rows[0].ID != "first" {
				t.Fatal(rows, err)
			}
			if tc.cursor != "" && calls != 2 {
				t.Fatal("missing page")
			}
			if tc.p == Gemini && rows[0].OutputLimit != 2048 {
				t.Fatal(rows[0])
			}
		})
	}
}

func TestLANAddresses(t *testing.T) {
	for _, addr := range []string{"http://localhost:8000/v1", "http://192.168.1.10:11434/v1/", "http://[::1]:8080", "http://ai.lan", "http://gateway.local", "http://100.80.1.40:3000"} {
		if _, err := (Config{Chat, addr, "test"}).Endpoint(); err != nil {
			t.Error(addr, err)
		}
	}
	for _, ip := range []string{"8.8.8.8:80", "169.254.169.254:80", "[::ffff:1.1.1.1]:80"} {
		if lanControl(context.Background(), "tcp", ip, nil) == nil {
			t.Error(ip)
		}
	}
	for _, addr := range []string{"http://example.com", "http://8.8.8.8:80", "http://192.168.0.1:80000", "http://admin@localhost", "http://localhost/?key=bad"} {
		if _, err := (Config{Chat, addr, "test"}).Endpoint(); err == nil {
			t.Error(addr)
		}
	}
}

func TestUsageProtocols(t *testing.T) {
	for _, tc := range []struct {
		p                 Protocol
		raw               string
		cached, reasoning int64
	}{
		{Chat, `{"usage":{"prompt_tokens":1000,"completion_tokens":100,"prompt_tokens_details":{"cached_tokens":200}}}`, 200, 0},
		{Responses, `{"usage":{"input_tokens":1000,"output_tokens":100,"output_tokens_details":{"reasoning_tokens":30}}}`, 0, 30},
		{Messages, `{"usage":{"input_tokens":700,"output_tokens":100,"cache_read_input_tokens":200,"cache_creation_input_tokens":100}}`, 200, 0},
		{Gemini, `{"usageMetadata":{"promptTokenCount":1000,"candidatesTokenCount":70,"thoughtsTokenCount":30,"totalTokenCount":1100,"cachedContentTokenCount":10}}`, 10, 30},
	} {
		u := parseUsage(tc.p, []byte(tc.raw))
		if u.Total != 1100 || u.Input != 1000 || u.Output != 100 || u.Cached != tc.cached || u.Reasoning != tc.reasoning {
			t.Fatal(tc.p, u)
		}
		in, out := 2., 10.
		m := ModelInfo{InputPrice: &in, OutputPrice: &out}
		totals := Totals{}.Add(u, m).Add(u, m)
		if totals.Total != 2200 || totals.Last.Input != 1000 || totals.Estimates != 2 || totals.Cost != 0.006 {
			t.Fatal(totals)
		}
	}
	missing := Totals{}.Add(parseUsage(Chat, []byte(`{}`)), ModelInfo{})
	if missing.MissingPrices != 1 || missing.MissingTokens != 1 {
		t.Fatal(missing)
	}
}

func TestBothRequestsCount(t *testing.T) {
	var totals Totals
	c := Client{Config: Config{Chat, "https://upstream.test/v1", "demo"}, Key: "test", OnUsage: func(u Usage) { totals = totals.Add(u, ModelInfo{}) }}
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if totals.Requests == 0 {
			return reply(`{"usage":{"prompt_tokens":100,"completion_tokens":20,"cost":"0.001"},"choices":[{"message":{"tool_calls":[{"function":{"name":"inspect_device","arguments":"{\"device\":\"d1\",\"operation\":\"connect\"}"}}]}}]}`), nil
		}
		return reply(`{"usage":{"prompt_tokens":220,"completion_tokens":14,"cost":"0.003"},"choices":[{"message":{"content":"ok"}}]}`), nil
	})
	_, err := Run(context.Background(), c, []Device{{ID: "d1"}}, []Message{{Role: "user", Text: "test"}}, func(context.Context, Action) (string, error) { return "connected", nil }, func(Action, string) {})
	if err != nil || totals.Requests != 2 || totals.Last.Input != 220 || totals.Total != 354 || totals.Cost != 0.004 {
		t.Fatal(err, totals)
	}
}
