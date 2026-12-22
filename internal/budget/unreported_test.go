package budget

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

// A dispatch whose provider reported no usage at all (no counts, and no
// prompt or output to estimate them from) used to weigh config.yaml's
// typical_dispatch_tokens — a claude-sized guess, raised to 400,000 in new
// projects, charged to a gemini or opencode window. It now weighs what that
// provider's own dispatches have weighed, once there are enough of them.
func TestUnreportedDispatchWeighsTheProvidersMedian(t *testing.T) {
	rows := []state.Spend{}
	// Six measured gemini dispatches yesterday, outside the window: the
	// estimated-from-size rows count as measured, they have numbers.
	for _, ts := range []string{"01T08", "01T09", "01T10", "01T11", "01T12", "01T13"} {
		rows = append(rows, state.Spend{TS: "2026-09-" + ts + ":00:00Z", Backend: "gemini", TokensIn: 10_000, Estimated: true})
	}
	rows = append(rows,
		state.Spend{TS: "2026-09-02T11:00:00Z", Backend: "gemini", Estimated: true},
		state.Spend{TS: "2026-09-02T11:30:00Z", Backend: "gemini", Estimated: true},
	)
	cfg := &Config{
		Providers:             map[string]ProviderBudget{"gemini": {WindowHours: 5, TokenBudget: 1_000_000, ThresholdPct: 70}},
		TypicalDispatchTokens: 400_000,
	}
	g := gateAt(t, &fakeSpend{rows: map[string][]state.Spend{"gemini": rows}}, cfg, "2026-09-02T12:00:00Z")
	snap, err := g.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := snap["gemini"].TokensUsed; got != 20_000 {
		t.Errorf("tokens_used = %d, want 20,000: two unreported dispatches at gemini's 10k median", got)
	}
}

// With too little history the fallback is a fixed 200,000 (what
// typical_dispatch_tokens was), not the typical dispatch, which is now
// sized for claude.
func TestUnreportedFallbackIsNotTheTypicalDispatch(t *testing.T) {
	cfg := &Config{
		Providers:             map[string]ProviderBudget{"opencode": {WindowHours: 24, TokenBudget: 2_000_000, ThresholdPct: 70}},
		TypicalDispatchTokens: 400_000,
	}
	rows := map[string][]state.Spend{"opencode": {{TS: "2026-09-02T11:00:00Z", Backend: "opencode", Estimated: true}}}
	g := gateAt(t, &fakeSpend{rows: rows}, cfg, "2026-09-02T12:00:00Z")
	snap, err := g.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := snap["opencode"].TokensUsed; got != 200_000 {
		t.Errorf("tokens_used = %d, want 200,000", got)
	}
}

// A window with nothing unreported reads only the window: the history is
// fetched for the median only when a row needs it (rule 25).
func TestReportedWindowDoesNotReadTheHistory(t *testing.T) {
	sp := &fakeSpend{rows: map[string][]state.Spend{"claude": {spend("2026-09-02T11:00:00Z", 100, 0)}}}
	g := gateAt(t, sp, oneProvider(ProviderBudget{WindowHours: 5, TokenBudget: 1000, ThresholdPct: 60}), "2026-09-02T12:00:00Z")
	if _, err := g.CanDispatch(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	if len(sp.calls) != 1 {
		t.Errorf("spend reads = %d, want 1 (the window only)", len(sp.calls))
	}
}
