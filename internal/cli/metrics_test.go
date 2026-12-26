package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Guria-Studio/orch/internal/pricing"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// TestMetricsReadsTheAttempts (#538): `orch metrics` prints the agents'
// quality figures from the attempts table, by route and tier, and --json
// gives the same as one object.
func TestMetricsReadsTheAttempts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	paths, cfg, err := loadProjectConfig(&projectFlags{root: dir})
	if err != nil {
		t.Fatal(err)
	}
	// A project with no attempt yet says so instead of a table of zeroes.
	if out, err := runOrch(t, "", "--project-root", dir, "metrics"); err != nil || !strings.Contains(out, "No attempts recorded yet") {
		t.Errorf("metrics on a fresh project = %v\n%s", err, out)
	}

	ctx := context.Background()
	backend, closeDB, err := openBackend(ctx, paths, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []state.Attempt{
		{RunID: "r1", TaskID: "X-1", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "fail", CostUSD: 1},
		{RunID: "r1", TaskID: "X-1", Attempt: 2, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", CostUSD: 1},
	} {
		if err := backend.RecordAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	_ = closeDB()

	out, err := runOrch(t, "", "--project-root", dir, "metrics")
	if err != nil {
		t.Fatalf("metrics: %v\n%s", err, out)
	}
	for _, want := range []string{"claude/sonnet", "standard", "SEND-BACK", "50% of 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	out, err = runOrch(t, "", "--project-root", dir, "metrics", "--json")
	if err != nil {
		t.Fatalf("metrics --json: %v\n%s", err, out)
	}
	var m project.Metrics
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if m.Total.Attempts != 2 || m.Total.SentBack != 1 || len(m.ByRoute) != 1 || m.ByReviewer == nil {
		t.Errorf("metrics = %+v", m)
	}
}

// TestMetricsListsReviewersAfterTheTable: the reviewers get a table of their
// own, with a reviewer's columns only, after the one by route and tier, whose
// lines stay exactly what they are without it.
func TestMetricsListsReviewersAfterTheTable(t *testing.T) {
	attempts := []state.Attempt{
		{TaskID: "X-1", Attempt: 1, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "fail", Review: "blocks", Reviewer: "a-reviewer-with-a-long-name",
			Findings: []state.AttemptFinding{{File: "a.go", Title: "leak"}}},
		{TaskID: "X-1", Attempt: 2, Backend: "claude", Model: "sonnet", Tier: "standard", Result: "success", Verify: "pass", Review: "pass", Reviewer: "codex", CI: "failure"},
	}
	m := project.ComputeMetrics(attempts, nil, project.MetricsSources{})
	var with, without bytes.Buffer
	if err := writeMetrics(&with, m); err != nil {
		t.Fatal(err)
	}
	m.ByReviewer = nil
	if err := writeMetrics(&without, m); err != nil {
		t.Fatal(err)
	}
	rest, ok := strings.CutPrefix(with.String(), without.String())
	if !ok {
		t.Fatalf("the reviewers changed the existing lines:\n%s\nwas:\n%s", with.String(), without.String())
	}
	want := "\n" +
		"REVIEWER                     REVIEWED  SEND-BACK  FINDINGS FIXED/IGNORED  CI FAILED AFTER APPROVAL\n" +
		"a-reviewer-with-a-long-name  1         100% of 1  1/0                     -\n" +
		"codex                        1         0% of 1    0/0                     100% of 1\n"
	if rest != want {
		t.Errorf("reviewers table =\n%q\nwant\n%q", rest, want)
	}
}

// F31: what a finished task of each route cost, in a table of its own.
func TestMetricsSaysWhatAFinishedTaskCost(t *testing.T) {
	m := project.ComputeMetrics([]state.Attempt{
		{TaskID: "X-1", Backend: "pi", Model: "open", Result: "fail", DurationS: 60},
		{TaskID: "X-1", Backend: "claude", Model: "sonnet", Result: "success", DurationS: 30},
		{TaskID: "X-2", Backend: "codex", Model: "mini", Result: "fail"},
	}, []state.TaskRuntime{{ID: "X-1", Status: model.StatusDone}}, project.MetricsSources{
		Prices: pricing.Load(""),
		Spend: []state.Spend{
			{TaskID: "X-1", Model: "open", CostUSD: 3},
			{TaskID: "X-2", Model: "nobody-knows"},
		},
		Events: []state.Event{{EventType: "escalate", TaskID: "X-1", Extra: map[string]any{"from_route": "pi/open", "cause": "failed"}}},
	})
	var out bytes.Buffer
	if err := writeMetrics(&out, m); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ROUTE                HANDED OVER  COST/FINISHED  OF IT ESTIMATED  AGENT TIME/FINISHED  UNPRICED ATTEMPTS\n",
		"total                1            $3.00          $0.00            1m30s                1\n",
		"route claude/sonnet  0            -              -                -                    0\n",
		"route codex/mini     0            -              -                -                    1\n",
		"route pi/open        1            $3.00          $0.00            1m30s                0\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no line %q in:\n%s", want, out.String())
		}
	}
}
