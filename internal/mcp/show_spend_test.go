package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/state"
)

// atNow sets the clock orch_show reads until the test ends.
func atNow(t *testing.T, now time.Time) {
	t.Helper()
	old := showNow
	showNow = func() time.Time { return now }
	t.Cleanup(func() { showNow = old })
}

func resolveSpendData(t *testing.T, s *server, in string) (show.Shown, show.SpendData) {
	t.Helper()
	shown, err := s.resolveSpend(context.Background(), json.RawMessage(in))
	if err != nil {
		t.Fatalf("resolveSpend(%s): %v", in, err)
	}
	var d show.SpendData
	if err := json.Unmarshal(shown.Data, &d); err != nil {
		t.Fatal(err)
	}
	return shown, d
}

func TestResolveSpendDefaultsToFourteenDays(t *testing.T) {
	atNow(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	s, _ := estimateServer(t, 1, false)
	shown, d := resolveSpendData(t, s, `{"component":"spend"}`)
	if shown.Source != show.SourceOrch || d.Days != 14 || len(d.Daily) != 14 || d.From != "2026-12-04" || d.To != "2026-12-17" {
		t.Errorf("shown %s, data %+v", shown.Source, d)
	}
}

func TestResolveSpendTakesTheDays(t *testing.T) {
	atNow(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	s, _ := estimateServer(t, 1, false)
	for _, r := range []state.Spend{
		{TS: "2026-12-10T10:00:00Z", TaskID: "F2.T1", Backend: "claude", Model: "m", CostUSD: 5, Attempt: 1}, // outside 7 days
		{TS: "2026-12-11T10:00:00Z", TaskID: "F2.T1", Backend: "claude", Model: "m", CostUSD: 0.5, Attempt: 2},
		{TS: "2026-12-17T08:00:00Z", TaskID: "F2.T1", Backend: "codex", Model: "m", CostUSD: 0.25, Attempt: 3},
	} {
		if err := s.opts.Project.Backend.RecordSpend(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	_, d := resolveSpendData(t, s, `{"component":"spend","days":7}`)
	if d.Days != 7 || len(d.Daily) != 7 || d.From != "2026-12-11" {
		t.Fatalf("data = %+v", d)
	}
	if d.Totals["claude"] != 0.5 || d.Totals["codex"] != 0.25 || d.Daily[0].ByBackend["claude"] != 0.5 || d.Daily[6].ByBackend["codex"] != 0.25 {
		t.Errorf("data = %+v", d)
	}
	shown := show.Shown{Component: show.Spend, Data: mustJSON(t, d)}
	text := show.Text(shown)
	for _, want := range []string{"2026-12-11", "2026-12-17", "claude $0.50", "codex $0.25"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// FR-19: a project never run says so, in the result the agent reads.
func TestOrchShowSpendOnAnEmptyProject(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	s, _ := estimateServer(t, 2, false)
	opts := s.opts
	opts.Show = chat.c
	cs := connect(t, opts)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "orch_show", Arguments: map[string]any{"component": "spend"}})
	if err != nil || res.IsError {
		t.Fatalf("orch_show: %v %s", err, resultText(res))
	}
	if shown := <-got; shown.Component != show.Spend {
		t.Errorf("shown = %+v", shown)
	}
	if text := resultText(res); !strings.Contains(text, "No spend recorded in the last 14 days") {
		t.Errorf("text = %q", text)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// NFR-9: 500 tasks and 10,000 spend rows. Run on demand:
// go test -bench 'ResolveSpendAndEstimate' ./internal/mcp/
func BenchmarkResolveSpendAndEstimate(b *testing.B) {
	root, backend := generatedProject(b, 500)
	ctx := context.Background()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	for i := range 10_000 {
		r := state.Spend{TS: state.FormatTS(start.Add(time.Duration(i) * 13 * time.Minute)), TaskID: fmt.Sprintf("F2.T%d", i%500+1), Backend: []string{"claude", "codex"}[i%2], Model: "claude/sonnet", CostUSD: 0.1, DurationS: 60, Attempt: i + 1}
		if err := backend.RecordSpend(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
	s := &server{opts: Options{Project: project.New(config.Paths{Root: root}, config.Config{}, backend), StateDir: b.TempDir()}}
	for b.Loop() {
		if _, err := s.resolveSpend(ctx, json.RawMessage(`{"component":"spend","days":90}`)); err != nil {
			b.Fatal(err)
		}
		if _, err := s.resolveEstimate(ctx, json.RawMessage(`{"component":"estimate"}`)); err != nil {
			b.Fatal(err)
		}
	}
}
