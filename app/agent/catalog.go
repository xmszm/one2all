package agent

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Prices normalized to USD per million tokens. Nil means not published;
// zero is an explicit free rate, not a fallback.
type ModelInfo struct {
	ID                      string
	Context                 int64
	OutputLimit             int64
	InputPrice, OutputPrice *float64
}

func number(v json.RawMessage) *float64 {
	if len(v) == 0 {
		return nil
	}
	n, err := strconv.ParseFloat(strings.Trim(string(v), `"`), 64)
	if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	return &n
}

func tokens(m map[string]json.RawMessage, keys ...string) int64 {
	for _, k := range keys {
		if v := number(m[k]); v != nil && *v <= 1e12 && math.Trunc(*v) == *v {
			return int64(*v)
		}
	}
	return 0
}

func field(m map[string]json.RawMessage, k string) string {
	var s string
	_ = json.Unmarshal(m[k], &s)
	return s
}

func perMillion(v json.RawMessage) *float64 {
	if f := number(v); f != nil && *f < 1e6 {
		*f *= 1e6
		return f
	}
	return nil
}

func info(p Protocol, row map[string]json.RawMessage) ModelInfo {
	id := field(row, "id")
	if id == "" {
		id = field(row, "name")
	}
	if p == Gemini {
		id = strings.TrimPrefix(id, "models/")
		var methods []string
		_ = json.Unmarshal(row["supportedGenerationMethods"], &methods)
		if len(methods) > 0 && !slices.Contains(methods, "generateContent") {
			return ModelInfo{}
		}
	}
	m := ModelInfo{ID: id, Context: tokens(row, "context_length", "context_window", "max_input_tokens", "inputTokenLimit", "max_context_length", "max_context_tokens"), OutputLimit: tokens(row, "max_output_tokens", "outputTokenLimit")}
	var pricing map[string]json.RawMessage
	if json.Unmarshal(row["pricing"], &pricing) == nil {
		if currency := field(pricing, "currency"); currency == "" || strings.EqualFold(currency, "USD") {
			m.InputPrice = perMillion(pricing["prompt"])
			m.OutputPrice = perMillion(pricing["completion"])
			if m.InputPrice == nil {
				m.InputPrice = number(pricing["input_per_million"])
			}
			if m.OutputPrice == nil {
				m.OutputPrice = number(pricing["output_per_million"])
			}
		}
	}
	return m
}

// ListModels follows provider cursors only on the configured endpoint.
func (c Client) ListModels(parent context.Context) ([]ModelInfo, error) {
	root, err := c.Config.Root()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	cursor := ""
	seen := map[string]bool{}
	var list []ModelInfo
	for page := 0; page < 32; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/models", nil)
		if err != nil {
			return nil, errors.New("模型列表地址无效")
		}
		q := url.Values{}
		if c.Config.Protocol == Gemini {
			q.Set("pageSize", "100")
			if cursor != "" {
				q.Set("pageToken", cursor)
			}
		} else if c.Config.Protocol == Messages {
			q.Set("limit", "100")
			if cursor != "" {
				q.Set("after_id", cursor)
			}
		}
		req.URL.RawQuery = q.Encode()
		if err := c.authenticate(req); err != nil {
			return nil, err
		}
		b, err := c.send(req, 8<<20)
		if err != nil {
			return nil, err
		}
		var data struct {
			Data, Models  []map[string]json.RawMessage
			HasMore       bool   `json:"has_more"`
			LastID        string `json:"last_id"`
			NextPageToken string `json:"nextPageToken"`
		}
		if json.Unmarshal(b, &data) != nil {
			return nil, errors.New("模型列表格式不匹配，请检查渠道协议")
		}
		rows := data.Data
		if len(rows) == 0 {
			rows = data.Models
		}
		for _, row := range rows {
			m := info(c.Config.Protocol, row)
			cfg := c.Config
			cfg.Model = m.ID
			if _, err := cfg.Endpoint(); err != nil || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			list = append(list, m)
		}
		next := ""
		if c.Config.Protocol == Gemini {
			next = data.NextPageToken
		} else if c.Config.Protocol == Messages && data.HasMore {
			next = data.LastID
		}
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	if len(list) == 0 {
		return nil, errors.New("渠道没有返回可用模型，可手动填写模型 ID")
	}
	slices.SortFunc(list, func(a, b ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return list, nil
}
