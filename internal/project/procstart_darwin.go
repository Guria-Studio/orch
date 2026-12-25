package project

import (
	"fmt"
	"regexp"
	"time"

	"golang.org/x/sys/unix"
)

// ProcStart is when process pid started, as orch records it (#541): the
// kernel's instant, the same whatever the reader's language and zone. Opaque,
// only ever compared for equality with itself; "" when it cannot be read.
func ProcStart(pid int) string {
	t, ok := ProcStartTime(pid)
	if !ok {
		return ""
	}
	return fmt.Sprintf("kern:%d.%06d", t.Unix(), t.Nanosecond()/1000)
}

// clockTime is in everything `ps -o lstart=` prints, in any language.
var clockTime = regexp.MustCompile(`\d\d:\d\d:\d\d`)

// ProcStartComparable reports whether a start time recorded earlier can be
// compared with what ProcStart answers now. An older orch recorded the text of
// `ps -o lstart=`, which depends on a language and zone nobody wrote down.
func ProcStartComparable(recorded string) bool { return !clockTime.MatchString(recorded) }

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
