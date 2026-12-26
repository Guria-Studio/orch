package project

import (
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
	m := ComputeMetrics(attempts, tasks)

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
	m := ComputeMetrics(attempts, nil)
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
	m := ComputeMetrics(attempts, tasks)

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
	if none := ComputeMetrics(attempts[4:5], nil).ByReviewer; none == nil || len(none) != 0 {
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
	}, []state.TaskRuntime{{ID: "T1", Status: model.StatusDone}, {ID: "T2", Status: model.StatusTodo}})

	got := m.Total
	if got.Attempts != 1 || got.Tasks != 1 || got.FirstAttempt != 1 || got.RetriesPerDone != 0 {
		t.Errorf("total = %+v, want one task done at its first attempt", got)
	}
}
