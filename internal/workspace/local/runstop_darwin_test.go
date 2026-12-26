package local

import (
	"os"
	"testing"
	"time"
)

// A run started by an older orch recorded what `ps` printed, which the current
// reading never equals: Stop falls back to the time in the lock.
func TestIsTheRunWithAnOlderRecord(t *testing.T) {
	rec := &RunJSON{PID: os.Getpid(), ProcStart: "Fri Dec 25 19:00:00 2026"}
	if !isTheRun(os.Getpid(), time.Now().UTC().Format(time.RFC3339), rec) {
		t.Error("the run that took the lock reads as another process")
	}
	if isTheRun(os.Getpid(), "2020-01-01T00:00:00Z", rec) {
		t.Error("a process younger than the lock reads as the run")
	}
}
