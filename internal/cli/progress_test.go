package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// The progress report counts what `orch status` counts (#625's acceptance
// criterion): the database's statuses, not tasks.json's, which here still
// says every task is todo.
func TestProgressReportCountsMatchStatus(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, _, err := state.Open(ctx, filepath.Join(root, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, "p", root)

	tasks := []model.Task{
		{ID: "A", Title: "a", Status: model.StatusTodo, Model: "claude/opus"},
		{ID: "B", Title: "b", Status: model.StatusTodo, Model: "claude/opus"},
		{ID: "C", Title: "c", Status: model.StatusTodo, Model: "claude/opus"},
		{ID: "D", Title: "d", Status: model.StatusTodo, Model: "claude/opus"},
		{ID: "E", Title: "e", Status: model.StatusBacklog, Model: "claude/opus"},
		{ID: "F", Title: "f", Status: model.StatusTodo, Model: "claude/opus"},
	}
	if err := backend.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	move := func(id string, to model.Status, note string) {
		t.Helper()
		if err := backend.Transition(ctx, id, to, state.Note{Author: "orch", Body: note}); err != nil {
			t.Fatalf("%s -> %s: %v", id, to, err)
		}
	}
	move("A", model.StatusInProgress, "")
	move("A", model.StatusDone, "")
	move("F", model.StatusInProgress, "")
	move("F", model.StatusDone, "")
	move("B", model.StatusInProgress, "")
	move("C", model.StatusInProgress, "")
	move("C", model.StatusBlocked, "tests fail on main\nthe log has the rest")
	if err := backend.RecordSpend(ctx, state.Spend{TS: "2026-12-20T10:00:00Z", TaskID: "A", Backend: "claude",
		Model: "claude-opus-4-1", CostUSD: 0.42, Attempt: 1}); err != nil {
		t.Fatal(err)
	}

	paths := config.Paths{Root: root, ID: "p"}
	snap, err := buildSnapshot(ctx, paths, backend, tasks, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := engine.ProgressOf(ctx, project.New(paths, config.Defaults(), backend), tasks, "", nil)
	if err != nil {
		t.Fatal(err)
	}

	totals := snap.Totals.values
	if got.Done != totals["done"] || got.Total != totals["_total"] ||
		len(got.Running) != totals["in-progress"] || len(got.Blocked) != totals["blocked"] {
		t.Errorf("report: %d/%d done, %d running, %d blocked; orch status: %v",
			got.Done, got.Total, len(got.Running), len(got.Blocked), totals)
	}
	// And the figures themselves, so a fixture both sides misread the same
	// way does not pass.
	if got.Done != 2 || got.Total != 6 || strings.Join(got.Running, ",") != "B" {
		t.Errorf("report = %+v, want 2/6 done and B running", got)
	}
	if len(got.Blocked) != 1 || got.Blocked[0] != (notify.BlockedTask{ID: "C", Reason: "tests fail on main\nthe log has the rest"}) {
		t.Errorf("blocked = %+v, want C with its note", got.Blocked)
	}
	if string(snap.Cost.ProjectTotalUSD) != "0.42" || got.SpendUSD != 0.42 {
		t.Errorf("spend: report $%v, orch status %s; want both 0.42", got.SpendUSD, snap.Cost.ProjectTotalUSD)
	}
	text := notify.ProgressText(got)
	for _, want := range []string{"orch progress: 2/6 done\n", "running (1): B\n", "  C — tests fail on main\n", "spend: $0.42\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("report text lacks %q:\n%s", want, text)
		}
	}
}

// The consent question of the first interactive `orch run` (#625): asked
// once, only with a webhook to send to and a person to answer, and the
// answer written either way.
func TestOfferProgressReport(t *testing.T) {
	const webhook = "notifications:\n  slack_webhook: http://127.0.0.1:1/hook\n"
	tests := []struct {
		name        string
		config      string
		interactive bool
		answer      string
		wantAsked   bool
		wantWritten string // "" = the key stays absent
		wantOn      bool
	}{
		{"yes", webhook, true, "y\n", true, "true", true},
		{"enter is no, and no is an answer", webhook, true, "\n", true, "false", false},
		{"no terminal: never asks, stays off", webhook, false, "y\n", false, "", false},
		{"no webhook: nothing to send to", "budgets_preset: conservative\n", true, "y\n", false, "", false},
		{"already answered", webhook + "  progress:\n    enabled: false\n", true, "y\n", false, "false", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "config.yaml")
			if err := os.WriteFile(path, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := config.Load(path, root)
			if err != nil {
				t.Fatal(err)
			}
			cfg := res.Config
			var out bytes.Buffer
			offerProgressReport(strings.NewReader(tt.answer), &out, tt.interactive, config.Paths{Root: root, ConfigYAML: path}, &cfg)

			asked := strings.Contains(out.String(), "Send a progress report every 3 minutes to Slack? [y/N]")
			if asked != tt.wantAsked {
				t.Errorf("asked = %v, want %v; output %q", asked, tt.wantAsked, out.String())
			}
			reloaded, err := config.Load(path, root)
			if err != nil {
				t.Fatal(err)
			}
			p := reloaded.Config.Notifications.Progress
			switch {
			case tt.wantWritten == "" && p.Asked:
				t.Errorf("the key was written (%v) though nobody answered", p.Enabled)
			case tt.wantWritten != "" && (!p.Asked || p.Enabled != (tt.wantWritten == "true")):
				t.Errorf("config.yaml has %+v, want enabled: %s", p, tt.wantWritten)
			}
			if cfg.Notifications.Progress.Enabled != tt.wantOn {
				t.Errorf("this run's config has the report on = %v, want %v", cfg.Notifications.Progress.Enabled, tt.wantOn)
			}
		})
	}
}
