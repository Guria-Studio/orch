package project

import (
	"maps"

	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/state"
)

// PriceAttempt adds to an attempt's outcome event what it cost by the table,
// as the metrics count it: priced_usd, or unpriced for one neither a bill nor
// the table can price. Any other event, and an outcome of an older version,
// which has no tokens, comes back as it was.
func PriceAttempt(e Event, prices pricing.Table) Event {
	if _, ok := e.Extra["tokens_in"]; !ok {
		return e
	}
	count := func(key string) int {
		v, _ := e.Extra[key].(float64) // as read back from the database
		return int(v)
	}
	model, _ := e.Extra["cli_model"].(string)
	billed, _ := e.Extra["cost_usd"].(float64)
	row := state.Spend{
		Model: model, CostUSD: billed,
		TokensIn: count("tokens_in"), TokensOut: count("tokens_out"),
		CacheReadTokens: count("cache_read_tokens"), CacheCreationTokens: count("cache_creation_tokens"),
		ReasoningTokens: count("reasoning_tokens"),
	}
	e.Extra = maps.Clone(e.Extra)
	if unpriced(row, prices) {
		e.Extra["unpriced"] = true
	} else {
		e.Extra["priced_usd"] = prices.ResolveCost(row.CostUSD, row.Model, row.Tokens())
	}
	return e
}
