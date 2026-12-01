package engine

import (
	"context"
	"os/exec"
	"time"
)

func readFreeMemMB() (uint64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "vm_stat").Output()
	if err != nil {
		return 0, err
	}
	return parseVMStat(out)
}
