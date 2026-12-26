package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/pricing"
)

func TestPriceAttemptReviews(t *testing.T) {
	row := func(model string, cost float64) any {
		return map[string]any{"cli_model": model, "cost_usd": cost, "tokens_in": 100.0}
	}
	e := Event{EventType: "verify_passed", Extra: map[string]any{"review_spend": []any{
		row("haiku", 0.25), row("haiku", 0.5), row("an-invented-model", 0),
	}}}
	got := PriceAttempt(e, pricing.Load("")).Extra
	if got["priced_usd"] != 0.75 || got["unpriced_reviews"] != 1 {
		t.Errorf("reviews = %v", got)
	}
}

func TestPriceAttempt(t *testing.T) {
	prices := pricing.Load("")
	outcome := func(model string, cost float64, in float64) Event {
		return Event{EventType: "fail", Extra: map[string]any{"cli_model": model, "cost_usd": cost, "tokens_in": in}}
	}
	if got := PriceAttempt(outcome("haiku", 0.25, 10), prices).Extra["priced_usd"]; got != 0.25 {
		t.Errorf("a billed attempt = %v, want its bill", got)
	}
	got := PriceAttempt(outcome("haiku", 0, 1_000_000), prices).Extra
	if usd, _ := got["priced_usd"].(float64); usd <= 0 || got["unpriced"] != nil {
		t.Errorf("tokens with a price = %v, want the table's figure", got)
	}
	got = PriceAttempt(outcome("an-invented-model", 0, 100), prices).Extra
	if got["unpriced"] != true || got["priced_usd"] != nil {
		t.Errorf("tokens and no price = %v, want unpriced", got)
	}
	// A model priced at 0 on purpose is priced, at 0.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pricing.yaml"), []byte("models:\n  local-model:\n    input: 0\n    output: 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = PriceAttempt(outcome("local-model", 0, 100), pricing.Load(dir)).Extra
	if got["priced_usd"] != 0.0 || got["unpriced"] != nil {
		t.Errorf("a free model = %v, want priced at 0", got)
	}
	// A row of an older version has no tokens: nothing to say about it.
	old := Event{EventType: "success", Extra: map[string]any{"cost_usd": 0.0}}
	if got := PriceAttempt(old, prices).Extra; got["priced_usd"] != nil || got["unpriced"] != nil {
		t.Errorf("an older row = %v, want it left alone", got)
	}
	in := outcome("an-invented-model", 0, 100)
	PriceAttempt(in, prices)
	if _, changed := in.Extra["unpriced"]; changed {
		t.Error("the given event was changed")
	}
}
