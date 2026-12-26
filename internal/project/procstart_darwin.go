package project

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// ProcStart is when process pid started, as run.json records it (#541): the
// kernel's instant, the same whatever the reader's language and zone. Opaque,
// only ever compared for equality with itself; "" when it cannot be read.
func ProcStart(pid int) string {
	t, ok := ProcStartTime(pid)
	if !ok {
		return ""
	}
	return fmt.Sprintf("kern:%d.%06d", t.Unix(), t.Nanosecond()/1000)
}

// DispatchProcStart is what the engine writes in a dispatch row's proc_start,
// and on macOS it is nothing. Keep it so: an orch from before the kernel's
// instant compares the column with the text of its own `ps`, so it would take
// a live agent recorded any other way for dead and start a second one on its
// task. With the column empty it goes by the pid alone, and this one by the
// time of the dispatch (PIDReused).
func DispatchProcStart(int) string { return "" }

// ProcStartComparable reports whether a recorded start time can be compared
// with what ProcStart answers now: only one that ProcStart wrote. An older
// orch recorded the text of `ps -o lstart=`, which depends on a language and
// zone nobody wrote down and has no shape common to all of them.
func ProcStartComparable(recorded string) bool { return strings.Contains(recorded, "kern:") }

// ProcStartTime is when process pid started, as a time, from the kernel. It is
// an instant: `ps -o lstart=` prints a clock time in the zone of the moment,
// which a reader that loaded its zone before the machine moved reads wrong.
func ProcStartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	// A pid with no process is an error.
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(kp.Proc.P_starttime.Unix()), true
}
