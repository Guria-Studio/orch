package project

import (
	"time"

	"golang.org/x/sys/unix"
)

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
