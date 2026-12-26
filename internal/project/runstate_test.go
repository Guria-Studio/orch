package project

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

const (
	runStartTS = "2026-09-20T10:00:00Z"
	lastTS     = "2026-09-20T10:30:00Z"
	endTS      = "2026-09-20T10:31:00Z"
)

var runStart = time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)

// judged is the RunInfo of a run "r1" in state st.
func judged(st string, mutate ...func(*RunInfo)) RunInfo {
	info := RunInfo{RunID: "r1", StartedAt: runStartTS, UpdatedAt: runStartTS, Mode: "auto", State: st}
	for _, m := range mutate {
		m(&info)
	}
	return info
}

func endedAt(ts string) func(*RunInfo) { return func(i *RunInfo) { i.EndedAt = ts } }

func runEnded(reason, detail string) RunEnd {
	return RunEnd{LastTS: endTS, Event: &state.Event{
		EventType: "run_ended", TS: endTS,
		Extra: map[string]any{"reason": reason, "detail": detail},
	}}
}

// procs is a process table: a pid in it is alive, with that start time (zero
// for one that cannot be read).
type procs map[int]time.Time

func (p procs) probe(pid int) (bool, time.Time) {
	started, ok := p[pid]
	return ok, started
}

func TestJudgeRun(t *testing.T) {
	const own, other = 100, 200
	open := RunEnd{LastTS: lastTS}
	older := runStart.Add(-time.Second)
	lockNow := runStart.Add(-2 * time.Second).Format(time.RFC3339)
	alive := func(d Dispatch) bool { return d.PID == own || d.PID == other }
	died := judged(RunDied, endedAt(lastTS))

	cases := []struct {
		name      string
		parentPID int
		status    string
		end       RunEnd
		ev        RunEvidence
		want      RunInfo
	}{
		{name: "run_ended finished", parentPID: own, end: runEnded("finished", ""),
			want: judged(RunFinished, endedAt(endTS))},
		{name: "run_ended stopped", parentPID: own, end: runEnded("stopped", "signal"),
			want: judged(RunStopped, endedAt(endTS), func(i *RunInfo) { i.Detail = "signal" })},
		{name: "run_ended stuck", parentPID: own, end: runEnded("stuck", "nothing is ready"),
			want: judged(RunStuck, endedAt(endTS), func(i *RunInfo) { i.Detail = "nothing is ready" })},
		{name: "run_ended failed", parentPID: own, end: runEnded("failed", "disk full"),
			want: judged(RunFailed, endedAt(endTS), func(i *RunInfo) { i.Detail = "disk full" })},
		{name: "unknown reason", parentPID: own, end: runEnded("paused", "later"),
			want: judged(RunEnded, endedAt(endTS), func(i *RunInfo) { i.Detail = "later" })},
		{name: "a reason that is not one of an event", parentPID: own, end: runEnded("live", ""),
			want: judged(RunEnded, endedAt(endTS))},
		{name: "sprint_done alone", parentPID: own,
			end:  RunEnd{LastTS: lastTS, Event: &state.Event{EventType: "sprint_done", TS: endTS}},
			want: judged(RunFinished, endedAt(endTS))},

		{name: "live pid", parentPID: own, end: open,
			ev: RunEvidence{Process: procs{own: older}.probe}, want: judged(RunLive)},
		{name: "live pid within the skew", parentPID: own, end: open,
			ev: RunEvidence{Process: procs{own: runStart.Add(RunLockSkew)}.probe}, want: judged(RunLive)},
		{name: "dead pid", parentPID: own, end: open,
			ev: RunEvidence{Process: procs{}.probe}, want: died},
		{name: "pid reused by a younger process", parentPID: own, end: open,
			ev: RunEvidence{Process: procs{own: runStart.Add(RunLockSkew + time.Second)}.probe}, want: died},
		{name: "live pid with no readable start time", parentPID: own, end: open,
			ev: RunEvidence{Process: procs{own: {}}.probe}, want: judged(RunLive)},
		{name: "the row's pid wins over the lock's", parentPID: own, end: open,
			ev: RunEvidence{LockPID: other, LockStarted: lockNow, Process: procs{other: older}.probe}, want: died},

		{name: "old row, lock names a live process", end: open,
			ev: RunEvidence{LockPID: own, LockStarted: lockNow, Process: procs{own: older}.probe}, want: judged(RunLive)},
		{name: "old row, lock names a dead process", end: open,
			ev: RunEvidence{LockPID: own, LockStarted: lockNow, Process: procs{}.probe}, want: died},
		{name: "old row, lock with no readable time", end: open,
			ev: RunEvidence{LockPID: own, Process: procs{own: older}.probe}, want: judged(RunLive)},
		{name: "old row, empty lock file", end: open,
			ev: RunEvidence{Process: procs{own: older}.probe}, want: judged(RunEnded)},
		{name: "old row, lock older than the run", end: open,
			ev: RunEvidence{LockPID: own, LockStarted: runStart.Add(-61 * time.Second).Format(time.RFC3339),
				Process: procs{own: older}.probe},
			want: judged(RunEnded)},

		{name: "old row, lock of a later run", end: open,
			ev: RunEvidence{LockPID: own, LockStarted: runStart.Add(24 * time.Hour).Format(time.RFC3339),
				Process: procs{own: runStart.Add(24 * time.Hour)}.probe},
			want: judged(RunEnded)},
		{name: "a row of the Python line whose process is gone", parentPID: own, status: "done", end: open,
			ev: RunEvidence{Process: procs{}.probe}, want: judged(RunEnded)},
		{name: "a row of the Python line whose pid was reused", parentPID: own, status: "done", end: open,
			ev: RunEvidence{Process: procs{own: runStart.Add(time.Hour)}.probe}, want: judged(RunEnded)},

		{name: "no pid and a live dispatch", end: open,
			ev: RunEvidence{Dispatches: []Dispatch{{RunID: "r1", PID: own}}}, want: judged(RunLive)},
		{name: "no pid and a dead dispatch", end: open,
			ev: RunEvidence{Dispatches: []Dispatch{{RunID: "r1", PID: 1}}}, want: judged(RunEnded)},
		{name: "another run's live dispatch", end: open,
			ev:   RunEvidence{Dispatches: []Dispatch{{RunID: "r0", PID: other}}},
			want: judged(RunEnded, func(i *RunInfo) { i.OthersLive = true })},
		{name: "another run's live dispatch after this one ended", parentPID: own, end: runEnded("finished", ""),
			ev:   RunEvidence{Dispatches: []Dispatch{{RunID: "r0", PID: other}}},
			want: judged(RunFinished, endedAt(endTS), func(i *RunInfo) { i.OthersLive = true })},
		{name: "another run's dead dispatch", parentPID: own, end: runEnded("finished", ""),
			ev:   RunEvidence{Dispatches: []Dispatch{{RunID: "r0", PID: 1}}},
			want: judged(RunFinished, endedAt(endTS))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.ev.Process == nil {
				c.ev.Process = func(pid int) (bool, time.Time) {
					t.Errorf("probed process %d", pid)
					return false, time.Time{}
				}
			}
			c.ev.Alive = alive
			run := Run{RunID: "r1", StartedAt: runStartTS, UpdatedAt: runStartTS, Mode: "auto", ParentPID: c.parentPID, Status: c.status}
			if got := JudgeRun(run, c.end, c.ev); !reflect.DeepEqual(got, c.want) {
				t.Errorf("JudgeRun = %+v, want %+v", got, c.want)
			}
		})
	}
}

// An ended run is answered from its events: nothing of its own is probed.
func TestJudgeRunProbesNothingOfAnEndedRun(t *testing.T) {
	ev := RunEvidence{
		LockPID:    100,
		Dispatches: []Dispatch{{RunID: "r1", PID: 100}},
		Process: func(pid int) (bool, time.Time) {
			t.Errorf("probed process %d", pid)
			return true, time.Time{}
		},
		Alive: func(d Dispatch) bool {
			t.Errorf("probed dispatch %+v", d)
			return true
		},
	}
	JudgeRun(Run{RunID: "r1", StartedAt: runStartTS, ParentPID: 100}, runEnded("finished", ""), ev)
}

// One rule for every client: a run is live or ended, how it ended goes beside
// "ended" only, and with --task-locks an agent of another run keeps it live.
func TestRunOnTheWire(t *testing.T) {
	ended := func(reason, at, detail string) RunWire {
		return RunWire{RunID: "r1", Status: "ended", Mode: "auto", StartedAt: runStartTS, UpdatedAt: runStartTS,
			EndReason: reason, EndedAt: at, EndDetail: detail}
	}
	live := RunWire{RunID: "r1", Status: "live", Mode: "auto", StartedAt: runStartTS, UpdatedAt: runStartTS}
	detail := func(d string) func(*RunInfo) { return func(i *RunInfo) { i.Detail = d } }
	others := func(i *RunInfo) { i.OthersLive = true }
	for _, c := range []struct {
		name string
		run  RunInfo
		want RunWire
	}{
		{"live", judged(RunLive), live},
		{"live beside another", judged(RunLive, others), live},
		{"finished", judged(RunFinished, endedAt(endTS)), ended("finished", endTS, "")},
		{"stopped", judged(RunStopped, endedAt(endTS), detail("signal: interrupt")), ended("stopped", endTS, "signal: interrupt")},
		{"stuck", judged(RunStuck, endedAt(endTS), detail("no route")), ended("stuck", endTS, "no route")},
		{"failed", judged(RunFailed, endedAt(endTS), detail("disk full")), ended("failed", endTS, "disk full")},
		{"died", judged(RunDied, endedAt(lastTS)), ended("died", lastTS, "")},
		{"over, and nothing says how", judged(RunEnded), ended("", "", "")},
		{"stopped while another run works", judged(RunStopped, endedAt(endTS), detail("signal: interrupt"), others), live},
		{"died while another run works", judged(RunDied, endedAt(lastTS), others), live},
	} {
		if got := c.run.OnTheWire(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// runDB is a real, empty database in a temporary folder.
func runDB(t *testing.T) (*state.SQLite, string) {
	t.Helper()
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	db, _, err := state.Open(context.Background(), filepath.Join(stateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return state.NewSQLite(db, "p", root), stateDir
}

func readRun(t *testing.T, r RunInfoReader, stateDir string) *RunInfo {
	t.Helper()
	got, err := ReadRun(context.Background(), r, stateDir)
	if err != nil {
		t.Fatalf("ReadRun: %v", err)
	}
	return got
}

func TestReadRun(t *testing.T) {
	ctx := context.Background()
	b, stateDir := runDB(t)

	if got := readRun(t, b, stateDir); got != nil {
		t.Fatalf("a project that never ran: %+v, want nil", got)
	}
	if err := b.StartRun(ctx, "r1", "auto"); err != nil {
		t.Fatal(err)
	}
	if got := readRun(t, b, stateDir); got == nil || got.RunID != "r1" || got.State != RunLive {
		t.Fatalf("this process's run: %+v, want r1 live", got)
	}
	if err := b.AppendEvent(ctx, "r1", state.Event{
		RunID: "r1", EventType: "run_ended", TS: endTS,
		Extra: map[string]any{"reason": "stopped", "detail": "signal"},
	}); err != nil {
		t.Fatal(err)
	}
	got := readRun(t, b, stateDir)
	if got == nil || got.State != RunStopped || got.Detail != "signal" || got.EndedAt != endTS {
		t.Fatalf("after run_ended: %+v, want stopped at %s", got, endTS)
	}
}

// fakeRuns answers each RunEnd call with the next of ends, then the last.
type fakeRuns struct {
	run        state.Run
	ends       []RunEnd
	dispatches []Dispatch
}

func (f *fakeRuns) LatestRun(context.Context) (state.Run, error) { return f.run, nil }

func (f *fakeRuns) Runs(context.Context) ([]state.Run, error) { return []state.Run{f.run}, nil }

func (f *fakeRuns) RunEnd(context.Context, string) (RunEnd, error) {
	end := f.ends[0]
	if len(f.ends) > 1 {
		f.ends = f.ends[1:]
	}
	return end, nil
}

func (f *fakeRuns) InFlightDispatches(context.Context) ([]Dispatch, error) { return f.dispatches, nil }

// A run that writes its end and exits between the two reads did not die.
func TestReadRunReadsTheEndAgainBeforeSayingItDied(t *testing.T) {
	const gone = 1 << 30
	f := &fakeRuns{
		run:  state.Run{RunID: "r1", StartedAt: runStartTS, ParentPID: gone},
		ends: []RunEnd{{LastTS: lastTS}, runEnded("finished", "")},
	}
	if got := readRun(t, f, t.TempDir()); got.State != RunFinished {
		t.Errorf("State = %q, want %q", got.State, RunFinished)
	}
}

func TestReadRunDoesNotTouchTheRunLock(t *testing.T) {
	stateDir := t.TempDir()
	path := filepath.Join(stateDir, RunLockFile)
	body := "pid=" + strconv.Itoa(os.Getpid()) + "\nstarted=" + time.Now().UTC().Format(time.RFC3339) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := func() *os.File {
		t.Helper()
		f, err := os.OpenFile(path, os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatalf("exclusive flock: %v", err)
		}
		return f
	}
	// An old row: the pid comes from the lock file.
	f := &fakeRuns{
		run:  state.Run{RunID: "r1", StartedAt: state.FormatTS(time.Now())},
		ends: []RunEnd{{}},
	}

	holder := lock()
	if got := readRun(t, f, stateDir); got.State != RunLive {
		t.Errorf("under an exclusive flock: State = %q, want %q", got.State, RunLive)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	readRun(t, f, stateDir)
	if err := lock().Close(); err != nil {
		t.Fatal(err)
	}
}
