package agent

import (
	"encoding/json"
	"strings"
)

// Usage is per HTTP completion, not per visible assistant message. Tool queries
// can cause a second completion; the context gauge uses only the latest input.
type Usage struct {
	Input, Output, Total, Cached, CacheWrite, Reasoning int64
	HasInput, HasOutput, HasTotal                       bool
	Cost                                                *float64
	Currency                                            string
}

func parseUsage(p Protocol, b []byte) Usage {
	var envelope struct {
		Usage, UsageMetadata map[string]json.RawMessage
		Cost                 json.RawMessage
		Currency             string
	}
	if json.Unmarshal(b, &envelope) != nil {
		return Usage{}
	}
	raw := envelope.Usage
	in, out, total := "input_tokens", "output_tokens", "total_tokens"
	switch p {
	case Chat:
		in, out = "prompt_tokens", "completion_tokens"
	case Gemini:
		raw = envelope.UsageMetadata
		in, out, total = "promptTokenCount", "candidatesTokenCount", "totalTokenCount"
	}
	u := Usage{Input: tokens(raw, in), Output: tokens(raw, out), Total: tokens(raw, total), Cached: tokens(raw, "cache_read_input_tokens", "cachedContentTokenCount", "prompt_cache_hit_tokens"), CacheWrite: tokens(raw, "cache_creation_input_tokens"), Reasoning: tokens(raw, "thoughtsTokenCount")}
	u.HasInput = number(raw[in]) != nil
	u.HasOutput = number(raw[out]) != nil
	u.HasTotal = number(raw[total]) != nil
	if p == Messages {
		u.Input += u.Cached + u.CacheWrite
	}
	if p == Gemini {
		u.Output += u.Reasoning
	}
	for _, k := range []string{"prompt_tokens_details", "input_tokens_details", "completion_tokens_details", "output_tokens_details"} {
		var details map[string]json.RawMessage
		if json.Unmarshal(raw[k], &details) == nil {
			u.Cached = max(u.Cached, tokens(details, "cached_tokens"))
			u.Reasoning = max(u.Reasoning, tokens(details, "reasoning_tokens"))
		}
	}
	if p == Gemini && u.HasTotal && u.HasInput && u.Total >= u.Input && !u.HasOutput {
		u.Output = u.Total - u.Input
		u.HasOutput = true
	}
	if !u.HasTotal && u.HasInput && u.HasOutput {
		u.Total = u.Input + u.Output
		u.HasTotal = true
	}
	u.Cost = number(raw["cost"])
	if u.Cost == nil {
		u.Cost = number(raw["total_cost"])
	}
	if u.Cost == nil {
		u.Cost = number(envelope.Cost)
	}
	u.Currency = strings.ToUpper(field(raw, "currency"))
	if u.Currency == "" {
		u.Currency = strings.ToUpper(envelope.Currency)
	}
	if u.Currency == "" {
		u.Currency = "USD"
	}
	return u
}

type Totals struct {
	Last                                                Usage
	Requests, MissingTokens, MissingPrices, Estimates   int
	Input, Output, Total, Cached, CacheWrite, Reasoning int64
	Cost                                                float64
	Currency                                            string
}

func (t Totals) Add(u Usage, model ModelInfo) Totals {
	t.Requests++
	t.Last = u
	if !u.HasTotal || !u.HasInput || !u.HasOutput {
		t.MissingTokens++
	}
	t.Input += u.Input
	t.Output += u.Output
	t.Total += u.Total
	t.Cached += u.Cached
	t.CacheWrite += u.CacheWrite
	t.Reasoning += u.Reasoning
	price, currency := u.Cost, u.Currency
	if price == nil && u.HasInput && u.HasOutput && model.InputPrice != nil && model.OutputPrice != nil {
		inRate, outRate := *model.InputPrice, *model.OutputPrice
		cost := (float64(u.Input)*inRate + float64(u.Output)*outRate) / 1e6
		price = &cost
		currency = "USD"
	}
	if price == nil || t.Currency != "" && t.Currency != currency {
		t.MissingPrices++
		return t
	}
	if u.Cost == nil {
		t.Estimates++
	}
	t.Currency = currency
	t.Cost += *price
	return t
}
