package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/demo"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// When a run's loop ends, orch run prints its summary (#456); a run that did
// not finish has none to print.
func TestRunPrintsItsSummary(t *testing.T) {
	ctx := context.Background()
	paths, err := demo.Build(ctx, filepath.Join(t.TempDir(), "demo"), time.Now())
	if err != nil {
		t.Fatalf("demo.Build: %v", err)
	}
	loaded, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	db, _, err := state.Open(ctx, paths.SQLitePath(loaded.Config))
	if err != nil {
		t.Fatalf("state.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, paths.ID, paths.Root)
	cfg := loaded.Config
	cfg.Dashboard.SummaryLanguage = "en"

	var out bytes.Buffer
	reportRunSummary(ctx, &out, project.New(paths, cfg, backend), &notify.Notifier{}, demo.HistoryRunID)
	if !strings.Contains(out.String(), "Run "+demo.HistoryRunID+" finished: 16 done") {
		t.Errorf("finished run printed:\n%s", out.String())
	}
	out.Reset()
	reportRunSummary(ctx, &out, project.New(paths, cfg, backend), &notify.Notifier{}, demo.RunID)
	if out.Len() != 0 {
		t.Errorf("an unfinished run printed a summary:\n%s", out.String())
	}
}

// The run-finished message cleans each reason before the summary cuts it, so
// no part of a token is left for the cut to hide from the patterns. The
// operator's own output keeps the reason as it is (#456).
func TestRunSummaryIsCleanedBeforeItIsCut(t *testing.T) {
	t.Setenv("HOME", "/home/you")
	var sent []string
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		sent = append(sent, m["text"])
	}))
	t.Cleanup(hook.Close)

	ctx := context.Background()
	paths, err := demo.Build(ctx, filepath.Join(t.TempDir(), "demo"), time.Now())
	if err != nil {
		t.Fatalf("demo.Build: %v", err)
	}
	loaded, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	cfg := loaded.Config
	cfg.Dashboard.SummaryLanguage = "en"
	db, _, err := state.Open(ctx, paths.SQLitePath(cfg))
	if err != nil {
		t.Fatalf("state.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, paths.ID, paths.Root)

	// Each secret starts 12 characters before the summary's 160th.
	pad := func(s string) string { return s + strings.Repeat(".", 147-len(s)) + " " }
	reasons := map[string]string{
		"X-1": pad("known format") + "ghp_" + strings.Repeat("A1b2", 9),
		"X-2": pad("redacted format") + "glpat-" + strings.Repeat("C3d4", 5),
		"X-3": pad("app did not start in /home/you/app") + "password=correcthorse",
	}
	for id, reason := range reasons {
		for _, e := range []state.Event{
			{RunID: "r", EventType: "dispatch", TaskID: id, Backend: "claude"},
			{RunID: "r", EventType: "fail", TaskID: id, Backend: "claude", Extra: map[string]any{"reason": reason, "failure_class": "other"}},
		} {
			if err := backend.AppendEvent(ctx, "r", e); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := backend.AppendEvent(ctx, "r", state.Event{RunID: "r", EventType: "sprint_done"}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	reportRunSummary(ctx, &out, project.New(paths, cfg, backend), &notify.Notifier{SlackWebhook: hook.URL}, "r")
	if len(sent) != 1 {
		t.Fatalf("posted %d times, want 1; printed:\n%s", len(sent), out.String())
	}
	for _, leak := range []string{"ghp_", "A1b", "glpat", "C3d", "correct", "/home/you"} {
		if strings.Contains(sent[0], leak) {
			t.Errorf("the message holds %q:\n%s", leak, sent[0])
		}
	}
	for _, want := range []string{"withheld: it holds a GitHub token", "redacted format", "app did not start in ~/app"} {
		if !strings.Contains(sent[0], want) {
			t.Errorf("the message lacks %q:\n%s", want, sent[0])
		}
	}
	for _, want := range []string{"known format....", "app did not start in /home/you/app"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the run's own output lacks %q:\n%s", want, out.String())
		}
	}
}
