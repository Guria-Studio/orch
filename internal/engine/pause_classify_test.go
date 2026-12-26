package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

func upstream(t *testing.T, message string) fakeResponse {
	t.Helper()
	quoted, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	// A newline after it, as a real CLI prints: every attempt appends to one log.
	return fakeResponse{
		out:      `{"type":"result","subtype":"error","is_error":true,"total_cost_usd":0.1,"terminal_reason":` + string(quoted) + "}\n",
		exitCode: "1",
	}
}

// classifyFixture is a pause fixture whose task C-1, on the served route, has
// the given answer.
func classifyFixture(t *testing.T, r fakeResponse) *pauseFixture {
	t.Helper()
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.answer(t, "C-1", r)
	return f
}

func (f *pauseFixture) answer(t *testing.T, id string, r fakeResponse) {
	t.Helper()
	write(t, filepath.Join(f.fakeDir, id+fakeOutExt), r.out)
	write(t, filepath.Join(f.fakeDir, id+fakeExitExt), r.exitCode)
}

// start moves the clock and dispatches, a tick after asking the server when
// the gate has to ask it first.
func (f *pauseFixture) start(t *testing.T, d time.Duration) int {
	t.Helper()
	n := f.after(t, d)
	if n == 0 {
		n = f.after(t, 200*time.Millisecond)
	}
	return n
}

// attempt is start, then reaping what started.
func (f *pauseFixture) attempt(t *testing.T, d time.Duration) int {
	t.Helper()
	n := f.start(t, d)
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	return n
}

// recorded is everything the backend and the notifier were told.
func (f *pauseFixture) recorded(t *testing.T) string {
	t.Helper()
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var b strings.Builder
	for _, o := range f.backend.finishes {
		b.WriteString(string(o.Failure) + " " + o.Result.ErrorMessage + "\n")
	}
	for _, e := range f.backend.events {
		raw, err := json.Marshal(e.extra)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(e.eventType + " " + string(raw) + "\n")
	}
	for _, s := range append(append([]string(nil), f.notify.downs...), f.notify.blocked...) {
		b.WriteString(s + "\n")
	}
	return b.String()
}

func (f *pauseFixture) pauseReasons() []string {
	var out []string
	for _, e := range f.eventsOf(EventRoutePaused) {
		reason, _ := e.extra["reason"].(string)
		out = append(out, reason)
	}
	return out
}

func (f *pauseFixture) failureClasses() []string {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []string
	for _, o := range f.backend.finishes {
		out = append(out, string(o.Failure))
	}
	return out
}

func TestAFailedAttemptOfAServedRouteIsClassified(t *testing.T) {
	const down, key, serverDown, asToday = "down", "key", "server_down", "as today"
	for _, tc := range []struct {
		message string
		probe   error
		want    string
	}{
		{"401 {\"error\":\"invalid x-api-key\"}", nil, key},
		{"HTTP 403", nil, key},
		{"Unauthorized", errRefused, key},
		{"Forbidden", nil, key},
		{"Invalid API key provided", nil, key},
		{"model not found", errRefused, down},
		{"connect ECONNREFUSED 127.0.0.1:8080", nil, serverDown},
		{"Connection refused", nil, serverDown},
		{"Connection error.", nil, serverDown},
		{"getaddrinfo ENOTFOUND host", nil, serverDown},
		{"TypeError: fetch failed", nil, serverDown},
		{"500 Internal Server Error", nil, serverDown},
		{"Bad Gateway", nil, serverDown},
		{"Service Unavailable", nil, serverDown},
		{"Gateway Timeout", nil, serverDown},
		{"status 502", nil, serverDown},
		{"503", nil, serverDown},
		{"HTTP 504.", nil, serverDown},
		{"HTTP 504: upstream", nil, serverDown},
		{"CUDA error: out of memory", nil, serverDown},
		{"max_turns", nil, asToday},
		{"permission denied: /etc/hosts", nil, asToday},
		{"stopped after 4013 tokens at 1.502 s, request req_401abc", nil, asToday},
	} {
		t.Run(tc.message, func(t *testing.T) {
			f := classifyFixture(t, upstream(t, tc.message))
			// Up at dispatch; what the probe says is asked after the failure.
			write(t, filepath.Join(f.fakeDir, "C-1"+fakeSleepExt), "0.3")
			if n := f.start(t, 0); n != 1 {
				t.Fatalf("dispatched %d, want 1", n)
			}
			f.probe.set(tc.probe)
			if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
				t.Fatal(err)
			}

			class := f.failureClasses()
			if len(class) != 1 {
				t.Fatalf("outcomes = %q, want one", class)
			}
			if got := class[0] == string(providers.FailureServerDown); got != (tc.want != asToday) {
				t.Fatalf("failure_class = %q, want %s", class[0], tc.want)
			}
			var wantPause []string
			if tc.want == key || tc.want == down {
				wantPause = []string{tc.want}
			}
			if got := f.pauseReasons(); !slices.Equal(got, wantPause) {
				t.Errorf("pauses = %v, want %v", got, wantPause)
			}
		})
	}
}

func TestAServerDownAttemptGoesBackWithTheSameNumber(t *testing.T) {
	f := classifyFixture(t, upstream(t, "fetch failed"))
	if n := f.attempt(t, 0); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}

	if len(f.s.retryQueue) != 1 {
		t.Fatalf("retry queue holds %d, want 1", len(f.s.retryQueue))
	}
	item := f.s.retryQueue[0]
	if item.Attempt != 1 || serverOf(item.Route) != pausedServer {
		t.Errorf("retry = attempt %d on %q, want attempt 1 on the same route", item.Attempt, serverOf(item.Route))
	}
	if wait := item.EarliestAt.Sub(f.s.now()); wait != 15*time.Second {
		t.Errorf("retry waits %s, want 15s", wait)
	}
	if got := f.eventsOf("retry", "block", "failover"); len(got) != 0 {
		t.Errorf("events %v: the attempt is no failure of the task", f.eventTypes())
	}
	if note := f.s.lastFailure["C-1"]; note != "" {
		t.Errorf("retry note = %q, want none", note)
	}
	if n := f.after(t, 14*time.Second); n != 0 {
		t.Fatalf("dispatched %d before the 15 s passed", n)
	}
	f.answer(t, "C-1", okResponse())
	if n := f.attempt(t, time.Second); n != 1 {
		t.Fatalf("dispatched %d after 15 s, want 1", n)
	}
	// The log holds both attempts; the second is read on its own.
	if got := f.eventsOf("success"); len(got) != 1 {
		t.Errorf("events %v, want the second attempt to succeed", f.eventTypes())
	}
}

func TestARejectedKeyPausesAtOnceAndRecordsNoneOfTheMessage(t *testing.T) {
	const secret = "sk-test-not-a-real-key-123"
	f := classifyFixture(t, upstream(t, "401 Incorrect API key provided: "+secret))
	for i := range 3 {
		wait := time.Duration(0)
		if i > 0 {
			wait = serverTimedResume
		}
		if n := f.attempt(t, wait); n != 1 {
			t.Fatalf("round %d dispatched %d, want 1", i, n)
		}
		// Nothing runs while it is paused, however long short of ten minutes.
		if n := f.after(t, serverTimedResume-time.Second); n != 0 {
			t.Fatalf("round %d dispatched %d while paused", i, n)
		}
		f.after(t, -(serverTimedResume - time.Second))
	}
	if got := f.pauseReasons(); !slices.Equal(got, []string{"key", "key", "key"}) {
		t.Errorf("pauses = %v", got)
	}
	if got := f.eventsOf(EventRouteResumed); len(got) != 2 {
		t.Errorf("resumed %d times, want 2", len(got))
	}
	if len(f.notify.backs) != 0 {
		t.Errorf("ServerBack %v: a timed resume says nothing about the server", f.notify.backs)
	}
	if len(f.notify.downs) == 0 || !strings.HasSuffix(f.notify.downs[0], " key") {
		t.Errorf("ServerDown = %v, want reason key", f.notify.downs)
	}
	// Three times over max_attempts 2 and still neither blocked nor retried.
	if got := f.eventsOf("retry", "block", "failover"); len(got) != 0 {
		t.Errorf("events %v", f.eventTypes())
	}
	if f.s.retryQueue[0].Attempt != 1 {
		t.Errorf("attempt = %d, want 1", f.s.retryQueue[0].Attempt)
	}
	said := f.recorded(t)
	if strings.Contains(said, secret) || strings.Contains(said, "Incorrect API key") {
		t.Errorf("the agent's message was recorded:\n%s", said)
	}
	if got := f.backend.finishes[0].Result.ErrorMessage; got != "the server rejects the key" {
		t.Errorf("reason = %v", got)
	}
}

func TestThreeServerDownInARowPauseAsFailing(t *testing.T) {
	f := classifyFixture(t, upstream(t, "502 Bad Gateway"))
	for i := range 3 {
		if n := f.attempt(t, serverRetryIn); n != 1 {
			t.Fatalf("attempt %d dispatched %d", i, n)
		}
		if got := f.pauseReasons(); (len(got) > 0) != (i == 2) {
			t.Fatalf("after %d: pauses = %v", i+1, got)
		}
	}
	if got := f.pauseReasons(); !slices.Equal(got, []string{"failing"}) {
		t.Fatalf("pauses = %v", got)
	}
	if n := f.after(t, serverTimedResume-time.Second); n != 0 {
		t.Fatalf("dispatched %d while paused", n)
	}
	// Ten minutes resume it, and one more such failure pauses it again.
	if n := f.attempt(t, time.Second); n != 1 {
		t.Fatalf("dispatched %d after ten minutes", n)
	}
	if got := f.pauseReasons(); !slices.Equal(got, []string{"failing", "failing"}) {
		t.Errorf("pauses = %v, want the server paused again at the first", got)
	}
	if got := f.eventsOf(EventRouteResumed); len(got) != 1 {
		t.Errorf("resumed %d times, want 1", len(got))
	}
}

func TestAnyOtherEndOnTheServerResetsTheCount(t *testing.T) {
	for name, between := range map[string]fakeResponse{
		"success": okResponse(),
		"failure": upstream(t, "max_turns"),
	} {
		t.Run(name, func(t *testing.T) {
			f := newPauseFixture(t, []model.Task{
				task("C-1", 1, "local/a"), task("C-2", 2, "local/a"),
			}, SchedulerOptions{GlobalMax: 1})
			f.answer(t, "C-1", upstream(t, "502 Bad Gateway"))
			f.answer(t, "C-2", between)
			f.attempt(t, 0) // C-1, one
			f.attempt(t, 0) // C-2 while C-1 waits
			f.attempt(t, serverRetryIn)
			f.attempt(t, serverRetryIn)
			if got := f.pauseReasons(); len(got) != 0 {
				t.Errorf("pauses = %v, want none: the count was reset (events %v)", got, f.eventTypes())
			}
		})
	}
}

func TestAServerPauseEventHoldsNoPartOfAURL(t *testing.T) {
	f := classifyFixture(t, upstream(t, "connection error: http://bob:hunter2@127.0.0.1:8080/v1/chat?token=abc123"))
	for range 3 {
		f.attempt(t, serverRetryIn)
	}
	if got := f.pauseReasons(); !slices.Equal(got, []string{"failing"}) {
		t.Fatalf("pauses = %v", got)
	}
	said := f.recorded(t)
	for _, part := range []string{"hunter2", "bob:", "abc123", "/v1/chat"} {
		if strings.Contains(said, part) {
			t.Errorf("%q was recorded:\n%s", part, said)
		}
	}
}

func TestAnAttemptThatExitedWellIsNeverTheServersFailure(t *testing.T) {
	r := okResponse()
	r.out = `{"type":"result","subtype":"success","is_error":false,"result":"the test prints 401 Unauthorized and connection refused"}`
	f := classifyFixture(t, r)
	f.attempt(t, 0)
	if got := f.eventsOf("success"); len(got) != 1 || len(f.pauseReasons()) != 0 {
		t.Errorf("events %v", f.eventTypes())
	}
	if asked := f.probe.count(); asked != 1 { // the gate's, at dispatch
		t.Errorf("the server was probed %d times, want 1", asked)
	}
}

// A project with no server in any route: no probe, and the outcomes of today.
func TestARouteWithoutAServerIsNotClassified(t *testing.T) {
	for _, message := range []string{"401 Unauthorized", "connection refused", "502 Bad Gateway", "out of memory"} {
		t.Run(message, func(t *testing.T) {
			f := newPauseFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, SchedulerOptions{})
			f.answer(t, "C-1", upstream(t, message))
			f.probe.set(errRefused)
			f.attempt(t, 0)
			if f.probe.count() != 0 {
				t.Errorf("probed %d times", f.probe.count())
			}
			if len(f.pauseReasons()) != 0 || len(f.s.servers.states) != 0 {
				t.Errorf("events %v", f.eventTypes())
			}
			class := f.failureClasses()
			if len(class) != 1 || class[0] == string(providers.FailureServerDown) {
				t.Errorf("failure classes = %v", class)
			}
			if got := f.backend.finishes[0].Result.ErrorMessage; got != message {
				t.Errorf("reason = %v, want the agent's own", got)
			}
		})
	}
}

// servedRunOnce is runOnce on a served route: the gate asks first.
func servedRunOnce(t *testing.T, f *reapFixture) {
	t.Helper()
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	f.runOnce(t)
}

// A clean exit whose verify failed is the agent's to fix, whatever its server
// says.
func TestAVerifyFailureIsNotTheServersFailure(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`go test` failed: 401 Unauthorized, connection refused", ""}}
	f, _ := verifyFixture(t, v, 2)
	f.s.Routes["claude/opus"] = served(pausedServer)
	probe := &fakeProbe{}
	f.s.probe, f.s.spawnProbe = probe.probe, func(fn func()) { fn() }
	t.Cleanup(f.s.stopProbes)

	servedRunOnce(t, f)
	if len(f.s.retryQueue) != 1 || f.s.retryQueue[0].Attempt != 2 {
		t.Fatalf("retry queue = %d items, want the send-back as attempt 2", len(f.s.retryQueue))
	}
	if probe.count() != 1 { // the gate's, at dispatch
		t.Errorf("probed %d times", probe.count())
	}
}

// The next attempt with the same number runs in the same worktree, with what
// the server's failure left half done.
func TestAServerDownAttemptKeepsItsWorktree(t *testing.T) {
	f, remote := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	f.s.Routes["claude/opus"] = served(pausedServer)
	probe := &fakeProbe{}
	f.s.probe, f.s.spawnProbe = probe.probe, func(fn func()) { fn() }
	t.Cleanup(f.s.stopProbes)

	answer := func(r fakeResponse, script string) {
		write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), r.out)
		write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), r.exitCode)
		write(t, filepath.Join(f.fakeDir, "C-1"+fakeShExt), script)
	}
	answer(upstream(t, "fetch failed"), "echo half > partial.txt\n")
	servedRunOnce(t, f)
	cwd := f.s.retryWorktree["C-1"]
	if _, err := os.Stat(filepath.Join(cwd, "partial.txt")); cwd == "" || err != nil {
		t.Fatalf("the worktree %q was not kept: %v", cwd, err)
	}
	if _, pushed := remoteBranchFiles(t, remote, "orch/C-1"); pushed {
		t.Error("a server_down attempt was pushed")
	}

	ok := okResponse()
	ok.out += "\n"
	answer(ok, "test -f partial.txt || exit 9\necho done > finished.txt\n")
	clock := time.Now().Add(serverRetryIn + time.Second)
	f.s.now = func() time.Time { return clock }
	servedRunOnce(t, f)

	files, pushed := remoteBranchFiles(t, remote, "orch/C-1")
	if !pushed || !strings.Contains(files, "partial.txt") || !strings.Contains(files, "finished.txt") {
		t.Errorf("pushed branch holds %q, want both attempts' work", files)
	}
}

// uncommittable fails every commit, as a pre-commit hook would.
type uncommittable struct{ *recordingWorktree }

func (uncommittable) CommitPending(context.Context, string) error {
	return errors.New("pre-commit hook failed")
}

func TestAServerDownAttemptThatCannotBeCommittedBlocks(t *testing.T) {
	f := classifyFixture(t, upstream(t, "fetch failed"))
	f.s.Opts.WorktreeMode = true
	f.s.Worktree = uncommittable{&recordingWorktree{dir: t.TempDir()}}
	f.attempt(t, 0)

	// The attempt's own fail event, then the block's, which carries the reason.
	got := f.eventsOf("fail")
	if len(got) != 2 || len(f.s.retryQueue) != 0 {
		t.Fatalf("events %v, retry queue %d: want the task blocked", f.eventTypes(), len(f.s.retryQueue))
	}
	if reason, _ := got[1].extra["reason"].(string); !strings.Contains(reason, "pre-commit hook failed") {
		t.Errorf("reason = %q", reason)
	}
}

// What a tool of the agent's printed is in the log, never in the error message
// pi's and opencode's logs give, which is all that is matched.
func TestAToolsOutputDoesNotReachTheServerMatch(t *testing.T) {
	const noise = `401 Unauthorized, connect ECONNREFUSED, 502 Bad Gateway, out of memory`
	replaceOutput := func(t *testing.T, log, old string) string {
		t.Helper()
		if !strings.Contains(log, old) {
			t.Fatalf("the capture no longer holds %q", old)
		}
		return strings.ReplaceAll(log, old, noise)
	}
	capture := func(t *testing.T, path string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "providers", "testdata", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// pi: a real run's tool result, and the run cut before it said why.
	pi := replaceOutput(t, capture(t, "pi/0.73.1/success.jsonl"), "ENOENT: no such file or directory, access '/work/app/README.md'")
	var cut []string
	for _, line := range strings.Split(pi, "\n") {
		if strings.HasPrefix(line, `{"type":"agent_end"`) {
			continue
		}
		cut = append(cut, line)
	}
	// opencode: a real run's tool results, with no error event.
	opencode := replaceOutput(t, capture(t, "opencode/1.18.32/tool-errors.json"), "File not found: /work/project/missing.txt")

	for name, result := range map[string]providers.Result{
		"pi":       providers.PiProvider{}.Parse(1, []byte(strings.Join(cut, "\n"))),
		"opencode": providers.OpencodeProvider{}.Parse(1, []byte(opencode)),
	} {
		t.Run(name, func(t *testing.T) {
			if result.Success {
				t.Fatal("the capture parses as a success; the test wants a failed attempt")
			}
			f := newPauseFixture(t, nil, SchedulerOptions{})
			out := Outcome{Result: result, Failure: providers.FailureOther}
			f.s.classifyServer(pausedServer, 0, &out)
			if out.Failure != providers.FailureOther || out.ServerPause != "" {
				t.Errorf("classified %s %q from the message %q", out.Failure, out.ServerPause, out.Result.ErrorMessage)
			}
		})
	}
}

// A retry with a key that is still wrong is the same pause: it says when that
// one began, so `orch wait --since` does not wake for it again.
func TestAKeyStillWrongKeepsTheTimeItsPauseBegan(t *testing.T) {
	f := classifyFixture(t, upstream(t, "401 Unauthorized"))
	began := state.FormatTS(f.s.now())
	for i := range 3 {
		wait := time.Duration(0)
		if i > 0 {
			wait = serverTimedResume
		}
		f.attempt(t, wait)
	}
	paused := f.eventsOf(EventRoutePaused)
	if len(paused) != 3 {
		t.Fatalf("%d pauses, want 3", len(paused))
	}
	for i, e := range paused[1:] {
		if e.extra["since"] != began {
			t.Errorf("pause %d began %v, want %s", i+2, e.extra["since"], began)
		}
	}

	// The route comes back; a key that goes wrong later is a new pause.
	f.answer(t, "C-1", okResponse())
	f.attempt(t, serverTimedResume)
	q, err := NewTaskQueue([]model.Task{task("C-1", 1, "local/a")})
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	f.backend.mu.Lock()
	f.backend.status["C-1"] = model.StatusTodo
	f.backend.mu.Unlock()
	f.answer(t, "C-1", upstream(t, "401 Unauthorized"))
	f.attempt(t, time.Second)
	paused = f.eventsOf(EventRoutePaused)
	if len(paused) != 4 || paused[3].extra["since"] != nil {
		t.Errorf("pauses = %d, the last began %v, want a new one", len(paused), paused[len(paused)-1].extra["since"])
	}
}
