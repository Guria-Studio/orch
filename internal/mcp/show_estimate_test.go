package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/state"
)

// estimateServer is a server over a generated project of n tasks whose
// Project knows its root (Estimate reads tasks.json, the router and
// pricing.yaml from it), with past spend when spent is true.
func estimateServer(t *testing.T, n int, spent bool) (*server, *project.Project) {
	t.Helper()
	root, backend := generatedProject(t, n)
	if spent {
		for _, s := range []state.Spend{
			{TS: "2026-12-01T10:00:00Z", TaskID: "F2.T1", Backend: "claude", Model: "claude/sonnet", CostUSD: 0.5, DurationS: 300, Attempt: 1},
			{TS: "2026-12-02T10:00:00Z", TaskID: "F2.T1", Backend: "claude", Model: "claude/sonnet", CostUSD: 0.7, DurationS: 420, Attempt: 2},
		} {
			if err := backend.RecordSpend(context.Background(), s); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg := config.Config{TypicalDispatchToken: 1000}
	cfg.Concurrency.GlobalMax = 2
	p := project.New(config.Paths{Root: root}, cfg, backend)
	return &server{opts: Options{Project: p, TasksJSON: filepath.Join(root, "tasks.json"), StateDir: t.TempDir()}}, p
}

func resolveEstimateData(t *testing.T, s *server, in string) (show.Shown, show.EstimateData) {
	t.Helper()
	shown, err := s.resolveEstimate(context.Background(), json.RawMessage(in))
	if err != nil {
		t.Fatalf("resolveEstimate(%s): %v", in, err)
	}
	var d show.EstimateData
	if err := json.Unmarshal(shown.Data, &d); err != nil {
		t.Fatal(err)
	}
	return shown, d
}

// FR-15: the component's figures are Project.Estimate's, the function
// `orch estimate` calls, for the same selector.
func TestResolveEstimateIsProjectEstimate(t *testing.T) {
	s, p := estimateServer(t, 4, true)
	for _, sel := range []struct {
		in       string
		only     string
		maxTasks int
	}{
		{`{"component":"estimate"}`, "", 0},
		{`{"component":"estimate","only":"F2.T*","max_tasks":2}`, "F2.T*", 2},
	} {
		shown, d := resolveEstimateData(t, s, sel.in)
		if shown.Source != show.SourceOrch {
			t.Errorf("source = %q, want orch", shown.Source)
		}
		want, err := p.Estimate(context.Background(), sel.only, sel.maxTasks)
		if err != nil {
			t.Fatal(err)
		}
		// Through JSON, as the window gets it.
		raw, _ := json.Marshal(want)
		var wantRT, gotRT map[string]any
		_ = json.Unmarshal(raw, &wantRT)
		raw, _ = json.Marshal(d.Estimate)
		_ = json.Unmarshal(raw, &gotRT)
		if !reflect.DeepEqual(gotRT, wantRT) {
			t.Errorf("%s: estimate = %v, want %v", sel.in, gotRT, wantRT)
		}
		if d.Only != sel.only || d.MaxTasks != sel.maxTasks {
			t.Errorf("%s: selector = %q/%d, want it echoed", sel.in, d.Only, d.MaxTasks)
		}
		if d.Estimate.PastAttempts != 2 || len(d.Estimate.Tasks) == 0 {
			t.Errorf("%s: %d tasks from %d attempts", sel.in, len(d.Estimate.Tasks), d.Estimate.PastAttempts)
		}
	}
}

func TestResolveEstimateSaysWhenARunHoldsTheProject(t *testing.T) {
	s, _ := estimateServer(t, 2, false)
	if _, d := resolveEstimateData(t, s, `{"component":"estimate"}`); d.Running {
		t.Error("running with no run lock")
	}
	f, err := os.Create(filepath.Join(s.opts.StateDir, project.RunLockFile)) // #nosec G304 -- a temp dir
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if _, d := resolveEstimateData(t, s, `{"component":"estimate"}`); !d.Running {
		t.Error("not running with the run lock held")
	}
}

// Through the tool: the bridge gets the estimate, the agent the same as text.
func TestOrchShowEstimateAnswersWithTheFigures(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	s, _ := estimateServer(t, 3, false)
	opts := s.opts
	opts.Show = chat.c
	cs := connect(t, opts)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "orch_show", Arguments: map[string]any{"component": "estimate"}})
	if err != nil || res.IsError {
		t.Fatalf("orch_show: %v %s", err, resultText(res))
	}
	shown := <-got
	var d show.EstimateData
	_ = json.Unmarshal(shown.Data, &d)
	if shown.Component != show.Estimate || len(d.Estimate.Tasks) != 3 {
		t.Errorf("shown = %s %+v", shown.Component, d)
	}
	if text := resultText(res); !strings.Contains(text, "3 tasks") || !strings.Contains(text, "confidence none") {
		t.Errorf("text = %q", text)
	}
}
