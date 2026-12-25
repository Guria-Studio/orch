package project

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// olderRecordSlack is how much younger than its dispatch a process may be and
// still be it: the row's time is the spawn's, to the second, on a busy machine.
const olderRecordSlack = time.Minute

// DispatchAlive reports whether a dispatch row's process is still the
// dispatch: its PID is alive and, when the start time was recorded, started
// when the dispatch's did.
func DispatchAlive(d state.Dispatch) bool {
	return PIDAlive(d.PID) && !PIDReused(d)
}

// PIDReused reports whether the live process under a dispatch row's PID
// started at another time than the dispatch's: the PID was reused after a
// crash. Without a recorded or readable start time it cannot tell, and says
// no — the PID-only check stands.
//
// A start time an older orch recorded cannot be compared (ProcStartComparable).
// Such a row is reused only when the process is well younger than the
// dispatch, which the row also dates.
func PIDReused(row state.Dispatch) bool {
	if row.ProcStart == "" {
		return false
	}
	if !ProcStartComparable(row.ProcStart) {
		started, ok := ProcStartTime(row.PID)
		at, dated := state.ParseTS(row.StartedAt)
		return ok && dated && started.After(at.Add(olderRecordSlack))
	}
	now := ProcStart(row.PID)
	return now != "" && now != row.ProcStart
}

// ReadRunLock is the pid and start time an `orch run` wrote into its run lock
// (internal/engine/runlock.go: "pid=N\nstarted=T\n"); 0 and "" when absent.
// It reads the file and takes no flock.
func ReadRunLock(stateDir string) (pid int, started string) {
	b, err := os.ReadFile(filepath.Join(stateDir, RunLockFile)) // #nosec G304 -- the project's own state dir
	if err != nil {
		return 0, ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "pid":
			if n, err := strconv.Atoi(value); err == nil {
				pid = n
			}
		case "started":
			started = value
		}
	}
	return pid, started
}

// RunLockSkew is how far a process may seem to have started after the time it
// wrote down as a run (into the lock, or the run's row): that time is whole
// seconds (RFC 3339), and Linux's boot time is too.
const RunLockSkew = 2 * time.Second
