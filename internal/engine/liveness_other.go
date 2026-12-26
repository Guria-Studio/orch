//go:build !linux

package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// listProcs is every process of the machine, from ps, where there is no
// /proc (macOS, the BSDs).
func listProcs() ([]procInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,pgid=,state=,time=,lstart=") // #nosec G204 -- fixed argv
	cmd.Env = append(os.Environ(), "LC_ALL=C")                                                 // lstart in one spelling
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parsePS(out), nil
}

// readProcGroup sums the CPU time of the processes of the agent started as
// pgid (agentProcs). ps does not report I/O, so HasIO is false and a silent
// download counts only through the files it writes and the CPU it uses.
func readProcGroup(pgid int) (procStats, error) {
	all, err := listProcs()
	if err != nil {
		return procStats{}, err
	}
	return sumProcs(agentProcs(all, pgid)), nil
}
