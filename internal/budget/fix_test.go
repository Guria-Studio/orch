package budget

import (
	"context"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// The packaged presets were sized for a dispatch that no longer exists:
// claude at 800,000 tokens per 5h paused at 60% = 480,000, while this repo's
// own claude dispatches weigh 320k at the median and 388k on average (304
// recorded, 23% above 480k alone) — about one task per five hours. Every
// preset now gates claude and codex on the plan's own quota, both of which
// report it, and keeps a token window big enough for many dispatches as the
// fallback until the first report arrives.
func TestShippedPresetsGateOnThePlanAndFitRealDispatches(t *testing.T) {
	const typical = 400_000 // the packaged typical_dispatch_tokens
	want := map[string]struct {
		claudeThreshold float64
		claudeBudget    int
	}{
		"conservative": {85, 5_000_000},
		"aggressive":   {95, 10_000_000},
		"shared":       {60, 5_000_000},
	}
	budgets := map[string]int{}
	for preset, w := range want {
		cfg, err := LoadConfig(shippedBudgetsYAML, preset)
		if err != nil || cfg == nil {
			t.Fatalf("LoadConfig(%q) = %v, %v", preset, cfg, err)
		}
		for _, p := range []string{"claude", "codex"} {
			if got := cfg.Providers[p].Source; got != SourceProvider {
				t.Errorf("%s/%s source = %q, want provider", preset, p, got)
			}
		}
		claude := cfg.Providers["claude"]
		if claude.ThresholdPct != w.claudeThreshold || claude.TokenBudget != w.claudeBudget {
			t.Errorf("%s/claude = %v%% of %d, want %v%% of %d",
				preset, claude.ThresholdPct, claude.TokenBudget, w.claudeThreshold, w.claudeBudget)
		}
		for name, pb := range cfg.Providers {
			if pb.Cap() < 2*typical {
				t.Errorf("%s/%s pauses at %v, less than two %d-token dispatches", preset, name, pb.Cap(), typical)
			}
		}
		budgets[preset] = cfg.Providers["opencode"].TokenBudget
	}
	// codex's own rollout names its primary window: `window_minutes: 300`
	// (providers/testdata/codex/0.154.0/sessions, every capture). The token
	// fallback rolls over the same 5 hours, not the 3 the presets once said.
	for _, preset := range []string{"conservative", "aggressive", "shared"} {
		cfg, _ := LoadConfig(shippedBudgetsYAML, preset)
		if got := cfg.Providers["codex"].WindowHours; got != 5 {
			t.Errorf("%s/codex window_hours = %v, want 5 (codex reports window_minutes 300)", preset, got)
		}
	}
	// The presets differ in what they allow, not only where they pause.
	if budgets["aggressive"] <= budgets["conservative"] {
		t.Errorf("opencode token_budget: aggressive %d, conservative %d; want aggressive larger",
			budgets["aggressive"], budgets["conservative"])
	}
}

// A capped decision names what to change, not only that something is over:
// the exact `orch budget set` and the file it edits.
func TestCappedDecisionCarriesTheFix(t *testing.T) {
	ctx := context.Background()
	at := "2026-09-12T12:00:00Z"
	rows := func(backend string) map[string][]state.Spend {
		return map[string][]state.Spend{backend: {{TS: "2026-09-12T10:00:00Z", Backend: backend, TokensIn: 4_300_000}}}
	}

	t.Run("a provider that reports its quota is offered both", func(t *testing.T) {
		cfg := oneProvider(ProviderBudget{WindowHours: 5, TokenBudget: 5_000_000, ThresholdPct: 85})
		cfg.Path = "/p/.orchestrator/budgets.yaml"
		cfg.UnreportedDispatchTokens = 400_000
		d, err := gateAt(t, &fakeSpend{rows: rows("claude")}, cfg, at).CanDispatch(ctx, "claude")
		if err != nil || d.OK {
			t.Fatalf("decision = %+v, %v; want capped", d, err)
		}
		// (4,300,000 used + 2 × 400,000) / 85% = 6,000,000; doubling 5M is more.
		want := "`orch budget set claude --tokens 10000000`, or `orch budget set claude --source provider` " +
			"to pause on the plan's own quota instead, or edit /p/.orchestrator/budgets.yaml"
		if d.Fix != want {
			t.Errorf("Fix =\n %q\nwant\n %q", d.Fix, want)
		}
		if d.WindowHours != 5 {
			t.Errorf("WindowHours = %v, want 5", d.WindowHours)
		}
	})

	t.Run("one that does not is offered the tokens", func(t *testing.T) {
		cfg := &Config{Providers: map[string]ProviderBudget{"opencode": {WindowHours: 24, TokenBudget: 2_000_000, ThresholdPct: 70}}}
		d, err := gateAt(t, &fakeSpend{rows: rows("opencode")}, cfg, at).CanDispatch(ctx, "opencode")
		if err != nil || d.OK {
			t.Fatalf("decision = %+v, %v; want capped", d, err)
		}
		// Already over twice the budget: what fits the window plus nothing else.
		if want := "`orch budget set opencode --tokens 7000000`"; d.Fix != want {
			t.Errorf("Fix = %q, want %q", d.Fix, want)
		}
	})

	t.Run("the plan's own quota offers the threshold", func(t *testing.T) {
		q := &fakeQuota{reports: map[string]state.ProviderQuota{"codex": codexReport(t, 0.93, 2*time.Hour)}}
		cfg := codexBudget("provider")
		cfg.Path = "budgets.yaml"
		d, err := gateAt(t, spendAndQuota{&fakeSpend{}, q}, cfg, quotaNow).CanDispatch(ctx, "codex")
		if err != nil || d.OK {
			t.Fatalf("decision = %+v, %v; want capped", d, err)
		}
		if want := "`orch budget set codex --threshold 98`, or edit budgets.yaml"; d.Fix != want {
			t.Errorf("Fix = %q, want %q", d.Fix, want)
		}
	})

	t.Run("an exhausted plan has nothing to change", func(t *testing.T) {
		q := &fakeQuota{reports: map[string]state.ProviderQuota{"codex": codexReport(t, 1, 2*time.Hour)}}
		d, err := gateAt(t, spendAndQuota{&fakeSpend{}, q}, codexBudget("provider"), quotaNow).CanDispatch(ctx, "codex")
		if err != nil || d.OK {
			t.Fatalf("decision = %+v, %v; want capped", d, err)
		}
		if d.Fix != "" {
			t.Errorf("Fix = %q, want none: the plan is out whatever budgets.yaml says", d.Fix)
		}
	})
}

// The line `orch run` prints once per capped provider: spent against the cap,
// the window, when it frees in the operator's clock, and the fix.
func TestNotice(t *testing.T) {
	now := mustParse(t, "2026-09-12T12:06:00Z")
	d := Decision{
		Reason:      "claude over threshold: 4,300,000 tokens used, cap 4,250,000 (85% of 5,000,000)",
		ResetAt:     mustParse(t, "2026-09-12T14:20:00Z"),
		WindowHours: 5,
		Fix:         "`orch budget set claude --tokens 10000000`, or edit budgets.yaml",
	}
	want := "note: budget — claude over threshold: 4,300,000 tokens used, cap 4,250,000 (85% of 5,000,000) in its 5h window; " +
		"claude's ready tasks wait until about 14:20 (in 2h 14m). " +
		"To dispatch sooner: `orch budget set claude --tokens 10000000`, or edit budgets.yaml."
	if got := Notice("claude", d, now); got != want {
		t.Errorf("Notice =\n %q\nwant\n %q", got, want)
	}

	// A weekly window resets on another day; a plan that is out has no fix.
	d = Decision{
		Reason:  "claude over threshold: the provider reports seven_day 100% used, pause at 85% (account quota, seen 2026-09-12T11:00:00Z)",
		ResetAt: mustParse(t, "2026-09-15T09:00:00Z"),
	}
	want = "note: budget — claude over threshold: the provider reports seven_day 100% used, pause at 85% (account quota, seen 2026-09-12T11:00:00Z); " +
		"claude's ready tasks wait until about Tue Sep 15 09:00 (in 68h 54m). " +
		"Nothing in budgets.yaml changes that: the plan itself is out until then."
	if got := Notice("claude", d, now); got != want {
		t.Errorf("Notice =\n %q\nwant\n %q", got, want)
	}
}

// The doctor's check compares what the gate compares — the cap, not the
// budget — against two typical dispatches: claude's old 800k at 60% passed
// the budget comparison with a 300k dispatch (800k >= 600k) while pausing at
// 480k, after one.
func TestUndersizedComparesTheCap(t *testing.T) {
	cfg := &Config{Providers: map[string]ProviderBudget{
		"claude": {WindowHours: 5, TokenBudget: 800_000, ThresholdPct: 60},
		"codex":  {WindowHours: 3, TokenBudget: 1_000_000, ThresholdPct: 85, Source: SourceProvider},
	}}
	got := UndersizedWindows(cfg, 300_000, map[string]DispatchSize{"codex": {Median: 33_000, N: 44}})
	if len(got) != 1 || got[0].Provider != "claude" {
		t.Fatalf("UndersizedWindows = %+v, want claude alone (codex's recorded 33k fits)", got)
	}
	u := got[0]
	if u.Typical != 300_000 || u.Measured != 0 || u.Suggest != 1_000_000 {
		t.Errorf("claude = %+v, want typical 300k from config and a suggested 1,000,000 (600k / 60%%)", u)
	}

	// The recorded median wins over the configured guess.
	got = UndersizedWindows(cfg, 100_000, map[string]DispatchSize{"claude": {Median: 320_000, N: 304}})
	if len(got) != 1 || got[0].Typical != 320_000 || got[0].Measured != 304 {
		t.Errorf("UndersizedWindows = %+v, want claude judged by its 320k median of 304", got)
	}
	// Too few recorded to trust: the configured figure decides.
	if got = UndersizedWindows(cfg, 100_000, map[string]DispatchSize{"claude": {Median: 320_000, N: 2}}); len(got) != 0 {
		t.Errorf("UndersizedWindows = %+v, want nothing: two dispatches are not a median", got)
	}
}

func TestMedianDispatch(t *testing.T) {
	rows := []state.Spend{
		{TokensIn: 100, TokensOut: 0},
		{TokensIn: 0, TokensOut: 0, Estimated: true},            // nothing reported: not a size
		{TokensIn: 1_000, TokensOut: 0, CacheReadTokens: 1_000}, // weighs 100
		{TokensIn: 300, TokensOut: 0},
	}
	if got := MedianDispatch(rows); got != (DispatchSize{Median: 100, N: 3}) {
		t.Errorf("MedianDispatch = %+v, want median 100 of 3", got)
	}
	if got := MedianDispatch(nil); got != (DispatchSize{}) {
		t.Errorf("MedianDispatch(nil) = %+v, want zero", got)
	}
}

func TestSuggestTokens(t *testing.T) {
	for _, tc := range []struct {
		pb      ProviderBudget
		needCap float64
		want    int
	}{
		{ProviderBudget{TokenBudget: 800_000, ThresholdPct: 60}, 600_000, 1_000_000},
		{ProviderBudget{TokenBudget: 100_000, ThresholdPct: 50}, 10_000, 100_000},
		{ProviderBudget{TokenBudget: 5_000_000, ThresholdPct: 85}, 5_100_000, 6_000_000},
		{ProviderBudget{TokenBudget: 2_000_000, ThresholdPct: 70}, 4_860_000, 7_000_000},
	} {
		if got := SuggestTokens(tc.pb, tc.needCap); got != tc.want {
			t.Errorf("SuggestTokens(%+v, %v) = %d, want %d", tc.pb, tc.needCap, got, tc.want)
		}
	}
}

func TestReportsQuota(t *testing.T) {
	for p, want := range map[string]bool{"claude": true, "codex": true, "opencode": false, "gemini": false} {
		if got := ReportsQuota(p); got != want {
			t.Errorf("ReportsQuota(%q) = %v, want %v", p, got, want)
		}
	}
}
