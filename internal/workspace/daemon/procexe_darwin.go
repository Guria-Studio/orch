package daemon

import (
	"fmt"
	"os/exec"
)

// runningExes lists the executables processes run from, from
// `ps -axo pid=,comm=` (the version GC's process lookup). It lists every
// user's processes, a superset of this user's: the GC only keeps more.
func runningExes() ([]string, error) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parsePS(out), nil
}
