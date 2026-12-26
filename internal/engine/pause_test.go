package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/model"
)

const pausedServer = "http://127.0.0.1:8080/v1"

// pauseNotifier records the server notifications.
type pauseNotifier struct {
	recordingNotifier
	downs []string
	backs []string
}

func (n *pauseNotifier) ServerDown(_ context.Context, server string, routes []string, reason string) {
	n.downs = append(n.downs, fmt.Sprintf("%s %s %s", server, strings.Join(routes, ","), reason))
}

func (n *pauseNotifier) ServerBack(_ context.Context, server string, waited time.Duration) {
	n.backs = append(n.backs, fmt.Sprintf("%s %s", server, waited))
}

// fakeProbe answers for every server, and counts who was asked.
type fakeProbe struct {
	mu    sync.Mutex
	err   error
	asked []string
}

func (p *fakeProbe) probe(_ context.Context, server string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, server)
	return p.err
}

func (p *fakeProbe) set(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *fakeProbe) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.asked)
}

var errRefused = errors.New("connection refused")

func served(server string) model.RouteEntry {
	r := route(model.BackendClaude, "opus", false)
	r.Server = &server
	return r
}

// pauseFixture is a runner fixture whose routes "local/a" has a server, probed
// inline by a fake, and "claude/opus" has none.
type pauseFixture struct {
	*runnerFixture
	probe  *fakeProbe
	notify *pauseNotifier
}

func newPauseFixture(t *testing.T, tasks []model.Task, opts SchedulerOptions) *pauseFixture {
	t.Helper()
	responses := map[string]fakeResponse{}
	for _, tk := range tasks {
		responses[tk.ID] = okResponse()
	}
	f := &pauseFixture{
		runnerFixture: newRunnerFixture(t, tasks, responses, opts),
		probe:         &fakeProbe{},
		notify:        &pauseNotifier{},
	}
	f.s.Routes = map[string]model.RouteEntry{
		"local/a":     served(pausedServer),
		"claude/opus": route(model.BackendClaude, "opus", false),
	}
	f.s.probe = f.probe.probe
	f.s.spawnProbe = func(fn func()) { fn() }
	f.s.Notify = f.notify
	t.Cleanup(f.s.stopProbes)
	return f
}

// after moves the clock and refills once, returning how many started.
func (f *pauseFixture) after(t *testing.T, d time.Duration) int {
	t.Helper()
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
	n, err := f.s.Refill(context.Background())
	if err != nil {
		t.Fatalf("Refill: %v", err)
	}
	return n
}

// pause takes the fixture to a server paused as down.
func (f *pauseFixture) pause(t *testing.T) {
	t.Helper()
	f.probe.set(errRefused)
	f.after(t, 0) // asks
	f.after(t, 200*time.Millisecond)
}

func (f *pauseFixture) eventsOf(types ...string) []recordedEvent {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []recordedEvent
	for _, e := range f.backend.events {
		if slices.Contains(types, e.eventType) {
			out = append(out, e)
		}
	}
	return out
}

func (f *pauseFixture) eventTypes() []string {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []string
	for _, e := range f.backend.events {
		out = append(out, e.eventType)
	}
	return out
}

func TestAServerDownFromTheStartDispatchesNothing(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{UseTaskLocks: true})
	f.probe.set(errRefused)

	for i := range 5 {
		if n := f.after(t, 200*time.Millisecond); n != 0 {
			t.Fatalf("tick %d dispatched %d with the server down", i, n)
		}
		want := "server-down:http://127.0.0.1:8080"
		if i == 0 {
			want = "server-check:http://127.0.0.1:8080"
		}
		if got := f.s.DeferReasons()["C-1"]; got != want {
			t.Errorf("tick %d: defer reason = %q, want %q", i, got, want)
		}
	}

	if got := f.eventTypes(); !slices.Equal(got, []string{EventRoutePaused}) {
		t.Fatalf("events = %v, want only route_paused: no dispatch, no attempt", got)
	}
	e := f.eventsOf(EventRoutePaused)[0]
	wantExtra := "map[reason:down routes:[local/a] server:http://127.0.0.1:8080]"
	if e.taskID != "C-1" || e.backend != "claude" || fmt.Sprint(e.extra) != wantExtra {
		t.Errorf("route_paused = %s/%s %v, want C-1/claude %s", e.taskID, e.backend, e.extra, wantExtra)
	}
	if want := []string{"http://127.0.0.1:8080 local/a down"}; !slices.Equal(f.notify.downs, want) {
		t.Errorf("ServerDown = %q, want %q", f.notify.downs, want)
	}
	if got := f.probe.asked; !slices.Equal(got, []string{pausedServer}) {
		t.Errorf("probed %q, want one probe of the server", got)
	}
	if st, _ := f.s.Queue.Status("C-1"); st != model.StatusTodo {
		t.Errorf("status = %q, want todo", st)
	}
	lock, err := TryAcquireTaskLock(f.s.Opts.StateDir, "C-1")
	if err != nil || lock == nil {
		t.Fatalf("the waiting task's lock is held: %v", err)
	}
	lock.Release()
	if f.s.Sems.Global.Current() != 0 {
		t.Error("a waiting task holds a slot")
	}
}

func TestASlowProbeDoesNotBlockATick(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a"), task("C-2", 1, "claude/opus")}, SchedulerOptions{})
	f.s.spawnProbe = nil // a real goroutine
	answer := make(chan struct{})
	f.s.probe = func(ctx context.Context, _ string) error {
		select {
		case <-answer:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	started := make(chan int, 1)
	go func() {
		n, _ := f.s.Refill(context.Background())
		m, _ := f.s.Refill(context.Background())
		started <- n + m
	}()
	select {
	case n := <-started:
		if n != 1 {
			t.Fatalf("started %d, want the one task with no server", n)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("a tick waited for the probe")
	}

	close(answer)
	f.s.servers.wg.Wait()
	if n := f.after(t, 200*time.Millisecond); n != 1 {
		t.Errorf("started %d once the server answered, want 1", n)
	}
}

func TestTwoUpsResumeAPausedServer(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.pause(t)

	// Nothing is asked before 15 s.
	f.probe.set(nil)
	before := f.probe.count()
	f.after(t, 14*time.Second)
	if f.probe.count() != before {
		t.Fatal("probed again before 15 s")
	}
	// Up, down, up does not resume.
	for _, err := range []error{nil, errRefused, nil} {
		f.probe.set(err)
		f.after(t, 15*time.Second) // asks
		if n := f.after(t, 100*time.Millisecond); n != 0 {
			t.Fatalf("dispatched %d without two ups in a row", n)
		}
	}
	if got := f.eventsOf(EventRouteResumed); len(got) != 0 {
		t.Fatalf("route_resumed after up, down, up: %v", got)
	}
	// The second up in a row does, and the task goes on that very refill.
	f.after(t, 15*time.Second)
	if n := f.after(t, 100*time.Millisecond); n != 1 {
		t.Fatalf("started %d after two ups, want 1", n)
	}
	e := f.eventsOf(EventRouteResumed)
	if len(e) != 1 || e[0].taskID != "C-1" {
		t.Fatalf("route_resumed = %v, want one for C-1", e)
	}
	// Paused at 0.2 s, resumed 14 + 4×15.1 s later, to the second.
	want := "map[routes:[local/a] server:http://127.0.0.1:8080 waited_s:74]"
	if got := fmt.Sprint(e[0].extra); got != want {
		t.Errorf("route_resumed = %s, want %s", got, want)
	}
	if want := []string{"http://127.0.0.1:8080 1m14.4s"}; !slices.Equal(f.notify.backs, want) {
		t.Errorf("ServerBack = %q, want %q", f.notify.backs, want)
	}
}

func TestAServerPausedAgainSoonSendsNoSecondNotice(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration // from the resume to the next failing probe
		downs int
	}{
		{"within 10 minutes", time.Minute, 1},
		{"after 10 minutes", 11 * time.Minute, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The task waits for a full slot, so it keeps asking.
			f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"claude": 1}})
			f.pause(t)
			f.probe.set(nil)
			if !f.s.Sems.TryAcquire("claude") {
				t.Fatal("no slot")
			}
			t.Cleanup(func() { f.s.Sems.Release("claude") })
			for range 2 {
				f.after(t, 15*time.Second)
				f.after(t, 100*time.Millisecond)
			}
			if len(f.eventsOf(EventRouteResumed)) != 1 {
				t.Fatal("the server did not resume")
			}
			f.probe.set(errRefused)
			f.after(t, tt.after) // the answer is stale: asks
			f.after(t, 100*time.Millisecond)

			if got := len(f.eventsOf(EventRoutePaused)); got != 2 {
				t.Errorf("route_paused written %d times, want 2", got)
			}
			if len(f.notify.downs) != tt.downs {
				t.Errorf("ServerDown sent %d times, want %d", len(f.notify.downs), tt.downs)
			}
		})
	}
}

func TestAGoodAnswerLastsTenSeconds(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	ctx := context.Background()
	tk, r := task("C-1", 1, "local/a"), f.s.Routes["local/a"]
	f.s.serverHolds(ctx, tk, r) // asks
	f.s.pollServers(ctx)
	f.mu.Lock()
	f.now = f.now.Add(serverFresh)
	f.mu.Unlock()
	if f.s.serverHolds(ctx, tk, r) || f.probe.count() != 1 {
		t.Fatalf("an answer 10 s old: %d probes, want it used as it is", f.probe.count())
	}
	f.mu.Lock()
	f.now = f.now.Add(time.Second)
	f.mu.Unlock()
	if !f.s.serverHolds(ctx, tk, r) || f.probe.count() != 2 {
		t.Errorf("an answer 11 s old: %d probes, want the task to wait for a new one", f.probe.count())
	}
}

// A task that is ready and waits for a slot has its server asked again before
// the answer expires, so it starts the moment the slot is free.
func TestAWaitingTasksServerIsAskedBeforeTheAnswerExpires(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"claude": 1}})
	if !f.s.Sems.TryAcquire("claude") {
		t.Fatal("no slot")
	}
	f.after(t, 0) // asks
	for range 4 {
		f.after(t, time.Second)
	}
	if got := f.probe.count(); got != 1 {
		t.Fatalf("%d probes in 4 s of waiting for a slot, want 1", got)
	}
	for range 7 {
		f.after(t, time.Second)
	}
	if got := f.probe.count(); got != 3 {
		t.Fatalf("%d probes in 11 s, want the answer renewed every 5 s", got)
	}
	f.s.Sems.Release("claude")
	if n := f.after(t, time.Second); n != 1 {
		t.Errorf("started %d when the slot freed, want 1", n)
	}
}

func TestRoutesOnOneServerShareItsState(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a"), task("C-2", 1, "local/b")}, SchedulerOptions{})
	f.s.Routes["local/b"] = served(pausedServer + "/")
	off := served(model.ServerNone)
	f.s.Routes["local/off"] = off
	f.pause(t)

	if got := f.probe.asked; !slices.Equal(got, []string{pausedServer}) {
		t.Errorf("probed %q, want the one server once", got)
	}
	e := f.eventsOf(EventRoutePaused)
	if len(e) != 1 || fmt.Sprint(e[0].extra["routes"]) != "[local/a local/b]" {
		t.Errorf("route_paused = %v, want one naming both routes", e)
	}
}

// A retry, a failover's route included, is gated like the ready set.
func TestARetryOnAPausedRouteWaits(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, SchedulerOptions{})
	tk, _ := f.s.Queue.Task("C-1")
	f.s.retryQueue = append(f.s.retryQueue, RetryItem{Task: tk, Route: served(pausedServer), Attempt: 2, EarliestAt: f.now})
	f.pause(t)

	if len(f.s.RetryQueue()) != 1 || f.s.Dispatched() != 0 {
		t.Fatalf("queue = %d, dispatched = %d; want the retry to wait", len(f.s.RetryQueue()), f.s.Dispatched())
	}
	want := "a retry of C-1 due 2026-09-12T12:00:00Z (server-down:http://127.0.0.1:8080)"
	if got := f.r.stallSummary(context.Background()); got != want {
		t.Errorf("stall summary = %q, want %q", got, want)
	}
}

// A paused route holds the run open, warns after 30 minutes naming the server,
// and the run finishes once the server is back.
func TestAPausedRouteKeepsTheRunOpen(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.probe.set(errRefused)
	start := f.r.now()
	sleep := f.r.sleep
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if f.r.now().Sub(start) > 31*time.Minute {
			f.probe.set(nil)
		}
	}

	if code := f.runWithin(t, 120*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if st, _ := f.s.Queue.Status("C-1"); st != model.StatusDone {
		t.Errorf("status = %q, want done", st)
	}
	if len(f.notify.stalls) != 1 || !strings.Contains(f.notify.stalls[0], "C-1 ready but not dispatched: server-down:http://127.0.0.1:8080") {
		t.Errorf("stalls = %q, want one naming the server", f.notify.stalls)
	}
	// One probe every 15 s of the wait, not one per tick.
	if got := f.probe.count(); got < 100 || got > 140 {
		t.Errorf("%d probes in 31 minutes, want one every 15 s", got)
	}
}

// Stopping the run cancels a probe that is still out and waits for it.
func TestAStoppedRunLeavesNoProbe(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.s.spawnProbe = nil
	asked := make(chan struct{})
	returned := make(chan struct{})
	f.s.probe = func(ctx context.Context, _ string) error {
		close(asked)
		<-ctx.Done()
		close(returned)
		return ctx.Err()
	}
	go func() {
		<-asked
		f.signals <- os.Interrupt
	}()

	f.runWithin(t, 30*time.Second)

	select {
	case <-returned:
	default:
		t.Error("the run ended with its probe still out")
	}
	if got := f.eventsOf(EventRoutePaused); len(got) != 0 {
		t.Errorf("a cancelled probe paused the server: %v", got)
	}
}

func TestARouteWithNoServerNeverProbes(t *testing.T) {
	// One at a time, so the events have one order.
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "claude/opus"), task("C-2", 2, "local/off")}, SchedulerOptions{GlobalMax: 1})
	f.s.Routes["local/off"] = served(model.ServerNone)
	f.s.spawnProbe = func(func()) { t.Error("a probe was started") }

	if n := f.after(t, 0); n != 1 {
		t.Fatalf("first tick started %d, want 1", n)
	}
	f.runWithin(t, 30*time.Second)
	if f.probe.count() != 0 || f.s.servers.states != nil || len(f.s.DeferReasons()) != 0 {
		t.Errorf("probes = %d, states = %v, reasons = %v; want none", f.probe.count(), f.s.servers.states, f.s.DeferReasons())
	}
	got := f.eventTypes()
	want := []string{EventDispatch, EventSuccess, EventDispatch, EventSuccess, EventSprintDone, EventRunEnded}
	if !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestNothingPrintedHoldsTheServersAddress(t *testing.T) {
	const secret = "http://127.0.0.1:8080/s3cr3t-path-token/v1?key=abcdefghij"
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.s.Routes["local/a"] = served(secret)
	var logs bytes.Buffer
	f.s.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f.probe.set(errors.New(`Get "` + secret + `/models": refused at /s3cr3t-path-token/v1 key=abcdefghij`))
	f.after(t, 0)
	f.after(t, time.Second)
	reasons := fmt.Sprint(f.s.DeferReasons(), f.r.stallSummary(context.Background()))
	f.probe.set(nil)
	for range 3 {
		f.after(t, 15*time.Second)
		f.after(t, time.Second)
	}

	printed := logs.String() + reasons + fmt.Sprint(f.notify.downs, f.notify.backs)
	for _, e := range f.eventsOf(EventRoutePaused, EventRouteResumed) {
		printed += fmt.Sprint(e.extra)
	}
	if !strings.Contains(printed, "127.0.0.1:8080") {
		t.Fatalf("nothing names the server: %s", printed)
	}
	for _, part := range []string{"s3cr3t", "abcdefghij", "/v1", "/models"} {
		if strings.Contains(printed, part) {
			t.Errorf("%q was printed: %s", part, printed)
		}
	}
}

// The server check must not make a capped task's wait look new: budget_skip is
// written when the wait starts, not every time the server is asked again.
func TestAProbeDoesNotRepeatTheBudgetSkip(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.s.Budget = &stubBudget{decision: budget.Decision{Reason: "claude over threshold"}}
	for range 40 {
		f.after(t, time.Second)
	}
	if got := len(f.eventsOf(EventBudgetSkip)); got != 1 {
		t.Errorf("budget_skip written %d times, want 1", got)
	}
}

// Semi mode asks about a task once its server answers, and not again when the
// answer went stale while the operator was thinking.
func TestSemiModeAsksOnceTheServerAnswers(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{Mode: ModeSemi})
	premium := served(pausedServer)
	premium.IsPremium = true
	f.s.Routes["local/a"] = premium
	asked := 0
	f.s.Gate = gateFunc(func(model.Task, string) Decision {
		asked++
		f.mu.Lock()
		f.now = f.now.Add(time.Minute)
		f.mu.Unlock()
		return DecisionDispatch
	})

	f.pause(t)
	if asked != 0 {
		t.Fatalf("asked %d times about a task whose server is down", asked)
	}
	f.probe.set(nil)
	started := 0
	for range 4 {
		started += f.after(t, 15*time.Second)
		started += f.after(t, time.Second)
	}
	if asked != 1 || started != 1 {
		t.Errorf("asked = %d, started = %d; want 1 and 1", asked, started)
	}
}

// A probe cut by the run's own context says nothing about the server.
func TestACancelledProbeDoesNotPause(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.probe.set(fmt.Errorf("model server: %w", context.Canceled))
	f.after(t, 0)
	f.after(t, time.Second)
	if got := f.eventsOf(EventRoutePaused); len(got) != 0 || len(f.notify.downs) != 0 {
		t.Errorf("paused on a cancelled probe: %v", got)
	}
}
