package project

import (
	"os"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// A row written by an older orch holds what `ps -o lstart=` printed, in a
// language and zone nobody recorded, and the engine records nothing on macOS.
// Both are judged by the time of the dispatch.
func TestDispatchAliveReadsAnOlderRecord(t *testing.T) {
	started, ok := ProcStartTime(os.Getpid())
	if !ok {
		t.Fatal("no start time for this process")
	}
	cases := []struct {
		name, startedAt string
		alive           bool
	}{
		{"the dispatch's own process", state.FormatTS(started), true},
		{"a process much younger than the dispatch", state.FormatTS(started.Add(-time.Hour)), false},
		{"no readable time of dispatch", "", true},
	}
	records := map[string]string{
		"nothing": "",
		"Spanish": "vie 25 dic 19:00:00 2026",
		// Korean, like Norwegian and others, prints no NN:NN:NN.
		"Korean": "2026년 12월 25일 금요일 19시 00분 00초",
	}
	for language, record := range records {
		for _, c := range cases {
			d := state.Dispatch{PID: os.Getpid(), StartedAt: c.startedAt, ProcStart: record}
			if got := DispatchAlive(d); got != c.alive {
				t.Errorf("%s record, %s: alive = %v, want %v", language, c.name, got, c.alive)
			}
		}
	}
}
