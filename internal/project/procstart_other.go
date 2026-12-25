//go:build !darwin

package project

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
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

// DispatchProcStart is what the engine writes in a dispatch row's proc_start.
func DispatchProcStart(pid int) string { return ProcStart(pid) }

// ProcStartComparable reports whether a start time recorded earlier can be
// compared with what ProcStart answers now.
func ProcStartComparable(string) bool { return true }

// ProcStartTime is when process pid started, as a time: from /proc on
// Linux, from `ps -o lstart=` where there is no /proc.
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
