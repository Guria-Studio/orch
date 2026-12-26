package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/demo"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// The fixture is T-1 and T-2 in phase 0, T-3 blocked in phase 1. Here T-1 is
// being worked on by a live run, on its second attempt.
func TestNowEndpoint(t *testing.T) {
	f := &fakeState{
		done7d: 7,
		tasks:  []state.TaskRuntime{{ID: "T-1", Status: model.StatusInProgress}},
		lastEvents: map[string]state.Event{
			"T-3": event("block", "2026-08-30T09:00:00Z", map[string]any{"reason": "waiting on T-2"}),
		},
		// Just now: a run older than the process its lock names is over.
		runs: []state.Run{{RunID: "run-1", StartedAt: state.FormatTS(time.Now()), Mode: "run", Status: "live", InFlight: 1}},
		inFlight: []state.Dispatch{
			{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: "2026-09-16T10:05:00Z", Attempt: 2},
		},
	}
	root := writeProject(t, "spec_root: specs\nconcurrency:\n  global_max: 4\nretry:\n  max_attempts: 3\n", testTasksJSON)
	paths := config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")}
	holdRunLock(t, paths.StateDir()) // the live run
	s, err := New(cfg(ProfileOperator, ""), Options{
		Static: spaHandler(t),
		State:  f,
		Paths:  paths,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var got nowPayload
	decode(t, get(t, s, "/api/now"), &got)

	if got.Run == nil || got.Run.RunID != "run-1" || got.Run.Status != "live" {
		t.Errorf("run = %+v, want the live run-1", got.Run)
	}
	if len(got.Working) != 1 {
		t.Fatalf("working = %+v, want T-1", got.Working)
	}
	w := got.Working[0]
	if w.TaskID != "T-1" || w.Title != "Scaffold" || w.Provider != "claude" || w.Model != "claude/sonnet" {
		t.Errorf("working[0] = %+v", w)
	}
	if w.Attempt != 2 || w.MaxAttempts != 3 || w.StartedAt != "2026-09-16T10:05:00Z" {
		t.Errorf("working[0] attempt = %d of %d since %q; want 2 of 3 since 10:05", w.Attempt, w.MaxAttempts, w.StartedAt)
	}
	if got.Slots.Used != 1 || got.Slots.Max != 4 {
		t.Errorf("slots = %+v, want 1 of 4", got.Slots)
	}
	if len(got.Attention) != 1 || got.Attention[0].TaskID != "T-3" || got.Attention[0].Reason != "waiting on T-2" {
		t.Errorf("attention = %+v, want T-3 with its reason", got.Attention)
	}
	// The pace figures are /api/sprint's, not a second calculation.
	if got.Pace.RemainingTasks != 2 || got.Pace.BlockedCount != 1 || got.Pace.ETADate == nil {
		t.Errorf("pace = %+v", got.Pace)
	}
	if got.Summary.Total != 3 || got.Summary.InProgress != 1 {
		t.Errorf("summary = %+v", got.Summary)
	}
}

// TestNowARunIsLiveOnlyWhileItRuns (#533): a run row says live until the
// next run rewrites it, so a crashed run read as "Run live" on the operator's
// first screen. Live now means its process is alive: the one the run lock
// names, or (with --task-locks, which takes none) a dispatch's.
func TestNowARunIsLiveOnlyWhileItRuns(t *testing.T) {
	tests := []struct {
		name string
		lock bool
		pid  int
		want string
	}{
		{"a run holding the lock is live", true, 0, "live"},
		{"a dispatch whose process is alive is live", false, os.Getpid(), "live"},
		{"a recorded live run with neither has ended", false, 0, "ended"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeState{
				tasks: []state.TaskRuntime{{ID: "T-1", Status: model.StatusInProgress}},
				runs:  []state.Run{{RunID: "run-1", StartedAt: state.FormatTS(time.Now()), Mode: "run", Status: "live"}},
				inFlight: []state.Dispatch{
					{RunID: "run-1", TaskID: "T-1", Backend: "claude", PID: tt.pid,
						// Now: a process much younger than its dispatch is a reused pid.
						StartedAt: time.Now().UTC().Format(time.RFC3339), Attempt: 1},
				},
			}
			root := writeProject(t, "spec_root: specs\n", testTasksJSON)
			paths := config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")}
			if tt.lock {
				holdRunLock(t, paths.StateDir())
			}
			s, err := New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), State: f, Paths: paths})
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			var got nowPayload
			decode(t, get(t, s, "/api/now"), &got)
			if got.Run == nil || got.Run.Status != tt.want {
				t.Errorf("run = %+v, want status %q", got.Run, tt.want)
			}
		})
	}
}

// TestAStalledAgentIsShownWhereTheOperatorLooks (#533): agent_stalled only
// coloured a dot on the task's timeline, while Now, the board and the list
// said "In progress". A running task whose last event is agent_stalled is now
// stalled in the task payload and on Now; an agent_resumed after it clears it.
func TestAStalledAgentIsShownWhereTheOperatorLooks(t *testing.T) {
	for _, tt := range []struct {
		name   string
		events []state.Event
		want   bool
	}{
		{"stalled last", []state.Event{event("dispatch", "2026-09-16T10:05:00Z", nil), event("agent_stalled", "2026-09-16T10:20:00Z", nil)}, true},
		{"exited since, being verified", []state.Event{event("agent_stalled", "2026-09-16T10:20:00Z", nil), event("verify_started", "2026-09-16T10:25:00Z", nil)}, false},
		{"resumed after", []state.Event{event("agent_stalled", "2026-09-16T10:20:00Z", nil), event("agent_resumed", "2026-09-16T10:25:00Z", nil)}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.events {
				tt.events[i].TaskID = "T-1"
			}
			f := &fakeState{
				tasks:    []state.TaskRuntime{{ID: "T-1", Status: model.StatusInProgress}},
				events:   tt.events,
				runs:     []state.Run{{RunID: "run-1", StartedAt: "2026-09-16T10:00:00Z", Mode: "run", Status: "live"}},
				inFlight: []state.Dispatch{{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: "2026-09-16T10:05:00Z", Attempt: 1}},
			}
			s := newReadServer(t, f)

			var now nowPayload
			decode(t, get(t, s, "/api/now"), &now)
			if len(now.Working) != 1 || now.Working[0].Stalled != tt.want {
				t.Errorf("now working = %+v, want stalled %v", now.Working, tt.want)
			}
			var tasks struct {
				Tasks []taskPayload `json:"tasks"`
			}
			decode(t, get(t, s, "/api/tasks"), &tasks)
			if len(tasks.Tasks) == 0 {
				t.Fatal("no tasks in /api/tasks")
			}
			for _, task := range tasks.Tasks {
				if task.ID == "T-1" && task.Stalled != tt.want {
					t.Errorf("task T-1 stalled = %v, want %v", task.Stalled, tt.want)
				}
			}
		})
	}
}

// TestASilentButWorkingAgentIsWaitingOnNow (#524): an agent whose last
// event is agent_waiting is shown working with the evidence, not stalled and
// not under attention; an agent_resumed after it clears the wait.
func TestASilentButWorkingAgentIsWaitingOnNow(t *testing.T) {
	waiting := event("agent_waiting", "2026-09-16T11:05:00Z", map[string]any{
		"activity": "download", "files_bytes": 163000000, "read_bytes": 170000000, "cpu_s": 40, "window_s": 3600,
		"reason": "downloading data: +163 MB in 1h0m0s",
	})
	for _, tt := range []struct {
		name   string
		events []state.Event
		want   *waitingPayload
	}{
		{"waiting last", []state.Event{event("dispatch", "2026-09-16T10:05:00Z", nil), waiting},
			&waitingPayload{Activity: "download", FilesBytes: 163000000, ReadBytes: 170000000, CPUS: 40, WindowS: 3600,
				Evidence: "downloading data: +163 MB in 1h0m0s", Since: "2026-09-16T11:05:00Z"}},
		{"resumed after", []state.Event{waiting, event("agent_resumed", "2026-09-16T11:10:00Z", nil)}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.events {
				tt.events[i].TaskID = "T-1"
			}
			f := &fakeState{
				tasks:    []state.TaskRuntime{{ID: "T-1", Status: model.StatusInProgress}},
				events:   tt.events,
				runs:     []state.Run{{RunID: "run-1", StartedAt: "2026-09-16T10:00:00Z", Mode: "run", Status: "live"}},
				inFlight: []state.Dispatch{{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: "2026-09-16T10:05:00Z", Attempt: 1}},
			}
			var now nowPayload
			decode(t, get(t, newReadServer(t, f), "/api/now"), &now)
			if len(now.Working) != 1 {
				t.Fatalf("working = %+v, want T-1", now.Working)
			}
			d := now.Working[0]
			if d.Stalled {
				t.Error("a waiting agent is shown stalled")
			}
			if (d.Waiting == nil) != (tt.want == nil) || (d.Waiting != nil && *d.Waiting != *tt.want) {
				t.Errorf("waiting = %+v, want %+v", d.Waiting, tt.want)
			}
		})
	}
}

// holdRunLock takes the run lock for the test as `orch run` does
// (internal/engine/runlock.go): the exclusive flock, and who holds it.
func holdRunLock(t *testing.T, stateDir string) *os.File {
	t.Helper()
	f := lockRunFile(t, stateDir)
	if _, err := fmt.Fprintf(f, "pid=%d\nstarted=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	return f
}

// lockRunFile takes the exclusive flock on an empty run lock file. It fails
// the test when someone else holds one.
func lockRunFile(t *testing.T, stateDir string) *os.File {
	t.Helper()
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(stateDir, project.RunLockFile)) // #nosec G304 -- a temp dir
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { // #nosec G115 -- a file descriptor fits in an int
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// wireNow is the part of /api/now these tests read, by its names on the wire.
type wireNow struct {
	Run            *wireRun                `json:"run"`
	Working        []wireDispatch          `json:"working"`
	NeedsAttention *project.NeedsAttention `json:"needs_attention"`
}

type wireRun struct {
	RunID     string   `json:"run_id"`
	Status    string   `json:"status"`
	EndReason *string  `json:"end_reason"`
	EndedAt   *string  `json:"ended_at"`
	EndDetail *string  `json:"end_detail"`
	SpentUSD  *float64 `json:"spent_usd"`
}

type wireDispatch struct {
	TaskID  string `json:"task_id"`
	Stalled *bool  `json:"stalled"`
	Looping *bool  `json:"looping"`
}

func readNow(t *testing.T, s *Server) wireNow {
	t.Helper()
	resp := get(t, s, "/api/now")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/now = %d, want 200", resp.StatusCode)
	}
	var got wireNow
	decode(t, resp, &got)
	return got
}

const (
	runStart = "2026-09-16T10:00:00Z"
	runLast  = "2026-09-16T10:50:00Z"
	runEnd   = "2026-09-16T11:00:00Z"
	// goneProcess is a pid no process has.
	goneProcess = 1 << 30
)

// ended is a run's end as its events say it.
func ended(eventType string, extra map[string]any) state.RunEnd {
	e := event(eventType, runEnd, extra)
	return state.RunEnd{Event: &e, LastTS: runEnd}
}

// str is the value of an optional key, "(absent)" when the JSON has no such
// key, which "" is not.
func str(s *string) string {
	if s == nil {
		return "(absent)"
	}
	return *s
}

// TestNowSaysHowARunEnded: status stays live or ended, and how a run ended
// goes beside it (D2, D4).
func TestNowSaysHowARunEnded(t *testing.T) {
	const absent = "(absent)"
	tests := []struct {
		name                               string
		pid                                int
		end                                state.RunEnd
		status, reason, endedAt, endDetail string
	}{
		{"finished", goneProcess, ended("run_ended", map[string]any{"reason": "finished", "detail": ""}),
			"ended", "finished", runEnd, absent},
		{"stopped", goneProcess, ended("run_ended", map[string]any{"reason": "stopped", "detail": "signal: interrupt"}),
			"ended", "stopped", runEnd, "signal: interrupt"},
		{"stuck", goneProcess, ended("run_ended", map[string]any{"reason": "stuck", "detail": "no route for T-1"}),
			"ended", "stuck", runEnd, "no route for T-1"},
		{"failed", goneProcess, ended("run_ended", map[string]any{"reason": "failed", "detail": "disk full"}),
			"ended", "failed", runEnd, "disk full"},
		{"an older orch's finished run", 0, ended("sprint_done", nil),
			"ended", "finished", runEnd, absent},
		{"its process is gone and it never said", goneProcess, state.RunEnd{LastTS: runLast},
			"ended", "died", runLast, absent},
		{"nothing says how it ended", 0, state.RunEnd{LastTS: runLast},
			"ended", absent, absent, absent},
		{"a reason this orch does not know", goneProcess, ended("run_ended", map[string]any{"reason": "paused", "detail": "later"}),
			"ended", absent, runEnd, "later"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeState{
				runs:    []state.Run{{RunID: "run-1", StartedAt: runStart, UpdatedAt: runStart, Mode: "auto", Status: "live", ParentPID: tt.pid}},
				runEnds: map[string]state.RunEnd{"run-1": tt.end},
			}
			run := readNow(t, newReadServer(t, f)).Run
			if run == nil {
				t.Fatal("run = null")
			}
			if run.Status != tt.status || str(run.EndReason) != tt.reason || str(run.EndedAt) != tt.endedAt || str(run.EndDetail) != tt.endDetail {
				t.Errorf("status %q, end_reason %q, ended_at %q, end_detail %q; want %q, %q, %q, %q",
					run.Status, str(run.EndReason), str(run.EndedAt), str(run.EndDetail), tt.status, tt.reason, tt.endedAt, tt.endDetail)
			}
		})
	}
}

// A run that died with work left is the first thing the page says.
func TestNowARunThatDiedNeedsAttention(t *testing.T) {
	f := &fakeState{
		runs:    []state.Run{{RunID: "run-1", StartedAt: runStart, Mode: "auto", Status: "live", ParentPID: goneProcess}},
		runEnds: map[string]state.RunEnd{"run-1": {LastTS: runLast}},
	}
	got := readNow(t, newReadServer(t, f)).NeedsAttention
	if got == nil || got.Total != 2 || len(got.Items) != 2 {
		t.Fatalf("needs_attention = %+v, want the run and T-3, which tasks.json blocks", got)
	}
	if want := (project.AttentionItem{Reason: project.AttentionRunDied, Since: runLast}); got.Items[0] != want {
		t.Errorf("items[0] = %+v, want %+v", got.Items[0], want)
	}
	if got.Items[1].TaskID != "T-3" {
		t.Errorf("items[1] = %+v, want T-3", got.Items[1])
	}
}

// An empty list says that nothing needs a person, so it is a list, not null.
func TestNowWithNothingToAttendAnswersAnEmptyList(t *testing.T) {
	s := newReadServer(t, &fakeState{runsErr: state.ErrNoRuns, tasks: []state.TaskRuntime{{ID: "T-3", Status: model.StatusTodo}}})
	got := readNow(t, s).NeedsAttention
	if got == nil || got.Items == nil || len(got.Items) != 0 || got.Total != 0 {
		t.Errorf("needs_attention = %+v, want {items: [], total: 0}", got)
	}
}

// TestNowReadsTheRunWithoutItsLock: this page is polled, and the shared flock
// it used to take for an instant could make a starting run refuse. A held
// flock with nobody named in the file is no evidence of a run, so a run read
// as live here would be one read off the flock.
func TestNowReadsTheRunWithoutItsLock(t *testing.T) {
	f := &fakeState{runs: []state.Run{{RunID: "run-1", StartedAt: runStart, Mode: "auto", Status: "live"}}}
	s := newReadServer(t, f)
	stateDir := s.paths.StateDir()

	holder := lockRunFile(t, stateDir)
	if run := readNow(t, s).Run; run == nil || run.Status != "ended" {
		t.Errorf("run = %+v, want ended: only the flock says otherwise", run)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	readNow(t, s)
	lockRunFile(t, stateDir) // still free to take
}

// TestNowSaysWhatTheRunSpent: the spend rows dated inside the run, a failed
// attempt's and a local review's included — no event carries their cost.
func TestNowSaysWhatTheRunSpent(t *testing.T) {
	spends := []state.Spend{
		spend("claude-sonnet-4-6", 10, 10, 100, "2026-09-16T09:59:59Z", "T-1"), // the run before
		spend("claude-sonnet-4-6", 10, 10, 0.5, runStart, "T-1"),               // a failed attempt
		spend("claude-sonnet-4-6", 10, 10, 1, "2026-09-16T10:20:00Z", "T-1"),   // the one that worked
		spend("gpt-5", 1_000_000, 0, 0, runEnd, "T-1"),                         // a review the CLI did not price: $2.50
		spend("claude-sonnet-4-6", 10, 10, 200, "2026-09-16T11:00:01Z", "T-1"), // after it
	}
	finished := ended("run_ended", map[string]any{"reason": "finished"})
	for _, tt := range []struct {
		name  string
		start string
		end   state.RunEnd
		err   error
		want  *float64
	}{
		{"an ended run", runStart, finished, nil, new(4.0)},
		{"a run nothing says the end of, up to its last event", runStart, state.RunEnd{LastTS: runLast}, nil, new(1.5)},
		{"a run with no event", runStart, state.RunEnd{}, nil, nil},
		{"nothing spent", "2026-09-16T12:00:00Z", state.RunEnd{LastTS: "2026-09-16T12:10:00Z"}, nil, new(0.0)},
		{"a failed read", runStart, finished, errBoom, nil},
		{"a start that cannot be read", "yesterday", finished, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeState{
				spends: spends, spendErr: tt.err, runEnds: map[string]state.RunEnd{"run-1": tt.end},
				runs: []state.Run{{RunID: "run-1", StartedAt: tt.start, Mode: "auto", Status: "live"}},
			}
			run := readNow(t, newReadServer(t, f)).Run
			if run == nil {
				t.Fatal("run = null")
			}
			if (run.SpentUSD == nil) != (tt.want == nil) || (tt.want != nil && *run.SpentUSD != *tt.want) {
				t.Errorf("spent_usd = %s, want %s", usd(run.SpentUSD), usd(tt.want))
			}
		})
	}
}

// A live run is counted up to now, not up to its last event.
func TestNowCountsALiveRunUpToNow(t *testing.T) {
	start := time.Now()
	run := readNow(t, newReadServer(t, &fakeState{
		spends: []state.Spend{
			spend("claude-sonnet-4-6", 10, 10, 100, state.FormatTS(start.Add(-time.Hour)), "T-1"),
			spend("claude-sonnet-4-6", 10, 10, 0.5, state.FormatTS(start), "T-1"),
			spend("claude-sonnet-4-6", 10, 10, 1, state.FormatTS(start.Add(time.Minute)), "T-1"),
		},
		runs:    []state.Run{{RunID: "run-1", StartedAt: state.FormatTS(start), Mode: "auto", Status: "live", ParentPID: os.Getpid()}},
		runEnds: map[string]state.RunEnd{"run-1": {LastTS: state.FormatTS(start)}},
	})).Run
	if run == nil || run.Status != "live" || run.SpentUSD == nil || *run.SpentUSD != 1.5 {
		t.Errorf("run = %+v, want a live one that spent 1.5", run)
	}
}

// aRun is a real database whose latest run is run: StartRun always writes one
// of this process, which is alive.
type aRun struct {
	*state.SQLite
	run state.Run
}

func (a aRun) LatestRun(context.Context) (state.Run, error) { return a.run, nil }

// The page shows what the run spent above the same run's receipt.
func TestNowAndTheReceiptGiveARunOneCost(t *testing.T) {
	ev := func(eventType, ts string, extra map[string]any) state.Event {
		e := event(eventType, ts, extra)
		e.RunID, e.TaskID = "run-1", "T-1"
		return e
	}
	reason := func(r string) map[string]any { return map[string]any{"reason": r} }
	const after = "2026-09-16T11:30:00Z"
	dispatch := ev("dispatch", runStart, nil)
	for _, tt := range []struct {
		name   string
		pid    int
		events []state.Event
		want   float64
	}{
		{"finished", goneProcess, []state.Event{dispatch, ev("sprint_done", runEnd, nil), ev("run_ended", runEnd, reason("finished")), ev("success", after, nil)}, 3},
		{"stopped, and an agent it did not wait for ended later", goneProcess, []state.Event{dispatch, ev("run_ended", runEnd, reason("stopped")), ev("fail", after, nil)}, 7},
		{"died", goneProcess, []state.Event{dispatch, ev("success", runLast, nil)}, 1},
		{"nothing says how it ended", 0, []state.Event{dispatch, ev("success", runLast, nil)}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			db, _, err := state.Open(ctx, filepath.Join(root, "orch.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			b := state.NewSQLite(db, "demo", root)
			if err := b.StartRun(ctx, "run-1", "auto"); err != nil {
				t.Fatal(err)
			}
			for _, e := range tt.events {
				if err := b.AppendEvent(ctx, "run-1", e); err != nil {
					t.Fatal(err)
				}
			}
			for ts, cost := range map[string]float64{"2026-09-16T10:20:00Z": 1, runEnd: 2, after: 4, "2026-09-16T12:00:00Z": 8} {
				if err := b.RecordSpend(ctx, spend("claude-sonnet-4-6", 10, 10, cost, ts, "T-1")); err != nil {
					t.Fatal(err)
				}
			}
			s := newReadServer(t, aRun{b, state.Run{RunID: "run-1", StartedAt: runStart, Mode: "auto", Status: "live", ParentPID: tt.pid}})

			var got receiptPayload
			decode(t, get(t, s, "/api/receipt?run=run-1"), &got)
			if got.Receipt == nil || got.Receipt.TotalCostUSD != tt.want {
				t.Fatalf("receipt = %+v, want a cost of %v", got.Receipt, tt.want)
			}
			if run := readNow(t, s).Run; run == nil || run.SpentUSD == nil || *run.SpentUSD != tt.want {
				t.Errorf("/api/now = %+v, want a cost of %v, as in the receipt", run, tt.want)
			}
		})
	}
}

func usd(v *float64) string {
	if v == nil {
		return "(absent)"
	}
	return fmt.Sprint(*v)
}

// TestALoopingAgentIsShownWhereTheOperatorLooks: agent_looping reached the
// log and no page.
func TestALoopingAgentIsShownWhereTheOperatorLooks(t *testing.T) {
	const why = "it made the same call 5 times in its last 20: Read a.go"
	looping := event("agent_looping", "2026-09-16T10:20:00Z", map[string]any{"reason": why})
	resumed := event("agent_resumed", "2026-09-16T10:25:00Z", nil)
	// Edits of one file: on record, and no loop (project.IsLoop).
	vague := event("agent_looping", "2026-09-16T10:20:00Z", map[string]any{"reason": "it made the same call 5 times in its last 20: Edit a.go", "vague": true})
	for _, tt := range []struct {
		name   string
		events []state.Event
		want   bool
	}{
		{"looping last", []state.Event{looping}, true},
		{"a call that may be ordinary work", []state.Event{vague}, false},
		{"resumed after", []state.Event{looping, resumed}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.events {
				tt.events[i].TaskID = "T-1"
			}
			f := &fakeState{
				tasks:      []state.TaskRuntime{{ID: "T-1", Status: model.StatusInProgress}},
				events:     tt.events,
				lastEvents: map[string]state.Event{"T-1": tt.events[len(tt.events)-1]},
				runs:       []state.Run{{RunID: "run-1", StartedAt: runStart, Mode: "auto", Status: "live"}},
				inFlight:   []state.Dispatch{{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: runStart, Attempt: 1}},
			}
			s := newReadServer(t, f)

			now := readNow(t, s)
			if len(now.Working) != 1 || now.Working[0].Looping == nil || *now.Working[0].Looping != tt.want {
				t.Errorf("working = %+v, want T-1 with looping %v", now.Working, tt.want)
			} else if st := now.Working[0].Stalled; st == nil || *st {
				t.Error("a looping agent is shown stalled")
			}
			item := project.AttentionItem{TaskID: "T-1", Title: "Scaffold", Reason: project.AttentionLooping, Since: looping.TS, Detail: why}
			ofT1 := func(i project.AttentionItem) bool { return i.TaskID == "T-1" }
			if now.NeedsAttention == nil || slices.Contains(now.NeedsAttention.Items, item) != tt.want || slices.ContainsFunc(now.NeedsAttention.Items, ofT1) != tt.want {
				t.Errorf("needs_attention = %+v, want T-1 looping in it: %v", now.NeedsAttention, tt.want)
			}

			var task struct {
				Looping *bool `json:"looping"`
			}
			decode(t, get(t, s, "/api/task/T-1"), &task)
			if (task.Looping != nil) != tt.want || (tt.want && !*task.Looping) {
				t.Errorf("the task says looping: %v, want it there only while true (%v)", task.Looping != nil, tt.want)
			}
		})
	}
}

// A project that has never run answers null and empty lists — the SPA maps
// over them — rather than an error.
func TestNowOnAProjectThatNeverRan(t *testing.T) {
	s := newReadServer(t, &fakeState{runsErr: state.ErrNoRuns, tasks: []state.TaskRuntime{{ID: "T-3", Status: model.StatusTodo}}})

	var got nowPayload
	decode(t, get(t, s, "/api/now"), &got)
	if got.Run != nil {
		t.Errorf("run = %+v, want null", got.Run)
	}
	if got.Working == nil || got.Attention == nil || got.WaitingForBudget == nil {
		t.Errorf("working/attention/waiting must be [] not null: %+v", got)
	}
	// No concurrency cap in config.yaml: the slots are the default `orch run`
	// enforces, not a blank.
	if got.Slots.Max != 6 {
		t.Errorf("slots.max = %d, want the default global_max 6", got.Slots.Max)
	}
}

func TestNowReportsReadFailures(t *testing.T) {
	boom := errors.New("database is locked")
	for _, f := range []*fakeState{
		{runsErr: boom},
		{inFlightErr: boom},
		{runEndErr: boom, runs: []state.Run{{RunID: "run-1", StartedAt: runStart}}},
		{tasksErr: boom},
	} {
		if resp := get(t, newReadServer(t, f), "/api/now"); resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("state %+v: status = %d, want 500", f, resp.StatusCode)
		}
	}
}

// /api/now is the operator's console: a stakeholder token does not reach it.
func TestNowIsGated(t *testing.T) {
	s := newGatedServer(t, &fakeState{})
	if resp := get(t, s, "/api/now"); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", resp.StatusCode)
	}
	if resp := get(t, s, "/api/now?token=test-token-stakeholder"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("stakeholder token: status = %d, want 403", resp.StatusCode)
	}
}

// Against the demo project, read through the real SQLite backend: three agents
// working, a live run, and the blocked tasks asking for attention.
func TestNowAgainstTheDemoProject(t *testing.T) {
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

	s, err := New(cfg(ProfileOperator, ""), Options{
		Static: spaHandler(t),
		State:  state.NewSQLite(db, paths.ID, paths.Root),
		Paths:  paths,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var got nowPayload
	decode(t, get(t, s, "/api/now"), &got)
	if got.Run == nil || got.Run.Status != "live" {
		t.Errorf("run = %+v, want the demo's live run", got.Run)
	}
	if len(got.Working) != 3 {
		t.Errorf("working = %d dispatches, want the demo's 3", len(got.Working))
	}
	for _, w := range got.Working {
		if w.Title == "" || w.Title == w.TaskID || w.Provider == "" || w.StartedAt == "" {
			t.Errorf("working row missing its task or dispatch fields: %+v", w)
		}
	}
	if len(got.Attention) != 2 {
		t.Errorf("attention = %d, want the demo's 2 blocked tasks", len(got.Attention))
	}
}

// The route's own reader of the log hands the paused servers on.
func TestNowListsAPausedServer(t *testing.T) {
	now := state.FormatTS(time.Now())
	paused := event("route_paused", now, map[string]any{
		"server": "http://127.0.0.1:8080", "routes": []any{"pi/a"}, "reason": "down",
	})
	paused.TaskID, paused.RunID = "T-1", "run-1"
	f := &fakeState{
		tasks:        []state.TaskRuntime{{ID: "T-1", Status: model.StatusTodo}},
		serverEvents: []state.Event{paused},
		runs:         []state.Run{{RunID: "run-1", StartedAt: now, Mode: "auto", Status: "live", ParentPID: os.Getpid()}},
	}
	got := readNow(t, newReadServer(t, f)).NeedsAttention
	want := project.AttentionItem{TaskID: "T-1", Title: "Scaffold", Reason: project.AttentionServerDown, Since: now,
		Detail: "http://127.0.0.1:8080 (down): pi/a"}
	if got == nil || !slices.Contains(got.Items, want) {
		t.Errorf("needs_attention = %+v, want %+v in it", got, want)
	}
}

// working[] says who has the task now, beside the model tasks.json names.
func TestNowSaysWhoHasTheTaskNow(t *testing.T) {
	for _, tt := range handoverCases {
		t.Run(tt.name, func(t *testing.T) {
			s := newReadServer(t, &fakeState{
				events:   tt.events,
				inFlight: []state.Dispatch{{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: runStart, Attempt: 1}},
			})
			var got struct {
				Working []map[string]any `json:"working"`
			}
			decode(t, get(t, s, "/api/now"), &got)
			if len(got.Working) != 1 {
				t.Fatalf("working = %v, want T-1", got.Working)
			}
			checkHandover(t, "working", got.Working[0], tt.want)
			if got.Working[0]["model"] != "claude/sonnet" {
				t.Errorf("model = %v, want the one in tasks.json", got.Working[0]["model"])
			}
		})
	}
}

// Who orch hands a task to is the operator's plan, like its size: a client on
// the portal gets no route from it.
func TestAClientGetsNoHandover(t *testing.T) {
	s := newReadServer(t, &fakeState{
		events:   []state.Event{handedOver()},
		inFlight: []state.Dispatch{{RunID: "run-1", TaskID: "T-1", Backend: "claude", StartedAt: runStart, Attempt: 1}},
	})
	for name, call := range map[string]struct {
		path    string
		handler http.HandlerFunc
	}{
		"list":   {"/api/tasks", s.handleTasks},
		"detail": {"/api/task/T-1", s.handleTaskDetail},
		"now":    {"/api/now", s.handleNow},
	} {
		req := httptest.NewRequest(http.MethodGet, call.path, nil)
		req.SetPathValue("task_id", "T-1")
		req = req.WithContext(context.WithValue(req.Context(), portalViewKey{}, true))
		rec := httptest.NewRecorder()
		call.handler(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, `"T-1"`) {
			t.Fatalf("%s = %d %s", name, rec.Code, body)
		}
		if strings.Contains(body, `"handover"`) || strings.Contains(body, "claude/opus") {
			t.Errorf("%s: the client got the hand-over: %s", name, body)
		}
	}
}
