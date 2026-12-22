package daemon

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// runningExes lists the executables processes run from (the version GC's
// process lookup). `ps -axo pid=,comm=` lists every user's processes, a
// superset of this user's: the GC only keeps more. comm is argv[0], which a
// process may set to anything (local.Runs.Start makes a run's "orch", #819),
// so each pid's executable path is read from the kernel (kern.procargs2,
// which this user can read for its own processes), with that path's links
// resolved as Linux's /proc/<pid>/exe would be; an absolute comm is kept as
// well, so a process the sysctl cannot read is seen as before.
func runningExes() ([]string, error) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var paths []string
	for _, p := range psProcs(out) {
		if exe, ok := procExecPath(p.pid); ok {
			paths = append(paths, exe)
			if real, err := filepath.EvalSymlinks(exe); err == nil && real != exe {
				paths = append(paths, real)
			}
		}
		if filepath.IsAbs(p.comm) {
			paths = append(paths, p.comm)
		}
	}
	return paths, nil
}

// procExecPath is the path pid was exec'd from, whatever its argv[0].
func procExecPath(pid int) (string, bool) {
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", false
	}
	return parseProcArgs2(buf)
}

// parseProcArgs2 reads a kern.procargs2 payload: argc (an int32), then the
// executable's path NUL-terminated, then padding and the arguments. Only an
// absolute path is an answer.
func parseProcArgs2(buf []byte) (string, bool) {
	if len(buf) < 4 {
		return "", false
	}
	rest := buf[4:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return "", false
	}
	path := string(rest[:end])
	if !filepath.IsAbs(path) {
		return "", false
	}
	return path, true
}
