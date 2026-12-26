package project

import (
	"maps"

	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/state"
)

// PriceAttempt adds to an event what it cost by the table, as the metrics
// count it. An attempt's outcome gets priced_usd, or unpriced for one neither
// a bill nor the table can price. A verify event gets priced_usd for its
// reviews and unpriced_reviews, how many have no price. Any other event, and
// one of an older version, which has no tokens, comes back as it was.
func PriceAttempt(e Event, prices pricing.Table) Event {
	if reviews, ok := e.Extra["review_spend"].([]any); ok {
		sum, priced, without := 0.0, 0, 0
		for _, r := range reviews {
			fields, _ := r.(map[string]any)
			if row := spendOf(fields); unpriced(row, prices) {
				without++
			} else {
				priced++
				sum += prices.ResolveCost(row.CostUSD, row.Model, row.Tokens())
			}
		}
		e.Extra = maps.Clone(e.Extra)
		if priced > 0 {
			e.Extra["priced_usd"] = sum
		}
		if without > 0 {
			e.Extra["unpriced_reviews"] = without
		}
		return e
	}
	if _, ok := e.Extra["tokens_in"]; !ok {
		return e
	}
	row := spendOf(e.Extra)
	e.Extra = maps.Clone(e.Extra)
	if unpriced(row, prices) {
		e.Extra["unpriced"] = true
	} else {
		e.Extra["priced_usd"] = prices.ResolveCost(row.CostUSD, row.Model, row.Tokens())
	}
	return e
}

// spendOf is the spend row an event's fields carry, as read back from the
// database.
func spendOf(fields map[string]any) state.Spend {
	count := func(key string) int {
		v, _ := fields[key].(float64)
		return int(v)
	}
	model, _ := fields["cli_model"].(string)
	billed, _ := fields["cost_usd"].(float64)
	return state.Spend{
		Model: model, CostUSD: billed,
		TokensIn: count("tokens_in"), TokensOut: count("tokens_out"),
		CacheReadTokens: count("cache_read_tokens"), CacheCreationTokens: count("cache_creation_tokens"),
		ReasoningTokens: count("reasoning_tokens"),
	}
}
