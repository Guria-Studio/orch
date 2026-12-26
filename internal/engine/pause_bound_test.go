package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
)

// The attempts of task C-1 until it is no longer started, at most max, each
// long enough after the last for a timed pause to be over.
func (f *pauseFixture) attemptsUntilDone(t *testing.T, limit int) int {
	t.Helper()
	n := 0
	for range limit {
		n += f.attempt(t, serverTimedResume)
	}
	return n
}

// A task that fails like its server while the server answers is given five
// attempts for free; after them they are its own, and the run can end.
func TestATaskThatAlwaysLooksLikeItsServerEnds(t *testing.T) {
	for _, message := range []string{"500 Internal Server Error: context too large"} {
		t.Run(message, func(t *testing.T) {
			f := classifyFixture(t, upstream(t, message))
			n := f.attemptsUntilDone(t, 20)
			if status, _ := f.s.Queue.Status("C-1"); status != model.StatusBlocked {
				t.Fatalf("after %d attempts the task is %s, want blocked (classes %v)", n, status, f.failureClasses())
			}
			classes := f.failureClasses()
			if i := slices.IndexFunc(classes, func(c string) bool { return c != string(providers.FailureServerDown) }); i != 5 {
				t.Errorf("the first own failure is attempt %d, want the 6th: %v", i+1, classes)
			}
		})
	}
}

// Other tasks that succeed between its attempts do not give it more.
func TestOtherTasksDoNotResetATasksServerFailures(t *testing.T) {
	tasks := []model.Task{task("C-1", 1, "local/a")}
	for _, id := range []string{"C-2", "C-3", "C-4", "C-5", "C-6", "C-7", "C-8", "C-9"} {
		tasks = append(tasks, task(id, 2, "local/a"))
	}
	f := newPauseFixture(t, tasks, SchedulerOptions{PerProvider: map[string]int{"claude": 1}})
	f.answer(t, "C-1", upstream(t, "500 Internal Server Error: context too large"))
	for range 40 {
		f.attempt(t, serverTimedResume)
	}
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusBlocked {
		t.Fatalf("C-1 is %s, want blocked: %v", status, f.failureClasses())
	}
}

func TestAServerThatIsOffNeverCountsAgainstTheTask(t *testing.T) {
	f := classifyFixture(t, upstream(t, "connection refused"))
	for range 12 {
		f.probe.set(nil)
		f.after(t, 0)
		f.start(t, time.Minute)
		if len(f.s.InFlight()) == 0 {
			t.Fatalf("not started: %v", f.failureClasses())
		}
		f.probe.set(errRefused) // it went off while the attempt ran
		if _, err := f.s.DrainWait(t.Context(), 30*time.Second); err != nil {
			t.Fatal(err)
		}
		f.probe.set(nil)
		for range serverUpsToResume + 1 {
			f.after(t, serverProbeEvery)
		}
		if _, err := f.s.DrainWait(t.Context(), 30*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range f.failureClasses() {
		if c != string(providers.FailureServerDown) {
			t.Fatalf("classes = %v, want every one server_down", f.failureClasses())
		}
	}
}

// Only another kind of end of the task starts its count again.
func TestAnotherEndOfTheTaskResetsItsServerFailures(t *testing.T) {
	f := classifyFixture(t, upstream(t, "500 Internal Server Error"))
	for range 4 {
		f.attempt(t, serverTimedResume)
	}
	f.answer(t, "C-1", upstream(t, "something else broke"))
	f.attempt(t, serverTimedResume)
	f.answer(t, "C-1", upstream(t, "500 Internal Server Error"))
	for range 3 {
		f.attempt(t, serverTimedResume)
	}
	classes := f.failureClasses()
	if len(classes) != 8 || classes[4] == string(providers.FailureServerDown) || classes[7] != string(providers.FailureServerDown) {
		t.Fatalf("classes = %v, want 4 server_down, one of its own, 3 server_down", classes)
	}
}

// A line of a CLI's output is not its error: a project's own test may fail on a
// refused connection or a 401. The probe still decides.
func TestAnOutputLineIsNotTheServersFailure(t *testing.T) {
	for _, backend := range []model.Backend{model.BackendGemini, model.BackendAgy} {
		for _, line := range []string{"Error: connect ECONNREFUSED 127.0.0.1:5432", "FAIL: expected 200, got 401"} {
			for _, probe := range []error{nil, errRefused} {
				f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{string(backend): 1}})
				r := route(backend, "m", false)
				server := pausedServer
				r.Server = &server
				f.s.Routes["local/a"] = r
				dir := filepath.Join(filepath.Dir(f.fakeDir), string(backend))
				if err := os.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(dir, "C-1"+fakeOutExt), "running the tests\n"+line+"\n")
				write(t, filepath.Join(dir, "C-1"+fakeExitExt), "1")
				f.start(t, 0)
				f.probe.set(probe)
				if _, err := f.s.DrainWait(t.Context(), 30*time.Second); err != nil {
					t.Fatal(err)
				}
				down := f.failureClasses()[0] == string(providers.FailureServerDown)
				if want := probe != nil; down != want {
					t.Errorf("%s %q probe %v: classes %v, pauses %v", backend, line, probe, f.failureClasses(), f.pauseReasons())
				}
				if probe == nil && len(f.pauseReasons()) != 0 {
					t.Errorf("%s %q: paused %v", backend, line, f.pauseReasons())
				}
			}
		}
	}
}

func TestAStatusCodeIsAWholeNumberAndACutConnectionIsTheServers(t *testing.T) {
	for message, serverDown := range map[string]bool{
		"400 request (12,403 tokens) exceeds the context size": false,
		"400 request (12.503 tokens) exceeds the context size": false,
		"400 401,203 tokens is too many":                       false,
		"a string was left unterminated":                       false,
		"read ECONNRESET":                                      true,
		"socket hang up":                                       true,
		"terminated":                                           true,
		"TypeError: terminated":                                true,
	} {
		f := classifyFixture(t, upstream(t, message))
		f.attempt(t, 0)
		if got := f.failureClasses()[0] == string(providers.FailureServerDown); got != serverDown || len(f.pauseReasons()) != 0 {
			t.Errorf("%q: classes %v, pauses %v, want server_down %v", message, f.failureClasses(), f.pauseReasons(), serverDown)
		}
	}
}

// A rejected key is the server's problem for as long as it stays wrong: the
// route pauses, a person is told, and no try is spent, however long that is.
func TestARejectedKeyNeverCostsTheTaskATry(t *testing.T) {
	f := classifyFixture(t, upstream(t, "401 Unauthorized"))
	n := f.attemptsUntilDone(t, 12)
	if n < serverFreePerTask+2 {
		t.Fatalf("%d attempts, want it tried after every pause", n)
	}
	for _, c := range f.failureClasses() {
		if c != string(providers.FailureServerDown) {
			t.Fatalf("classes = %v, want every one server_down", f.failureClasses())
		}
	}
	// The key is fixed an hour later.
	f.answer(t, "C-1", okResponse())
	f.attempt(t, serverTimedResume)
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusDone {
		t.Errorf("status = %s after the key was fixed, want done", status)
	}
}
