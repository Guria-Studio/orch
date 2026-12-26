package engine

// The cut of a small task's stuck agent (F29.6).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
)

// sleeper is an agent that does nothing until it is ended. ready says it has
// done what came before.
const sleeper = `touch "$(dirname "$0")/ready"; sleep 600`

func cutting(f *reapFixture) {
	f.s.Opts.Cfg.Watch = config.Defaults().Watch
	f.s.Opts.Cfg.Supervision.CutStuckSmall = true
}

// answered is a model's first output in a log.
const answered = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"on it"}]}}` + "\n"

// start dispatches C-1, waits until its agent is where script leaves it and
// has its model answer.
func (f *reapFixture) start(t *testing.T) *InFlight {
	t.Helper()
	e := f.startQuiet(t)
	say(t, e, answered)
	return e
}

// startQuiet is start with a model that has said nothing yet.
func (f *reapFixture) startQuiet(t *testing.T) *InFlight {
	t.Helper()
	if n, err := f.s.Refill(context.Background()); err != nil || n != 1 {
		t.Fatalf("Refill = %d, %v", n, err)
	}
	ready := filepath.Join(f.fakeDir, "ready")
	deadline := time.After(30 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the agent never got ready")
		case <-time.After(10 * time.Millisecond):
		}
	}
	e := attemptOf(f)
	// The worktree is checked out well before the fork.
	before := time.Now().Add(-time.Hour)
	if err := os.Chtimes(e.Dispatch.Cwd, before, before); err != nil {
		t.Fatal(err)
	}
	// Ends what a test left running: the process group the test started.
	t.Cleanup(e.Spawned.terminate)
	return e
}

// cutSmall is a small task whose agent sleeps.
func cutSmall(t *testing.T) *reapFixture {
	t.Helper()
	f := handoverFixture(t, okResponse())
	cutting(f)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), sleeper)
	return f
}

// say appends to the running attempt's log, as its CLI would.
func say(t *testing.T, e *InFlight, lines ...string) {
	t.Helper()
	log, err := os.OpenFile(e.Dispatch.LogPath, os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- the test's own log
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	if _, err := log.WriteString(strings.Join(lines, "")); err != nil {
		t.Fatal(err)
	}
}

// silence watches the agent across a silence past watch.stall_after_s.
func silence(f *reapFixture) { silenceFor(f, 11*time.Minute) }

// silenceFor looks at the agent twice as it goes quiet, a watch interval
// apart, and once d after the first.
func silenceFor(f *reapFixture, d time.Duration) {
	now := time.Now()
	look(f, now)
	look(f, now.Add(watchInterval))
	look(f, now.Add(d))
}

// repeats watches the agent make one call five times.
func repeats(t *testing.T, f *reapFixture, e *InFlight, line func(i int) string, between func(i int)) {
	t.Helper()
	now := time.Now()
	look(f, now)
	for i := range 5 {
		say(t, e, line(i))
		if between != nil {
			between(i)
		}
		look(f, now.Add(time.Duration(i+1)*watchInterval))
	}
}

func sameCall(i int) string { return toolLine(string(rune('a'+i)), "go test ./pkg") }

func (f *reapFixture) drain(t *testing.T) {
	t.Helper()
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if n := len(f.s.inFlight); n != 0 {
		t.Fatalf("%d attempts still running", n)
	}
}

func TestASilentSmallAgentIsCutAndHandedOver(t *testing.T) {
	f := cutSmall(t)
	notifier, sent := hook(t)
	f.s.Notify = notifier
	e := f.start(t)
	say(t, e, toolLine("a", "psql postgres://app:Hunter2Hunter2@db/app"))

	silence(f)
	look(f, time.Now().Add(20*time.Minute)) // nothing to do twice
	f.drain(t)

	f.wantHandover(t, causeStalled)
	got := f.handedOver()[0]
	reason, _ := got["reason"].(string)
	doing, _ := got["doing"].(string)
	if reason != "cut by orch: silent for 11m0s" || got["failure_class"] != "stuck" {
		t.Errorf("reason = %q, class = %v", reason, got["failure_class"])
	}
	if !strings.HasPrefix(doing, "Bash psql") || strings.Contains(doing, "Hunter2") {
		t.Errorf("doing = %q, want the last call without its password", doing)
	}
	if _, ok := got["after_s"].(int); !ok {
		t.Errorf("after_s = %v", got["after_s"])
	}
	all := strings.Join(sent(), "\n")
	if !strings.Contains(all, "it went silent") || strings.Contains(all, "looks stuck") || strings.Contains(all, "Hunter2") {
		t.Errorf("sent %q, want the hand-over and no stuck message", all)
	}
}

func TestALoopingSmallAgentIsCutAndHandedOver(t *testing.T) {
	f := cutSmall(t)
	notifier, sent := hook(t)
	f.s.Notify = notifier
	e := f.start(t)

	repeats(t, f, e, sameCall, nil)
	f.drain(t)

	f.wantHandover(t, causeLooping)
	got := f.handedOver()[0]
	if got["reason"] != "cut by orch: repeating Bash go test ./pkg" || got["doing"] != "Bash go test ./pkg" {
		t.Errorf("reason = %v, doing = %v", got["reason"], got["doing"])
	}
	all := strings.Join(sent(), "\n")
	if !strings.Contains(all, "repeating the same call") || strings.Contains(all, "looks stuck") {
		t.Errorf("sent %q, want the hand-over and no stuck message", all)
	}
}

func TestTheTargetFindsTheWorkOfACutAgent(t *testing.T) {
	for _, cause := range []string{causeStalled, causeLooping} {
		t.Run(cause, func(t *testing.T) {
			f := leavesWork(t, "echo x > left.txt; "+sleeper)
			cutting(f)
			e := f.start(t)
			if cause == causeStalled {
				silence(f)
			} else {
				repeats(t, f, e, sameCall, nil)
			}
			f.drain(t)
			f.wantHandover(t, cause)
			f.wantKeptWork(t)
		})
	}
}

func TestACutAgentInAConflictDispatchLeavesTheMergeToTheTarget(t *testing.T) {
	f, root := conflictDispatch(t)
	cutting(f)
	f.answers(t, okResponse(), sleeper)
	f.start(t)

	silence(f)
	f.drain(t)

	f.wantHandover(t, causeStalled)
	wt := f.s.retryWorktree["C-1"]
	if wt == "" || f.s.conflictRetry["C-1"] == nil || gitText(t, wt, "ls-files", "-u") == "" {
		t.Errorf("worktree %q, conflict %v: the target is not given the merge", wt, f.s.conflictRetry["C-1"])
	}
	if got := gitText(t, root, "show", "main:config.txt"); got != "port=81\n" {
		t.Errorf("main = %q", got)
	}
}

// A merge the agent started itself has no prompt to hand on: the path of any
// failed attempt applies, which commits no markers and leaves the worktree.
func TestACutInTheMiddleOfTheAgentsOwnMergeCommitsNoMarkers(t *testing.T) {
	g := "git -c user.email=t@t.test -c user.name=t"
	f := leavesWork(t, "echo a > f; "+g+" add f; "+g+" commit -qm a; "+g+" checkout -qb side HEAD~1; echo b > f; "+
		g+" add f; "+g+" commit -qm b; "+g+" checkout -q orch/C-1; "+g+" merge side; "+sleeper)
	cutting(f)
	e := f.start(t)
	wt := e.Dispatch.Cwd

	silence(f)
	f.drain(t)

	f.wantBlockedWithoutHandover(t)
	if got := gitText(t, wt, "ls-files", "-u"); got == "" {
		t.Error("the merge was committed")
	}
	if got := gitText(t, wt, "show", "HEAD:f"); got != "a\n" {
		t.Errorf("HEAD holds %q", got)
	}
}

func TestWhatDoesNotCutAnAgent(t *testing.T) {
	notCut := func(t *testing.T, f *reapFixture, e *InFlight) {
		t.Helper()
		if e.cut != nil {
			t.Fatalf("cut: %s", e.cut.reason)
		}
	}
	t.Run("waiting", func(t *testing.T) {
		f := cutSmall(t)
		e := f.start(t)
		now := time.Now()
		look(f, now)
		look(f, now.Add(watchInterval))
		write(t, filepath.Join(e.Dispatch.Cwd, "data.csv"), "rows")
		look(f, now.Add(11*time.Minute))
		notCut(t, f, e)
		if got := f.backend.eventTypes("C-1"); got[len(got)-1] != EventAgentWaiting {
			t.Errorf("events = %v, want it waiting", got)
		}
	})
	t.Run("vague loop", func(t *testing.T) {
		f := cutSmall(t)
		e := f.start(t)
		repeats(t, f, e, func(i int) string {
			return strings.Replace(toolLine(string(rune('a'+i)), "x"), `"name":"Bash","input":{"command":"x"}`,
				`"name":"Edit","input":{"file_path":"/w/a.go"}`, 1)
		}, nil)
		notCut(t, f, e)
	})
	t.Run("editing through the shell", func(t *testing.T) {
		f := cutSmall(t)
		e := f.start(t)
		repeats(t, f, e, sameCall, func(i int) {
			write(t, filepath.Join(e.Dispatch.Cwd, "a.go"), strings.Repeat("x", i+1))
		})
		notCut(t, f, e)
	})
	for name, set := range map[string]func(f *reapFixture){
		"a normal route":         func(f *reapFixture) { f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", false) },
		"cut_stuck_small: false": func(f *reapFixture) { f.s.Opts.Cfg.Supervision.CutStuckSmall = false },
	} {
		t.Run(name, func(t *testing.T) {
			f := cutSmall(t)
			set(f)
			notifier := &recordingNotifier{}
			f.s.Notify = notifier
			e := f.start(t)
			silence(f)
			notCut(t, f, e)
			if n := len(notifier.stuckList()); n != 1 {
				t.Errorf("%d stuck messages, want the report", n)
			}
		})
	}
	t.Run("exited, its work being verified", func(t *testing.T) {
		f := handoverFixture(t, okResponse())
		cutting(f)
		if _, err := f.s.Refill(context.Background()); err != nil {
			t.Fatal(err)
		}
		e := attemptOf(f)
		e.Spawned.Wait(30 * time.Second)
		silence(f)
		notCut(t, f, e)
		f.drain(t)
	})
}

func TestAnOperatorStopBeatsTheCut(t *testing.T) {
	f := cutSmall(t)
	f.start(t)
	silence(f)
	f.s.StopTask(context.Background(), "C-1", true)
	f.drain(t)
	f.wantBlockedWithoutHandover(t)
	if got := f.backend.notes; len(got) == 0 || !strings.Contains(got[len(got)-1], "held") {
		t.Errorf("notes = %v, want it held", got)
	}
}

func (f *reapFixture) says(status model.Status) {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	f.backend.status["C-1"] = status
}

func TestACutAgentThatReportedDoneKeepsItsWork(t *testing.T) {
	f := cutSmall(t)
	f.start(t)
	f.says(model.StatusDone)
	silence(f)
	f.drain(t)
	if got := f.handedOver(); len(got) != 0 || f.status(t) != model.StatusDone {
		t.Errorf("status = %s, escalate = %v, want done and no hand-over", f.status(t), got)
	}
}

func TestACutAgentThatBlockedItsTaskStaysBlocked(t *testing.T) {
	f := cutSmall(t)
	f.start(t)
	notifier, sent := hook(t)
	f.s.Notify = notifier
	f.says(model.StatusBlocked)
	silence(f)
	f.drain(t)
	f.s.sends.Wait()
	f.wantBlockedWithoutHandover(t)
	// Who blocked it is not known: a person can, while the agent runs.
	if all := strings.Join(sent(), "\n"); !strings.Contains(all, "blocked while its agent was running; cut by orch") || strings.Contains(all, "by the agent") {
		t.Errorf("sent %q", all)
	}
	if n := len(f.backend.notes); n != 1 { // the dispatch's own
		t.Errorf("notes = %v, want the agent's reason left alone", f.backend.notes)
	}
}

// The agent can end by itself between the watch and the kill.
func TestAnAgentThatEndedByItselfIsNotHandedOver(t *testing.T) {
	f := handoverFixture(t, okResponse())
	cutting(f)
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	attemptOf(f).cut = &cutMark{cause: causeStalled, reason: "cut by orch: silent for 10m0s"}
	f.drain(t)
	if got := f.handedOver(); len(got) != 0 || f.status(t) != model.StatusDone {
		t.Errorf("status = %s, escalate = %v, want done", f.status(t), got)
	}
}

func TestACutWithTheServerDownIsNotHandedOver(t *testing.T) {
	f := cutSmall(t)
	small := f.s.Routes["claude/opus"]
	small.Server = strp("http://127.0.0.1:11434/v1")
	f.s.Routes["claude/opus"] = small
	var down atomic.Bool
	f.s.probe = func(context.Context, string) error {
		if down.Load() {
			return errors.New("connection refused")
		}
		return nil
	}
	// Seen up a moment ago, so the dispatch does not wait for a probe.
	f.s.serverState(*small.Server).upAt = time.Now()
	f.start(t)
	down.Store(true)
	silenceFor(f, 21*time.Minute)
	f.drain(t)
	if got := f.handedOver(); len(got) != 0 {
		t.Errorf("escalate = %v, want none", got)
	}
	if q := f.s.RetryQueue(); len(q) != 1 || q[0].Attempt != 1 || f.status(t) != model.StatusTodo {
		t.Errorf("queue = %d items, status %s: want it waiting for the server", len(q), f.status(t))
	}
}

// failEvent is the reason of the block, "" when there is none.
func (f *reapFixture) failReason() string {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		if reason, _ := e.extra["reason"].(string); e.eventType == EventFail && reason != "" {
			return reason
		}
	}
	return ""
}

func TestACutWithNowhereToGoBlocksAndSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(f *reapFixture)
		want string
	}{
		"no target":    {func(f *reapFixture) { delete(f.s.Routes, sonnetKey) }, model.NoHandoverRoute},
		"not recorded": {func(f *reapFixture) { f.s.Backend = noEscalate{f.backend} }, "could not be recorded"},
		"the cap": {func(f *reapFixture) {
			f.s.Opts.Cfg.Supervision.MaxHandovers = 1
			f.s.handedOver = []string{"X-1"}
		}, model.HandoverCapReached},
	} {
		t.Run(name, func(t *testing.T) {
			f := cutSmall(t)
			c.set(f)
			f.start(t)
			silence(f)
			f.drain(t)
			f.wantBlockedWithoutHandover(t)
			if got := f.failReason(); !strings.Contains(got, c.want) {
				t.Errorf("reason = %q, want %q", got, c.want)
			}
			if name != "the cap" {
				return
			}
			capped := 0
			for _, kind := range f.backend.eventTypes("C-1") {
				if kind == EventHandoverCapped {
					capped++
				}
			}
			if n, err := f.s.Refill(context.Background()); capped != 1 || n != 0 || err != nil {
				t.Errorf("%d handover_capped, %d started (%v), want one and none", capped, n, err)
			}
		})
	}
}
