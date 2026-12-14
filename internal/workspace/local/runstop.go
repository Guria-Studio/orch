package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Stop is run.stop {root, now} (arch 002, C10 *Stop*; FR-38).
//
// The run is whoever holds the project's run lock, however it was started:
// by run.start, in tmux, by a service. Stop reads the pid the holder wrote
// into the lock file (internal/engine/runlock.go), checks the lock is held
// (project.RunLockHeld) and that the live process under that pid is the one
// that took it, then sends that one pid SIGTERM: `orch run` stops
// dispatching and drains (internal/engine/runner.go). A second SIGTERM
// kills its agents; that is what now asks for. Stop without now on a run it
// already signalled sends nothing more, so a repeated Stop never turns into
// Stop now.
//
// The process is the run when its start time matches: the one run.start
// recorded in run.json for that pid, when there is one, or else not after
// the time the holder wrote into the lock (a reused pid started after the
// run that wrote it). A start time that does not match, or cannot be read,
// is not signalled: run.not_running. Only the pid is signalled, never a
// process group: the run's agents are in groups of their own, which the
// run ends itself.
//
// No held lock is run.not_running. The answer is the run's state after the
// signal: running, draining, with the pid and start time from the lock.
func (r *Runs) Stop(ctx context.Context, root string, now bool) (workspace.RunState, error) {
	stateDir, id, err := r.projectState(ctx, root)
	if err != nil {
		return workspace.RunState{}, err
	}
	lockPath := filepath.Join(stateDir, project.RunLockFile)

	r.mu.Lock() // as Start: a stop and a start never interleave
	defer r.mu.Unlock()
	if !project.RunLockHeld(stateDir) {
		return workspace.RunState{}, ErrRunNotRunning("no orch run holds this project's lock")
	}
	pid, started := readLockFile(lockPath)
	if pid <= 1 || pid == os.Getpid() {
		return workspace.RunState{}, ErrRunNotRunning("the run lock names no process to signal")
	}
	var rec *RunJSON
	if r.opts.Home != "" {
		if got, err := ReadRunJSON(filepath.Join(RunsDir(r.opts.Home), id)); err == nil && got.PID == pid {
			rec = &got
		}
	}
	if !isTheRun(pid, started, rec) {
		return workspace.RunState{}, ErrRunNotRunning("pid " + strconv.Itoa(pid) + " is no longer the run that took the lock")
	}

	key := stopKey{stateDir: stateDir, pid: pid, started: started}
	if now || !r.signalled[key] {
		if err := signalPID(pid, syscall.SIGTERM); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return workspace.RunState{}, ErrRunNotRunning("the run ended before it was signalled")
			}
			return workspace.RunState{}, workspace.NewCoded("remote.protocol", "run.stop: signal pid "+strconv.Itoa(pid)+": "+err.Error(), "detail", "signal")
		}
		if r.signalled == nil {
			r.signalled = map[stopKey]bool{}
		}
		for k := range r.signalled { // one entry per project: the run it last signalled
			if k.stateDir == stateDir && k != key {
				delete(r.signalled, k)
			}
		}
		r.signalled[key] = true
	}

	state := workspace.RunState{Running: true, PID: pid, Started: started}
	if rec != nil {
		state.Log = rec.Log
	}
	return state, nil
}

// signalPID sends one process, never a group, a signal: syscall.Kill with
// a pid above 1 (Stop checks). A test counts what is sent through it.
var signalPID = syscall.Kill

// stopKey is a run Stop signalled: the project and the lock's holder.
type stopKey struct {
	stateDir, started string
	pid               int
}

// ErrRunNotRunning is run.not_running: no run to stop.
func ErrRunNotRunning(why string) error {
	return workspace.NewCoded("run.not_running", "no orch run is running on this project: "+why)
}

// projectState is root's state directory and project id, root admitted and
// an orch project: the same resolution `orch run --project-root <root>`
// makes, so the lock looked at is the one it holds.
func (r *Runs) projectState(ctx context.Context, root string) (stateDir, id string, err error) {
	rt, err := Admit(ctx, r.opts.Roots, root)
	if err != nil {
		return "", "", err
	}
	fi, err := rt.Stat(".orchestrator")
	_ = rt.Close()
	if err != nil || !fi.IsDir() {
		return "", "", errNotAProject(root)
	}
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return "", "", workspace.NewCoded("remote.protocol", "run.stop: "+err.Error(), "detail", "paths")
	}
	return paths.StateDir(), paths.ID, nil
}

// lockSkew is how far a process may seem to have started after the time it
// wrote into the lock: that time is whole seconds (RFC 3339), and Linux's
// boot time is too.
const lockSkew = 2 * time.Second

// isTheRun reports whether the live process pid is the run that took the
// lock: its start time is the one run.start recorded for it (rec, when
// non-nil and recorded), or else not after the lock's started time.
func isTheRun(pid int, started string, rec *RunJSON) bool {
	if rec != nil && rec.ProcStart != "" {
		now := project.ProcStart(pid)
		return now != "" && now == rec.ProcStart
	}
	locked, err := time.Parse(time.RFC3339, started)
	if err != nil {
		return false
	}
	t, ok := procStartTime(pid)
	return ok && !t.After(locked.Add(lockSkew))
}

// procStartTime is when process pid started, as a time: from /proc on
// Linux, from `ps -o lstart=` on macOS.
func procStartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		return linuxStartTime(string(b))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)) // #nosec G204 -- ps with a numeric pid
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, false
	}
	// "Mon Dec  1 10:00:00 2026", local time; fields drop the day's padding.
	t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(string(out)), " "), time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// clockTicks is Linux's USER_HZ, the unit of /proc/<pid>/stat's starttime:
// 100 on every architecture orch targets.
const clockTicks = 100

// linuxStartTime is the start time in a /proc/<pid>/stat line: starttime
// (field 22, ticks since boot) after /proc/stat's btime.
func linuxStartTime(stat string) (time.Time, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return time.Time{}, false
	}
	f := strings.Fields(stat[i+1:])
	if len(f) < 20 {
		return time.Time{}, false
	}
	ticks, err := strconv.ParseInt(f[19], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			boot, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return time.Time{}, false
			}
			return time.Unix(boot, 0).Add(time.Duration(ticks) * time.Second / clockTicks), true
		}
	}
	return time.Time{}, false
}
