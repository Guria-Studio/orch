package project

import (
	"os"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// TestDispatchAliveSeesAReusedPID (#541): the dashboard's Now page and the
// steer guard ask whether a dispatch still runs; a live PID that started at
// another time is someone else's process.
func TestDispatchAliveSeesAReusedPID(t *testing.T) {
	pid := os.Getpid()
	start := ProcStart(pid)
	if start == "" {
		t.Skip("this platform cannot tell a process's start time")
	}
	if !DispatchAlive(state.Dispatch{PID: pid, ProcStart: start}) {
		t.Error("the dispatch's own process reads as gone")
	}
	if !DispatchAlive(state.Dispatch{PID: pid}) {
		t.Error("a row with no start time recorded must fall back to the PID check")
	}
	if DispatchAlive(state.Dispatch{PID: pid, ProcStart: start + "1"}) {
		t.Error("a reused PID reads as the dispatch")
	}
}

// The machine can move to another zone while a reader is open: time.Local is
// loaded once, and a start time read after that is still the same instant.
func TestProcStartTimeDoesNotDependOnTheZone(t *testing.T) {
	_ = time.Now().Local().String() // load the zone, as a long-lived reader has
	before, ok := ProcStartTime(os.Getpid())
	if !ok {
		t.Skip("this platform cannot tell a process's start time")
	}
	for _, zone := range []string{"Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		t.Setenv("TZ", zone)
		after, ok := ProcStartTime(os.Getpid())
		if !ok || !after.Equal(before) {
			t.Errorf("TZ=%s: started %s (ok=%v), was %s", zone, after.UTC(), ok, before.UTC())
		}
	}
}
