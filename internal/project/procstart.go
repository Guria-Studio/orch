package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// ProcStart is when process pid started, as the OS reports it (#541):
// /proc/<pid>/stat's starttime (clock ticks since boot) on Linux, `ps -o
// lstart=` elsewhere. Opaque, only ever compared for equality with itself;
// "" when it cannot be read.
func ProcStart(pid int) string {
	if pid <= 0 {
		return ""
	}
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		// The command name (field 2) is in parentheses and may hold spaces;
		// the fields after the last ')' start at field 3, so starttime, field
		// 22, is the 20th of them.
		s := string(b)
		if i := strings.LastIndexByte(s, ')'); i >= 0 {
			if f := strings.Fields(s[i+1:]); len(f) >= 20 {
				return f[19]
			}
		}
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// #nosec G204 -- ps with a numeric pid.
	out, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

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
func PIDReused(row state.Dispatch) bool {
	if row.ProcStart == "" {
		return false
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

// ProcStartTime is when process pid started, as a time: from /proc on
// Linux, from `ps -o lstart=` on macOS.
func ProcStartTime(pid int) (time.Time, bool) {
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
