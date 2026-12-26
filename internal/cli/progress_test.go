package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	got, err := engine.ProgressOf(ctx, project.New(paths, config.Defaults(), backend), tasks, engine.ProgressScope{}, nil, time.Now())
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

// What `orch run` says about the progress report before it starts (#625),
// one line at most and never a question: that nobody has answered whether to
// send it to the webhook that is set, or that it is on with no channel. A
// project that has neither gets no line.
func TestNoteProgress(t *testing.T) {
	const (
		hook = "  slack_webhook: http://127.0.0.1:1/hook\n"
		on   = "  progress:\n    enabled: true\n"
		off  = "  progress:\n    enabled: false\n"
	)
	tests := []struct {
		name   string
		config string
		want   string
	}{
		{"a webhook, never answered", "notifications:\n" + hook,
			"note: `orch notify progress on` sends a progress report to Slack every 3 min while a run works; " +
				"`orch notify progress off` hides this line.\n"},
		{"a webhook, said yes", "notifications:\n" + hook + on, ""},
		{"a webhook, said no", "notifications:\n" + hook + off, ""},
		{"on, no webhook", "notifications:\n" + on,
			"note: progress reports on: every 3 min to the output of `orch run` only — no webhook is configured, " +
				"so nothing goes to a channel (set notifications.slack_webhook or notifications.discord_webhook).\n"},
		{"no webhook, never answered", "budgets_preset: conservative\n", ""},
		{"no webhook, said no", "notifications:\n" + off, ""},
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
			var out bytes.Buffer
			noteProgress(&out, res.Config)
			if out.String() != tt.want {
				t.Errorf("got %q, want %q", out.String(), tt.want)
			}
		})
	}
}

// The ETA of a run with --small is about the small tasks: not the normal one,
// nor what waits for it (F31).
func TestProgressETAOfARunOfSmallTasks(t *testing.T) {
	ctx := context.Background()
	paths, err := config.ResolvePaths(smallProject(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	db, _, err := state.Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, paths.ID, paths.Root)
	task := func(id, route string, deps ...string) model.Task {
		return model.Task{ID: id, Title: id, Status: model.StatusTodo, Model: route, Dependencies: deps, EstimateHours: 1}
	}
	tasks := []model.Task{task("S-1", "small/a"), task("N-1", "claude/haiku"), task("D-1", "small/a", "N-1")}
	if err := backend.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	p := project.New(paths, config.Defaults(), backend)
	eta := func(small bool) time.Duration {
		t.Helper()
		got, err := engine.ProgressOf(ctx, p, tasks, engine.ProgressScope{OnlySmall: small}, nil, time.Now())
		if err != nil || !got.HasETA {
			t.Fatalf("ProgressOf = %+v, %v", got, err)
		}
		return got.ETA
	}
	if whole, small := eta(false), eta(true); small <= 0 || small >= whole {
		t.Errorf("ETA of the small tasks = %s, of the whole run %s", small, whole)
	}
}
