package project

import (
	"context"
	"time"
)

// The states of a run (RunInfo.State).
const (
	RunLive     = "live"
	RunFinished = "finished"
	RunStopped  = "stopped"
	RunStuck    = "stuck"
	RunFailed   = "failed"
	// RunDied is a run whose process is gone and that never said how it ended.
	RunDied = "died"
	// RunEnded is a run that is over with nothing to say how: one of an older
	// orch.
	RunEnded = "ended"
)

// RunInfo is whether a run is live and, when it is not, how it ended.
type RunInfo struct {
	RunID     string
	StartedAt string
	UpdatedAt string
	Mode      string
	State     string
	// EndedAt is "" while the run is live, and when nothing says when it ended.
	EndedAt string
	Detail  string
	// OthersLive says an agent of another run is alive: with --task-locks
	// several runs work on one project, and the newest may end first.
	OthersLive bool
	// Others is the runs, beside this one, whose process is at work.
	Others []LiveRun
	// OnlySmall and StopAfterS are RunWire's.
	OnlySmall  bool
	StopAfterS int
}

// LiveRun names a run at work.
type LiveRun struct {
	RunID     string
	StartedAt string
}

// RunWire is a run as a client reads it: the same names and the same rule from
// the dashboard, the MCP server and `orch tui`.
type RunWire struct {
	RunID string `json:"run_id"`
	// Status is RunLive or RunEnded, as judged: the run's row says live for
	// ever, also for a run that crashed (#533).
	Status    string `json:"status"`
	Mode      string `json:"mode"`
	StartedAt string `json:"started_at"`
	UpdatedAt string `json:"updated_at"`
	// How the run ended, each absent when nothing says it, and all three while
	// Status is live. EndReason is finished, stopped, stuck, failed or died.
	EndReason string `json:"end_reason,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	EndDetail string `json:"end_detail,omitempty"`
	// OnlySmall and StopAfterS are the limits the run was started with
	// (--small, --stop-after), absent for a plain run.
	OnlySmall  bool `json:"only_small,omitempty"`
	StopAfterS int  `json:"stop_after_s,omitempty"`
}

// OnTheWire is i as a client reads it. It is live while an agent of another run
// works: with --task-locks the newest run may end first, and an end beside
// "live" would say two things about one project.
func (i RunInfo) OnTheWire() RunWire {
	w := RunWire{RunID: i.RunID, Status: RunLive, Mode: i.Mode, StartedAt: i.StartedAt, UpdatedAt: i.UpdatedAt,
		OnlySmall: i.OnlySmall, StopAfterS: i.StopAfterS}
	if i.State == RunLive || i.OthersLive {
		return w
	}
	w.Status, w.EndedAt, w.EndDetail = RunEnded, i.EndedAt, i.Detail
	if i.State != RunEnded {
		w.EndReason = i.State
	}
	return w
}

// RunEvidence is what a run is judged by, besides its row and its events.
type RunEvidence struct {
	// LockPID and LockStarted are what the run lock file says (ReadRunLock).
	LockPID     int
	LockStarted string
	// Process reports whether pid is alive and when it started, the zero time
	// when that cannot be read.
	Process func(pid int) (alive bool, started time.Time)
	// Dispatches are the project's in-flight dispatches, of every run.
	Dispatches []Dispatch
	// Alive reports whether a dispatch's agent is still running.
	Alive func(Dispatch) bool
}

// lockBeforeRun is how long before a run started its lock may have been taken.
// An older lock is another run's, and so is one taken after the run: an older
// orch took the lock before it wrote the row.
const lockBeforeRun = time.Minute

// JudgeRun says what state run is in. It is pure: it asks about processes only
// through ev, and about the run's own only when no event says how it ended.
// Where nothing proves a run is over, it is live.
func JudgeRun(run Run, end RunEnd, ev RunEvidence) RunInfo {
	info := RunInfo{RunID: run.RunID, StartedAt: run.StartedAt, UpdatedAt: run.UpdatedAt, Mode: run.Mode}
	info.OnlySmall, _ = end.Options["only_small"].(bool)
	if s, ok := end.Options["stop_after_s"].(float64); ok {
		info.StopAfterS = int(s)
	}
	for _, d := range ev.Dispatches {
		if d.RunID != run.RunID && ev.Alive(d) {
			info.OthersLive = true
			break
		}
	}

	if e := end.Event; e != nil {
		info.EndedAt = e.TS
		if e.EventType == "sprint_done" {
			info.State = RunFinished
			return info
		}
		info.Detail, _ = e.Extra["detail"].(string)
		switch reason, _ := e.Extra["reason"].(string); reason {
		case RunFinished, RunStopped, RunStuck, RunFailed:
			info.State = reason
		default:
			info.State = RunEnded
		}
		return info
	}

	startedAt, dated := ParseTS(run.StartedAt)
	pid := run.ParentPID
	if pid == 0 {
		// A row of an older orch: the lock file may name the process.
		locked, ok := ParseTS(ev.LockStarted)
		if !ok || !dated ||
			!locked.Before(startedAt.Add(-lockBeforeRun)) && !locked.After(startedAt.Add(RunLockSkew)) {
			pid = ev.LockPID
		}
	}

	if pid == 0 {
		info.State = RunEnded
		for _, d := range ev.Dispatches {
			if d.RunID == run.RunID && ev.Alive(d) {
				info.State = RunLive
				break
			}
		}
		return info
	}

	alive, procStarted := ev.Process(pid)
	// A process younger than the run is another one under a reused pid.
	if alive && (procStarted.IsZero() || !dated || !procStarted.After(startedAt.Add(RunLockSkew))) {
		info.State = RunLive
		return info
	}
	// Only the Python line wrote this status, with its pid and no end event.
	if run.Status == "done" {
		info.State = RunEnded
		return info
	}
	info.State = RunDied
	info.EndedAt = end.LastTS
	return info
}

// RunInfoReader is the slice of the backend ReadRun needs.
type RunInfoReader interface {
	RunReader
	// Runs is every run of the project.
	Runs(ctx context.Context) ([]Run, error)
	RunEnd(ctx context.Context, runID string) (RunEnd, error)
	InFlightDispatches(ctx context.Context) ([]Dispatch, error)
}

// ReadRun is the state of the project's latest run, nil when it never ran.
// stateDir is where the project's run lock is.
//
// It never calls RunLockHeld, and nothing that only looks at a run should:
// RunLockHeld takes a shared flock for an instant, and a run that asks for its
// exclusive one in that instant can refuse to start. The lock file is read
// without a flock, and the run's liveness comes from its pid.
//
// The pid is where this can be wrong. It means nothing for a run in a container
// or on another machine that shares the folder; and on Linux a clock set
// forward moves the start time of a process, which can make a live run read as
// younger than itself.
func ReadRun(ctx context.Context, r RunInfoReader, stateDir string) (*RunInfo, error) {
	run, ok, err := LatestRun(ctx, r)
	if err != nil || !ok {
		return nil, err
	}
	end, err := r.RunEnd(ctx, run.RunID)
	if err != nil {
		return nil, err
	}
	dispatches, err := r.InFlightDispatches(ctx)
	if err != nil {
		return nil, err
	}
	ev := RunEvidence{Process: probeProcess, Dispatches: dispatches, Alive: DispatchAlive}
	ev.LockPID, ev.LockStarted = ReadRunLock(stateDir)
	info := JudgeRun(run, end, ev)
	if info.State == RunDied {
		// The run may have written its end and exited after the events were
		// read; a process that is gone has written all it will.
		if end, err = r.RunEnd(ctx, run.RunID); err != nil {
			return nil, err
		}
		info = JudgeRun(run, end, ev)
	}
	if info.Others, err = otherLiveRuns(ctx, r, run.RunID, ev); err != nil {
		return nil, err
	}
	return &info, nil
}

// otherLiveRuns is which runs beside latest have their process at work. Only
// one that names a live pid is asked for its end, so the runs long over cost no
// query of their own.
func otherLiveRuns(ctx context.Context, r RunInfoReader, latest string, ev RunEvidence) ([]LiveRun, error) {
	runs, err := r.Runs(ctx)
	if err != nil {
		return nil, err
	}
	var out []LiveRun
	for _, run := range runs {
		if run.RunID == latest || run.ParentPID == 0 {
			continue
		}
		if alive, _ := ev.Process(run.ParentPID); !alive {
			continue
		}
		end, err := r.RunEnd(ctx, run.RunID)
		if err != nil {
			return nil, err
		}
		if JudgeRun(run, end, ev).State == RunLive {
			out = append(out, LiveRun{RunID: run.RunID, StartedAt: run.StartedAt})
		}
	}
	return out, nil
}

// probeProcess is RunEvidence.Process on this machine. The start time is asked
// only of a live pid.
func probeProcess(pid int) (bool, time.Time) {
	if !PIDAlive(pid) {
		return false, time.Time{}
	}
	started, _ := ProcStartTime(pid)
	return true, started
}
