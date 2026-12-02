package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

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
	m := project.ComputeMetrics(attempts, nil)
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
