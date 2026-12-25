package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// ---- orch_run_status -------------------------------------------------------

func TestRunStatusWithoutARunSaysSo(t *testing.T) {
	cs, _, _ := newTestSession(t)

	var out runStatusOut
	call(t, cs, "orch_run_status", map[string]any{}, &out)
	if out.Run != nil {
		t.Errorf("run = %+v, want nil before any run", out.Run)
	}
	if len(out.Working) != 0 {
		t.Errorf("working = %+v, want none", out.Working)
	}
	// The python-api template is a two-task DAG; both start todo.
	if out.Total != 2 || out.Counts["todo"] != 2 {
		t.Errorf("total = %d, counts = %v; want 2 todo", out.Total, out.Counts)
	}
}

func TestRunStatusShowsWhatIsInFlight(t *testing.T) {
	ctx := context.Background()
	cs, _, backend := newTestSession(t)

	if err := backend.StartRun(ctx, "run-1", "auto"); err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if err := backend.RecordDispatch(ctx, state.Dispatch{
		RunID: "run-1", TaskID: "F0.T1", Backend: "claude", PID: 4242,
		Attempt: 1, StartedAt: "2026-10-18T10:00:00Z",
	}); err != nil {
		t.Fatalf("RecordDispatch: %v", err)
	}

	var out runStatusOut
	call(t, cs, "orch_run_status", map[string]any{}, &out)
	if out.Run == nil || out.Run.RunID != "run-1" {
		t.Fatalf("run = %+v, want run-1", out.Run)
	}
	if len(out.Working) != 1 {
		t.Fatalf("working = %+v, want the one in-flight dispatch", out.Working)
	}
	w := out.Working[0]
	if w.TaskID != "F0.T1" || w.Backend != "claude" || w.Attempt != 1 || w.Title == "" {
		t.Errorf("working[0] = %+v, want F0.T1 on claude, attempt 1, with a title", w)
	}
}

// runStatusWire is the run and the attention list as a client reads them.
type runStatusWire struct {
	Run            map[string]any `json:"run"`
	NeedsAttention struct {
		Items []project.AttentionItem `json:"items"`
		Total int                     `json:"total"`
	} `json:"needs_attention"`
}

func TestRunStatusSaysWhatNeedsAPerson(t *testing.T) {
	ctx := context.Background()
	cs, _, backend := newTestSession(t)

	var none map[string]json.RawMessage
	call(t, cs, "orch_run_status", map[string]any{}, &none)
	if got, want := string(none["needs_attention"]), `{"items":[],"total":0}`; got != want {
		t.Errorf("needs_attention of a project that never ran = %s, want %s", got, want)
	}

	// This process opens the run, so it is alive.
	if err := backend.StartRun(ctx, "run-1", "auto"); err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	call(t, cs, "orch_block", map[string]any{"task_id": "F0.T1", "reason": "the staging database is down"}, nil)

	var out runStatusWire
	call(t, cs, "orch_run_status", map[string]any{}, &out)
	if out.Run["status"] != "live" {
		t.Errorf("run = %v, want it live", out.Run)
	}
	for _, key := range []string{"end_reason", "ended_at", "end_detail"} {
		if v, ok := out.Run[key]; ok {
			t.Errorf("%s = %v on a live run, want it absent", key, v)
		}
	}
	items := out.NeedsAttention.Items
	if out.NeedsAttention.Total != 1 || len(items) != 1 {
		t.Fatalf("needs_attention = %+v, want the blocked task", out.NeedsAttention)
	}
	if i := items[0]; i.TaskID != "F0.T1" || i.Title == "" || i.Reason != "blocked" || i.Since == "" || i.Detail != "the staging database is down" {
		t.Errorf("item = %+v, want F0.T1 blocked, with its title, time and reason", i)
	}
}

// A question is named, never quoted: the answer goes to any client that asks.
func TestRunStatusNeverQuotesAQuestion(t *testing.T) {
	cs, _, _ := newTestSession(t)
	call(t, cs, "orch_ask", map[string]any{
		"task_id": "F0.T1", "question": "Does ACME pay for SSO?", "options": []string{"ACME pays", "we pay"},
	}, nil)

	var raw json.RawMessage
	call(t, cs, "orch_run_status", map[string]any{}, &raw)
	for _, secret := range []string{"ACME", "SSO", "we pay"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%q is in %s", secret, raw)
		}
	}
	var out runStatusWire
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if items := out.NeedsAttention.Items; len(items) != 1 || items[0].Reason != "question" || items[0].Since == "" || items[0].Detail != "" {
		t.Errorf("items = %+v, want the question with its time and no detail", items)
	}
}

// runRow answers for the run row with another process than this one's.
type runRow struct {
	state.Backend
	pid int
}

func (b runRow) LatestRun(ctx context.Context) (state.Run, error) {
	r, err := b.Backend.LatestRun(ctx)
	r.ParentPID = b.pid
	return r, err
}

func TestRunStatusOfARunThatIsOver(t *testing.T) {
	const gone = 1 << 30 // no system has a pid this high
	const endTS = "2026-10-18T11:00:00Z"
	dispatch := state.Event{EventType: "dispatch", TaskID: "F0.T1", Backend: "claude", TS: "2026-10-18T10:30:00Z"}
	ended := func(reason, detail string) state.Event {
		return state.Event{EventType: "run_ended", TS: endTS, Extra: map[string]any{"reason": reason, "detail": detail}}
	}
	cases := []struct {
		name  string
		pid   int
		event state.Event
		// want are the keys of run that say how it is; the rest must be absent.
		want  map[string]any
		items []project.AttentionReason
	}{
		{"stuck", gone, ended("stuck", "no route for model x"),
			map[string]any{"status": "ended", "end_reason": "stuck", "ended_at": endTS, "end_detail": "no route for model x"}, nil},
		{"finished", gone, ended("finished", ""),
			map[string]any{"status": "ended", "end_reason": "finished", "ended_at": endTS}, nil},
		{"its process is gone", gone, dispatch,
			map[string]any{"status": "ended", "end_reason": "died", "ended_at": dispatch.TS}, []project.AttentionReason{"run_died"}},
		{"of an older orch, which does not say", 0, dispatch,
			map[string]any{"status": "ended"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			root, backend := newTestProject(t)
			if err := backend.StartRun(ctx, "run-1", "auto"); err != nil {
				t.Fatalf("StartRun: %v", err)
			}
			if err := backend.AppendEvent(ctx, "run-1", c.event); err != nil {
				t.Fatalf("AppendEvent: %v", err)
			}
			cs := connect(t, Options{
				Project:   project.New(config.Paths{}, config.Config{}, runRow{backend, c.pid}),
				TasksJSON: filepath.Join(root, "tasks.json"),
				StateDir:  root,
			})
			var out runStatusWire
			call(t, cs, "orch_run_status", map[string]any{}, &out)
			for _, key := range []string{"status", "end_reason", "ended_at", "end_detail"} {
				if got, want := out.Run[key], c.want[key]; got != want {
					t.Errorf("run.%s = %v, want %v", key, got, want)
				}
			}
			var reasons []project.AttentionReason
			for _, i := range out.NeedsAttention.Items {
				reasons = append(reasons, i.Reason)
			}
			if !slices.Equal(reasons, c.items) {
				t.Errorf("reasons = %q, want %q", reasons, c.items)
			}
		})
	}
}

// With --task-locks several runs work on one project: the newest one ending
// does not leave it idle.
func TestRunStatusIsLiveWhileAnotherRunWorks(t *testing.T) {
	ctx := context.Background()
	cs, _, backend := newTestSession(t)
	for _, id := range []string{"run-1", "run-2"} {
		if err := backend.StartRun(ctx, id, "auto"); err != nil {
			t.Fatalf("StartRun: %v", err)
		}
	}
	latest, err := backend.LatestRun(ctx)
	if err != nil {
		t.Fatalf("LatestRun: %v", err)
	}
	other := map[string]string{"run-1": "run-2", "run-2": "run-1"}[latest.RunID]
	if err := backend.RecordDispatch(ctx, state.Dispatch{
		RunID: other, TaskID: "F0.T1", Backend: "claude", PID: os.Getpid(), StartedAt: state.FormatTS(time.Now()),
	}); err != nil {
		t.Fatalf("RecordDispatch: %v", err)
	}
	if err := backend.AppendEvent(ctx, latest.RunID, state.Event{
		EventType: "run_ended", TS: "2026-10-18T11:00:00Z", Extra: map[string]any{"reason": "stopped", "detail": "signal"},
	}); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
	var out runStatusWire
	call(t, cs, "orch_run_status", map[string]any{}, &out)
	if out.Run["run_id"] != latest.RunID || out.Run["status"] != "live" || out.Run["end_reason"] != "stopped" {
		t.Errorf("run = %v, want %s live, saying its own end was stopped", out.Run, latest.RunID)
	}
}

// Nobody clears the in-flight rows of a run that died: of those, only the
// agents still alive are working. A live run owns all of its rows, and one
// whose agent exited is work it is verifying.
func TestRunStatusWorkingIsWhatStillRuns(t *testing.T) {
	const gone = 1 << 30
	alive := os.Getpid()
	cases := []struct {
		name string
		run  int // the pid of the run's orch
		want []string
	}{
		{"the run died", gone, []string{"F0.T2"}},
		{"the run is live", alive, []string{"F0.T1", "F0.T2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			root, backend := newTestProject(t)
			if err := backend.StartRun(ctx, "run-1", "auto"); err != nil {
				t.Fatalf("StartRun: %v", err)
			}
			for id, pid := range map[string]int{"F0.T1": gone - 1, "F0.T2": alive} {
				if err := backend.RecordDispatch(ctx, state.Dispatch{
					RunID: "run-1", TaskID: id, Backend: "claude", PID: pid, Attempt: 1, StartedAt: state.FormatTS(time.Now()),
				}); err != nil {
					t.Fatalf("RecordDispatch: %v", err)
				}
			}
			cs := connect(t, Options{
				Project:   project.New(config.Paths{}, config.Config{}, runRow{backend, c.run}),
				TasksJSON: filepath.Join(root, "tasks.json"),
				StateDir:  root,
			})
			var out runStatusOut
			call(t, cs, "orch_run_status", map[string]any{}, &out)
			got := []string{}
			for _, w := range out.Working {
				got = append(got, w.TaskID)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("working = %q, want %q", got, c.want)
			}
		})
	}
}
