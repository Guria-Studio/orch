package project

import (
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/router"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// TestComputeMetrics (#538): the agents' quality figures from the attempts
// table, in total and by route and tier.
func TestComputeMetrics(t *testing.T) {
	leak := state.AttemptFinding{Severity: "blocking", File: "a.go", Title: "leak"}
	style := state.AttemptFinding{Severity: "minor", File: "b.go", Title: "naming"}
	attempts := []state.Attempt{
		// T1: done on its first attempt, verify passed, CI green.
		{TaskID: "T1", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", CI: "success", CostUSD: 1},
		// T2: sent back by the review (leak + naming), the retry fixed the
		// leak, not the naming; then CI failed and a CI retry made it.
		{TaskID: "T2", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "fail", Review: "blocks", Findings: []state.AttemptFinding{leak, style}, CostUSD: 2},
		{TaskID: "T2", Attempt: 2, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", Review: "pass", Findings: []state.AttemptFinding{style}, CI: "failure", CostUSD: 2},
		{TaskID: "T2", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", CI: "success", CostUSD: 1},
		// T3: a cheap route that failed and is not done.
		{TaskID: "T3", Attempt: 1, Backend: "codex", Model: "mini", Tier: "cheap", Result: "fail", FailureClass: "transient", CostUSD: 0.5},
	}
	tasks := []state.TaskRuntime{
		{ID: "T1", Status: model.StatusDone},
		{ID: "T2", Status: model.StatusDone},
		{ID: "T3", Status: model.StatusTodo},
		{ID: "T4", Status: model.StatusDone}, // done before attempts were kept: no data
	}
	m := ComputeMetrics(attempts, tasks, MetricsSources{})

	tot := m.Total
	if tot.Attempts != 5 || tot.Tasks != 3 || tot.DoneTasks != 2 || tot.FirstAttempt != 1 {
		t.Fatalf("total counts = %+v", tot)
	}
	if tot.FirstAttemptRate != 0.5 || tot.RetriesPerDone != 1 || tot.CostPerDone != 3 {
		t.Errorf("total rates = first %.2f retries %.2f cost %.2f, want 0.5 1 3", tot.FirstAttemptRate, tot.RetriesPerDone, tot.CostPerDone)
	}
	if tot.Verified != 4 || tot.SentBack != 1 || tot.SendBackRate != 0.25 {
		t.Errorf("verify = %d verified, %d sent back, rate %.2f; want 4 1 0.25", tot.Verified, tot.SentBack, tot.SendBackRate)
	}
	// leak fixed by attempt 2; naming carried into attempt 2 (ignored), and
	// attempt 2's naming shipped (ignored again).
	if tot.FindingsFixed != 1 || tot.FindingsIgnored != 2 {
		t.Errorf("findings fixed %d ignored %d, want 1 2", tot.FindingsFixed, tot.FindingsIgnored)
	}
	if tot.CIAfterVerify != 3 || tot.CIFailedAfterVerify != 1 {
		t.Errorf("CI after verify = %d, failed %d; want 3 1", tot.CIAfterVerify, tot.CIFailedAfterVerify)
	}

	if len(m.ByRoute) != 2 || m.ByRoute[0].Key != "claude/sonnet" || m.ByRoute[1].Key != "codex/mini" {
		t.Fatalf("routes = %+v", m.ByRoute)
	}
	if r := m.ByRoute[1]; r.Attempts != 1 || r.Tasks != 1 || r.DoneTasks != 0 || r.CostPerDone != 0 {
		t.Errorf("codex/mini = %+v", r)
	}
	if len(m.ByTier) != 2 || m.ByTier[0].Key != "cheap" || m.ByTier[1].Key != "standard" || m.ByTier[1].DoneTasks != 2 {
		t.Errorf("tiers = %+v", m.ByTier)
	}
}

// TestComputeMetricsCountsModelMismatches (#580): an attempt whose CLI ran
// another model, effort or tier than its route counts in its route's row;
// one that reported nothing does not.
func TestComputeMetricsCountsModelMismatches(t *testing.T) {
	attempts := []state.Attempt{
		{TaskID: "T1", Attempt: 1, Backend: "codex", Model: "gpt-6-luna", Result: "success", EffectiveModel: "gpt-6-astra"},
		{TaskID: "T2", Attempt: 1, Backend: "codex", Model: "gpt-6-luna", ServiceTier: "flex", Result: "success", EffectiveModel: "gpt-6-luna", EffectiveServiceTier: "default"},
		{TaskID: "T3", Attempt: 1, Backend: "codex", Model: "gpt-6-luna", Result: "success", EffectiveModel: "gpt-6-luna"},
		{TaskID: "T4", Attempt: 1, Backend: "claude", Model: "sonnet", Result: "success"},
	}
	m := ComputeMetrics(attempts, nil, MetricsSources{})
	if m.Total.ModelMismatches != 2 {
		t.Errorf("total mismatches = %d, want 2", m.Total.ModelMismatches)
	}
	for _, r := range m.ByRoute {
		want := map[string]int{"codex/gpt-6-luna": 2, "claude/sonnet": 0}[r.Key]
		if r.ModelMismatches != want {
			t.Errorf("%s mismatches = %d, want %d", r.Key, r.ModelMismatches, want)
		}
	}
}

// TestComputeMetricsByReviewer: each completed review counts under the
// provider that gave it — how often it sends work back, what became of its
// findings, and how CI went on what it approved. An attempt nobody reviewed,
// or whose review was unavailable, is in no reviewer's row, and the figures
// that describe the agent that wrote the work stay at zero.
func TestComputeMetricsByReviewer(t *testing.T) {
	leak := state.AttemptFinding{Severity: "blocking", File: "a.go", Title: "leak"}
	style := state.AttemptFinding{Severity: "minor", File: "b.go", Title: "naming"}
	attempts := []state.Attempt{
		// T1: codex blocks (leak + naming); gemini then approves with the
		// naming still there, and CI fails on what gemini approved.
		{TaskID: "T1", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "fail", Review: "blocks", Reviewer: "codex", Findings: []state.AttemptFinding{leak, style}, CostUSD: 2},
		{TaskID: "T1", Attempt: 2, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", Review: "pass", Reviewer: "gemini", Findings: []state.AttemptFinding{style}, CI: "failure", CostUSD: 2, EffectiveModel: "opus"},
		// The CI retry had no review: no reviewer's row.
		{TaskID: "T1", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", CI: "success", CostUSD: 1},
		// T2: codex approves, CI green.
		{TaskID: "T2", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", Review: "pass", Reviewer: "codex", CI: "success", CostUSD: 1},
		// T3: the checks failed before any review; T4: the review was unavailable.
		{TaskID: "T3", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "fail"},
		{TaskID: "T4", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", Review: "unavailable", Reviewer: "gemini", CI: "failure"},
	}
	tasks := []state.TaskRuntime{{ID: "T1", Status: model.StatusDone}, {ID: "T2", Status: model.StatusDone}}
	m := ComputeMetrics(attempts, tasks, MetricsSources{})

	if len(m.ByReviewer) != 2 || m.ByReviewer[0].Key != "codex" || m.ByReviewer[1].Key != "gemini" {
		t.Fatalf("reviewers = %+v", m.ByReviewer)
	}
	codex, gemini := m.ByReviewer[0], m.ByReviewer[1]
	if codex.Attempts != 2 || codex.Verified != 2 || codex.SentBack != 1 || codex.SendBackRate != 0.5 {
		t.Errorf("codex reviews = %+v, want 2 reviewed, 1 sent back", codex)
	}
	if codex.FindingsFixed != 1 || codex.FindingsIgnored != 1 || codex.CIAfterVerify != 1 || codex.CIFailedAfterVerify != 0 {
		t.Errorf("codex findings and CI = %+v, want 1 fixed, 1 ignored, CI 0 of 1", codex)
	}
	if gemini.Attempts != 1 || gemini.SentBack != 0 || gemini.FindingsFixed != 0 || gemini.FindingsIgnored != 1 ||
		gemini.CIAfterVerify != 1 || gemini.CIFailedAfterVerify != 1 || gemini.CIFailRate != 1 {
		t.Errorf("gemini = %+v, want 1 reviewed, 1 ignored, CI 1 of 1 failed", gemini)
	}
	// The task figures and the model mismatches are the writing agent's.
	for _, r := range m.ByReviewer {
		if r.Tasks != 0 || r.DoneTasks != 0 || r.FirstAttempt != 0 || r.RetriesPerDone != 0 || r.CostPerDone != 0 || r.ModelMismatches != 0 {
			t.Errorf("%s carries figures that are not a reviewer's: %+v", r.Key, r)
		}
	}
	if none := ComputeMetrics(attempts[4:5], nil, MetricsSources{}).ByReviewer; none == nil || len(none) != 0 {
		t.Errorf("with no review, by_reviewer = %#v, want an empty list", none)
	}
}

// A model server's failure (F29) is not the model's: the attempt counts in no
// figure of its route.
func TestComputeMetricsLeavesOutAServersFailures(t *testing.T) {
	row := func(task, result, class string) state.Attempt {
		return state.Attempt{TaskID: task, Attempt: 1, Backend: "pi", Model: "local", Tier: "cheap", Result: result, FailureClass: class}
	}
	m := ComputeMetrics([]state.Attempt{
		row("T1", "fail", "server_down"), row("T1", "success", ""),
		row("T2", "fail", "server_down"),
	}, []state.TaskRuntime{{ID: "T1", Status: model.StatusDone}, {ID: "T2", Status: model.StatusTodo}}, MetricsSources{})

	got := m.Total
	if got.Attempts != 1 || got.Tasks != 1 || got.FirstAttempt != 1 || got.RetriesPerDone != 0 {
		t.Errorf("total = %+v, want one task done at its first attempt", got)
	}
}

// F31: does a route pay off. Its tasks are those whose first attempt ran on
// it, and everything spent on them is its cost, wherever it ran.
// TestComputeMetricsSaysWhatAFinishedTaskOfARouteCost (F31): cost comes from
// the spend rows, priced as `orch status` prices them, and hand-overs from the
// escalate events.
func TestComputeMetricsSaysWhatAFinishedTaskOfARouteCost(t *testing.T) {
	prices := pricedAt(t, "models:\n  open: {input: 0, output: 0}\n  sonnet: {input: 2, output: 0}\n")
	on := func(task, backend, model, result string, seconds float64) state.Attempt {
		return state.Attempt{TaskID: task, Backend: backend, Model: model, Result: result, DurationS: seconds}
	}
	paid := func(task, model string, cost float64, tokensIn int) state.Spend {
		return state.Spend{TaskID: task, Model: model, CostUSD: cost, TokensIn: tokensIn}
	}
	attempts := []state.Attempt{
		// T1: finished on the open model.
		on("T1", "pi", "open", "success", 10),
		// T2: handed over, finished on the other route.
		on("T2", "pi", "open", "fail", 20),
		on("T2", "claude", "sonnet", "success", 30),
		// T3: blocked, and its cost still counts.
		on("T3", "pi", "open", "fail", 40),
		// T4: planned on sonnet, which finishes nothing.
		on("T4", "claude", "sonnet", "fail", 50),
		on("T4", "claude", "sonnet", "timeout", 60),
		// A server's failure is left out, as everywhere, its spend row too.
		{TaskID: "T1", Backend: "pi", Model: "open", Result: "fail", FailureClass: "server_down", DurationS: 1000},
	}
	src := MetricsSources{
		Prices: prices,
		Spend: []state.Spend{
			paid("T1", "open", 1, 0),
			{TaskID: "T1", Backend: "pi", Model: "open", CostUSD: 100, DurationS: 1000},
			paid("T2", "open", 2, 0),
			// No bill: priced from the table.
			paid("T2", "sonnet", 0, 1_000_000),
			// Priced at 0 on purpose, with and without tokens.
			paid("T3", "open", 0, 500),
			paid("T3", "open", 0, 0),
			paid("T4", "sonnet", 5, 0),
			// Neither a record nor the table: no price for the model, or no tokens.
			paid("T4", "nobody-knows", 0, 100),
			paid("T4", "sonnet", 0, 0),
		},
		Routes: router.Router{
			"qwen":       {Backend: model.BackendPi, CLIModel: "open", Tier: "cheap"},
			"qwen-spare": {Backend: model.BackendPi, CLIModel: "open", Tier: "cheap"},
		},
		Events: []state.Event{
			// Between two keys of one CLI and model: still a hand-over.
			handed("T1", "qwen", "qwen-spare", "failed"),
			handed("T2", "qwen", "sonnet", "verify"),
			handed("T2", "qwen", "sonnet", "verify"),
			// Written before F29: no cause, so not counted.
			handed("T3", "qwen", "sonnet", ""),
			// A route the router no longer has is listed under its key.
			handed("T4", "gone", "sonnet", "attempt"),
		},
	}
	tasks := []state.TaskRuntime{
		{ID: "T1", Status: model.StatusDone},
		{ID: "T2", Status: model.StatusDone},
		{ID: "T3", Status: model.StatusBlocked},
		{ID: "T4", Status: model.StatusTodo},
	}
	m := ComputeMetrics(attempts, tasks, src)

	type figures struct {
		handed                   int
		cost, estimated, seconds float64
		unpriced, done           int
	}
	of := func(r MetricsRow) figures {
		return figures{r.HandedOver, r.CostPerFinished, r.EstimatedPerFinished, r.AgentSPerFinished, r.UnpricedAttempts, r.DoneTasks}
	}
	rows := map[string]MetricsRow{}
	for _, r := range m.ByRoute {
		rows[r.Key] = r
	}
	// pi/open: T1's 1, T2's 2+2 estimated, T3's 0, over two finished tasks.
	if got, want := of(rows["pi/open"]), (figures{2, 2.5, 1, 50, 0, 2}); got != want {
		t.Errorf("pi/open = %+v, want %+v", got, want)
	}
	if got := rows["claude/sonnet"]; got.HandedOver != 0 || got.CostPerFinished != 0 || got.UnpricedAttempts != 2 {
		t.Errorf("claude/sonnet = %+v, want nothing handed over, no cost per finished, 2 unpriced", got)
	}
	if got := rows["gone"]; got.HandedOver != 1 || got.Tasks != 0 {
		t.Errorf("gone = %+v, want the one hand-over", got)
	}
	if got := m.Total; got.HandedOver != 3 || got.UnpricedAttempts != 2 {
		t.Errorf("total = %+v, want 3 handed over and 2 unpriced", got)
	}
}

func handed(task, from, to, cause string) state.Event {
	extra := map[string]any{"from_route": from, "to_route": to}
	if cause != "" {
		extra["cause"] = cause
	}
	return state.Event{EventType: "escalate", TaskID: task, Extra: extra}
}

func pricedAt(t *testing.T, yaml string) pricing.Table {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pricing.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return pricing.Load(dir)
}
