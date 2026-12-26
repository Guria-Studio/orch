package engine

import (
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

// A task accepted while it waits, for its server, a retry or a hand-over, is
// finished: it gets no new attempt and the run does not wait for it.
func TestATaskAcceptedWhileItWaitsGetsNoNewAttempt(t *testing.T) {
	for _, waiting := range []string{"ready for its server", "retry for its server", "hand-over in the retry queue"} {
		t.Run(waiting, func(t *testing.T) {
			f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"claude": 1}})
			asked := 0
			if waiting != "ready for its server" {
				tk, _ := f.s.Queue.Task("C-1")
				f.s.retryQueue = []RetryItem{{Task: tk, Route: f.s.Routes["local/a"], Attempt: 2}}
			}
			if waiting == "hand-over in the retry queue" {
				f.s.retryQueue[0].Ask = true
				f.s.Opts.Mode = ModeSemi
				f.s.Routes["local/a"] = served(pausedServer)
				f.s.Gate = gateFunc(func(model.Task, string) Decision { asked++; return DecisionDispatch })
			}
			f.pause(t)

			f.backend.mu.Lock()
			f.backend.status["C-1"] = model.StatusDone
			f.backend.mu.Unlock()
			f.after(t, time.Second)
			if status, _ := f.s.Queue.Status("C-1"); status != model.StatusDone || len(f.s.RetryQueue()) != 0 {
				t.Errorf("status %s, %d queued; want it finished while the server is paused", status, len(f.s.RetryQueue()))
			}

			f.probe.set(nil)
			started := 0
			for range serverUpsToResume + 2 {
				started += f.after(t, serverProbeEvery)
			}
			if started != 0 || asked != 0 {
				t.Errorf("started %d, asked %d; want neither", started, asked)
			}
		})
	}
}
