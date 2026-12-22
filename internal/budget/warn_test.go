package budget

import (
	"testing"
)

// UndersizedWindows replaced Python's warn_undersized_presets, which compared
// token_budget with two typical dispatches; the comparison is now the cap
// (TestUndersizedComparesTheCap). These keep the rest of what it promised.

// The boundary: a cap of exactly two dispatches holds them.
func TestUndersizedWindowsAtTheBoundary(t *testing.T) {
	exactly := &Config{Providers: map[string]ProviderBudget{
		"a": {WindowHours: 5, TokenBudget: 500_000, ThresholdPct: 80},
	}}
	if got := UndersizedWindows(exactly, 200_000, nil); len(got) != 0 {
		t.Errorf("a 400k cap holds two 200k dispatches, got %+v", got)
	}
	justUnder := &Config{Providers: map[string]ProviderBudget{
		"b": {WindowHours: 5, TokenBudget: 499_999, ThresholdPct: 80},
	}}
	if got := UndersizedWindows(justUnder, 200_000, nil); len(got) != 1 || got[0].Suggest != 500_000 {
		t.Errorf("one token under must warn and suggest 500,000, got %+v", got)
	}
}

// Nothing to compare against means nothing to say: an estimate of zero is
// what a config without `typical_dispatch_tokens` produces, and inventing a
// default would warn about a number the operator never set.
func TestUndersizedWindowsStaysQuiet(t *testing.T) {
	cfg := &Config{Providers: map[string]ProviderBudget{
		"codex": {WindowHours: 3, TokenBudget: 1, ThresholdPct: 60},
	}}
	for _, tc := range []struct {
		name    string
		cfg     *Config
		typical int
	}{
		{"nil config", nil, 200_000},
		{"no providers", &Config{}, 200_000},
		{"zero estimate", cfg, 0},
		{"negative estimate", cfg, -1},
	} {
		if got := UndersizedWindows(tc.cfg, tc.typical, nil); len(got) != 0 {
			t.Errorf("%s: got %+v, want nothing", tc.name, got)
		}
	}
}

// Sorted, not map order: two runs of the same binary on the same config must
// say the same things in the same order.
func TestUndersizedWindowsIsOrdered(t *testing.T) {
	cfg := &Config{Providers: map[string]ProviderBudget{
		"opencode": {TokenBudget: 1, ThresholdPct: 50},
		"agy":      {TokenBudget: 1, ThresholdPct: 50},
		"codex":    {TokenBudget: 1, ThresholdPct: 50},
		"claude":   {TokenBudget: 1, ThresholdPct: 50},
	}}
	for i := 0; i < 20; i++ {
		got := UndersizedWindows(cfg, 100, nil)
		if len(got) != 4 {
			t.Fatalf("expected four, got %+v", got)
		}
		for j, name := range []string{"agy", "claude", "codex", "opencode"} {
			if got[j].Provider != name {
				t.Fatalf("run %d: entry %d is %q, want %q", i, j, got[j].Provider, name)
			}
		}
	}
}

// The packaged presets against the packaged estimate: the shipped defaults
// must not warn about themselves. A preset tuned lower, or the estimate
// raised, starts warning every operator, and this says so first.
func TestShippedPresetsDoNotWarn(t *testing.T) {
	for _, preset := range []string{"conservative", "aggressive", "shared"} {
		cfg, err := LoadConfig(shippedBudgetsYAML, preset)
		if err != nil {
			t.Fatalf("LoadConfig(%q): %v", preset, err)
		}
		// LoadConfig answers a missing file with (nil, nil), and a nil config
		// warns about nothing — without this a moved file would make the
		// test pass over no presets at all.
		if cfg == nil {
			t.Fatalf("LoadConfig(%q) found no budgets file at %s", preset, shippedBudgetsYAML)
		}
		if got := UndersizedWindows(cfg, 400_000, nil); len(got) != 0 {
			t.Errorf("the shipped %q preset warns about itself: %+v", preset, got)
		}
	}
}
