package project_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/estimate"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/state"
)

// estimateProject is a project on disk — tasks.json, a model router, a
// database with past spend — whose F2 tasks wait to run and whose F1 task
// is done.
func estimateProject(t *testing.T) *project.Project {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	tasks := model.TasksFile{Tasks: []model.Task{
		{ID: "F1.T1", Title: "done", Phase: 1, Model: "claude/sonnet", Status: model.StatusDone},
		{ID: "F2.T1", Title: "a", Phase: 2, Model: "claude/sonnet", Status: model.StatusTodo, Dependencies: []string{"F1.T1"}},
		{ID: "F2.T2", Title: "b", Phase: 2, Model: "codex/gpt", Status: model.StatusTodo, Dependencies: []string{"F2.T1"}},
		{ID: "F2.T3", Title: "c", Phase: 2, Model: "claude/sonnet", Status: model.StatusTodo},
		{ID: "F3.T1", Title: "later", Phase: 3, Model: "claude/sonnet", Status: model.StatusBacklog},
	}}
	if err := model.SaveTasksFile(filepath.Join(root, "tasks.json"), tasks); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	routes := "claude/sonnet:\n  backend: claude\n  cli_model: claude-sonnet-4-5\n  tier: standard\n  is_premium: false\n" +
		"codex/gpt:\n  backend: codex\n  cli_model: gpt-5\n  tier: standard\n  is_premium: false\n"
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "model_router.yaml"), []byte(routes), 0o600); err != nil {
		t.Fatal(err)
	}
	db, _, err := state.Open(ctx, filepath.Join(root, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, "est", root)
	if err := backend.Bootstrap(ctx, tasks.Tasks); err != nil {
		t.Fatal(err)
	}
	for i, s := range []state.Spend{
		{TS: "2026-12-01T10:00:00Z", TaskID: "F1.T1", Backend: "claude", Model: "claude-sonnet-4-5", CostUSD: 0.8, DurationS: 600},
		{TS: "2026-12-02T10:00:00Z", TaskID: "F1.T1", Backend: "claude", Model: "claude-sonnet-4-5", CostUSD: 1.2, DurationS: 900},
		{TS: "2026-12-03T10:00:00Z", TaskID: "X", Backend: "codex", Model: "gpt-5", CostUSD: 0.3, DurationS: 300},
	} {
		s.Attempt = i + 1
		if err := backend.RecordSpend(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{TypicalDispatchToken: 1000}
	cfg.Concurrency.GlobalMax = 2
	return project.New(config.Paths{Root: root}, cfg, backend)
}

// Project.Estimate is what `orch estimate` prints: estimate.Compute over
// the hydrated tasks, the router, the past spend and pricing.yaml.
func TestProjectEstimateIsEstimateCompute(t *testing.T) {
	ctx := context.Background()
	p := estimateProject(t)
	tasks, err := p.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	spend, err := p.Backend.AllSpend(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	rtr, err := router.Load(p.Paths.RouterYAML())
	if err != nil {
		t.Fatal(err)
	}
	for _, sel := range []struct {
		only     string
		maxTasks int
	}{{"", 0}, {"F2.T*", 0}, {"", 1}, {"F2.T*", 2}} {
		got, err := p.Estimate(ctx, sel.only, sel.maxTasks)
		if err != nil {
			t.Fatalf("Estimate(%q, %d): %v", sel.only, sel.maxTasks, err)
		}
		want := estimate.Compute(estimate.Input{
			Tasks: tasks, Routes: rtr, Spend: spend, Prices: pricing.Load(p.Paths.Root),
			Slots: 2, Only: sel.only, MaxTasks: sel.maxTasks, TypicalTokens: 1000,
		})
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Estimate(%q, %d) =\n%+v\nwant\n%+v", sel.only, sel.maxTasks, got, want)
		}
		if len(got.Tasks) == 0 || got.PastAttempts != 3 {
			t.Errorf("Estimate(%q, %d): %d tasks, %d past attempts; want some tasks from 3 attempts", sel.only, sel.maxTasks, len(got.Tasks), got.PastAttempts)
		}
	}
}
