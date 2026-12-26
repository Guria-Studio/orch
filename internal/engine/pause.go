package engine

// A route's model server that does not answer is not the task's failure (F29):
// the routes on it are paused, their tasks wait with no attempt spent, and the
// run resumes them once the server answers again. What this run knows of each
// server is in memory: a new run probes and finds out.
//
// The state belongs to the run loop. A probe runs off it and only sends its
// answer, which the next Refill takes.

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

const (
	// serverFresh is how long a good answer lets the server's routes dispatch.
	serverFresh = 10 * time.Second
	// serverProbeEvery is how often a server that is down is asked again.
	serverProbeEvery = 15 * time.Second
	// serverUpsToResume is the good answers in a row that resume it.
	serverUpsToResume = 2
	// serverQuiet is how soon after resuming a new pause sends no notice.
	serverQuiet = 10 * time.Minute
)

// Why a server is paused. Only pauseDown is probed: with the other two the
// server was already answering, so they are resumed by time.
const (
	pauseDown    = "down"
	pauseKey     = "key"
	pauseFailing = "failing"
)

const (
	// serverRetryIn is how long a server_down attempt waits to run again.
	serverRetryIn = 15 * time.Second
	// serverFailsToPause is the server_down attempts in a row, with the probe
	// up, that pause a server as failing.
	serverFailsToPause = 3
	// serverFreePerTask is the server_down attempts in a row, with the server
	// answering, that a task is given without spending a try. Without a bound,
	// a task that only looks like its server's failure runs for ever.
	serverFreePerTask = 5
	// serverTimedResume is how long a key or failing pause lasts.
	serverTimedResume = 10 * time.Minute
)

// keyRejected is what an attempt on a rejected key records, in place of the
// agent's message, which may repeat part of the key.
const keyRejected = "the server rejects the key"

// What an attempt's error message says about its server, in lower case. Only
// the message is matched, never the output: a tool the agent ran may print any
// of these about something else.
var (
	keyMarkers     = []string{"unauthorized", "forbidden", "invalid api key"}
	keyStatus      = statusCode(`40[13]`)
	refusedMarkers = []string{"econnrefused", "connection refused", "connection error", "enotfound", "fetch failed",
		// The connection cut half way, which is how a tunnel fails.
		"econnreset", "socket hang up"}
	// The whole message only: the word is in too many others.
	terminatedError = regexp.MustCompile(`^(\w*error: )?terminated\.?$`)
	failingMarkers  = []string{"internal server error", "bad gateway", "service unavailable", "gateway timeout", "out of memory"}
	failingStatus   = statusCode(`50[0234]`)
)

// statusCode matches code where it is a whole number: "12,403" holds none.
func statusCode(code string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^\w.,]|(^|\D)[.,])` + code + `($|[^\w.,]|[.,]($|\D))`)
}

// The defer reasons of a task waiting on its server, before the redacted
// address.
const (
	deferServer      = "server-"
	deferServerCheck = deferServer + "check:"
	deferServerDown  = deferServer + "down:"
)

// serverState is what the run knows of one server.
type serverState struct {
	// url is the address probed, and the state's key.
	url      string
	checking bool // a probe is out
	// upAt is when the probe that last answered well was sent.
	upAt time.Time
	// paused is why its routes wait, "" when they do not.
	paused    string
	since     time.Time // when it was paused
	resumedAt time.Time // when it last resumed
	probeAt   time.Time // when a paused server is asked again
	ups       int       // good answers in a row while paused
	fails     int       // server_down attempts in a row with the probe up
	announced bool      // this pause's ServerDown was sent
	// keySince is when the server began to reject its key, until an attempt on
	// it ends some other way.
	keySince time.Time
	// taskID and backend are the task that found the server, which its events
	// carry.
	taskID, backend string
}

type probeAnswer struct {
	server string
	sent   time.Time
	err    error
}

// serverGate holds the servers' states and the probes that are out. The zero
// value is ready, and a run whose routes have no server never fills it.
type serverGate struct {
	states  map[string]*serverState
	answers chan probeAnswer
	// ctx ends the probes that are still out when the run ends.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// serverOf is the address the route's model server is probed and remembered
// by, "" when it has none. A final slash is not another server.
func serverOf(route model.RouteEntry) string {
	server := providers.ServerURL(route, providers.PiAgentDir())
	u, err := url.Parse(server)
	if err != nil {
		return server
	}
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), strings.TrimRight(u.RawPath, "/")
	return u.String()
}

func (s *Scheduler) serverState(server string) *serverState {
	if s.servers.states == nil {
		s.servers.states = map[string]*serverState{}
	}
	st := s.servers.states[server]
	if st == nil {
		st = &serverState{url: server}
		s.servers.states[server] = st
	}
	return st
}

// serverHolds reports whether task must wait for route's server: it is paused,
// or has no good answer in the last serverFresh, which sends a probe.
func (s *Scheduler) serverHolds(ctx context.Context, task model.Task, route model.RouteEntry) bool {
	server := serverOf(route)
	// Work an earlier run left is verified with no agent, so no server.
	if _, left := s.unverified[task.ID]; left || server == "" {
		return false
	}
	st := s.serverState(server)
	name := providers.RedactServer(server)
	if st.paused != "" {
		s.deferReasons[task.ID] = deferServerDown + name
		return true
	}
	current := s.deferReasons[task.ID]
	if !st.upAt.IsZero() && s.now().Sub(st.upAt) <= serverFresh {
		if strings.HasPrefix(current, deferServer) {
			delete(s.deferReasons, task.ID)
		}
		return false
	}
	// Another reason stays: the budget gate and others tell by it that a
	// wait is not new, and would record it again after every check.
	if current == "" || strings.HasPrefix(current, deferServer) {
		s.deferReasons[task.ID] = deferServerCheck + name
	}
	if !st.checking {
		st.taskID, st.backend = task.ID, string(route.Backend)
		s.startProbe(ctx, st)
	}
	return true
}

func (s *Scheduler) startProbe(ctx context.Context, st *serverState) {
	g := &s.servers
	if g.cancel == nil {
		g.ctx, g.cancel = context.WithCancel(ctx)
		// One probe at a time per server, and no more servers than routes.
		g.answers = make(chan probeAnswer, len(s.Routes)+1)
	}
	probe := s.prober()
	spawn := s.spawnProbe
	if spawn == nil {
		spawn = func(f func()) { go f() }
	}
	st.checking = true
	sent := s.now()
	st.probeAt = sent.Add(serverProbeEvery)
	probeCtx, answers, server := g.ctx, g.answers, st.url
	g.wg.Add(1)
	spawn(func() {
		defer g.wg.Done()
		answer := probeAnswer{server: server, sent: sent, err: probe(probeCtx, server)}
		select {
		case answers <- answer:
		case <-probeCtx.Done():
		}
	})
}

func (s *Scheduler) prober() func(context.Context, string) error {
	if s.probe != nil {
		return s.probe
	}
	return func(ctx context.Context, server string) error { return providers.Probe(ctx, nil, server) }
}

// pollServers takes the probes' answers, asks again about the servers that are
// down and resumes those whose timed pause is over. It never blocks.
func (s *Scheduler) pollServers(ctx context.Context) {
	for waiting := true; waiting; {
		select {
		case a := <-s.servers.answers: // nil until the first probe
			s.takeAnswer(ctx, a)
		default:
			waiting = false
		}
	}
	for url, st := range s.servers.states {
		// The address left pi's models.json: no route waits for it, and it
		// would be asked, and shown as down, for the rest of the run.
		if st.paused != "" && len(s.routesOn(url)) == 0 {
			// Its end is recorded and not announced: nothing answered.
			st.announced = false
			s.resumeServer(ctx, st)
			delete(s.servers.states, url)
			continue
		}
		switch st.paused {
		case pauseDown:
			if !st.checking && !s.now().Before(st.probeAt) {
				s.startProbe(ctx, st)
			}
		case pauseKey, pauseFailing:
			if s.now().Sub(st.since) < serverTimedResume {
				continue
			}
			if st.paused == pauseFailing {
				// One more such failure pauses it again.
				st.fails = serverFailsToPause - 1
			}
			s.resumeServer(ctx, st)
		}
		// A muted pause that lasts is said after all: the last message the
		// person has says the server answers.
		if st.paused != "" && !st.announced && s.now().Sub(st.since) >= serverQuiet {
			s.announcePause(ctx, st)
		}
	}
}

// probing reports whether an answer is on its way.
func (s *Scheduler) probing() bool {
	for _, st := range s.servers.states {
		if st.checking {
			return true
		}
	}
	return false
}

// keepAnswersFresh asks again, before the answer expires, about the server of a
// task that is ready and waits for something else: a slot freed while a stale
// answer is asked again would go to a task of lower priority.
func (s *Scheduler) keepAnswersFresh(ctx context.Context) {
	if len(s.servers.states) == 0 {
		return
	}
	refresh := func(task model.Task, route model.RouteEntry) {
		st := s.servers.states[serverOf(route)]
		if st == nil || st.paused != "" || st.checking || st.upAt.IsZero() || s.now().Sub(st.upAt) < serverFresh/2 {
			return
		}
		st.taskID, st.backend = task.ID, string(route.Backend)
		s.startProbe(ctx, st)
	}
	for _, item := range s.retryQueue {
		refresh(item.Task, s.routeFor(item.Route))
	}
	for _, task := range s.Queue.Ready(ReadyOpts{
		InFlight: s.inFlightIDs(), Only: s.Opts.Only, Deferred: s.deferred, Waiting: s.retryQueueIDs(),
	}) {
		if !s.mayStart(task.ID) {
			continue
		}
		if _, route, ok, err := s.currentRoute(ctx, task); ok && err == nil {
			refresh(task, route)
		}
	}
}

// approvalOf is what a yes in semi mode was said to: the task's definition and
// the route it would run on. Anything that changes either is asked about again.
func approvalOf(task model.Task, route model.RouteEntry) string {
	task.Status, task.Comments = "", nil
	raw, err := json.Marshal(struct {
		Task  model.Task
		Route model.RouteEntry
	}{task, route})
	if err != nil {
		return "" // never matches: the operator is asked
	}
	return string(raw)
}

// dropStaleApprovals forgets the yes of a task that is no longer waiting to
// start: blocked, done or moved by someone.
func (s *Scheduler) dropStaleApprovals() {
	for id := range s.approved {
		if status, ok := s.Queue.Status(id); !ok || status != model.StatusTodo {
			delete(s.approved, id)
		}
	}
}

func (s *Scheduler) takeAnswer(ctx context.Context, a probeAnswer) {
	st := s.serverState(a.server)
	st.checking = false
	if errors.Is(a.err, context.Canceled) {
		return // the run is stopping
	}
	switch {
	case st.paused == "":
		if a.err == nil {
			st.upAt = a.sent
			return
		}
		s.pauseServer(ctx, st.url, pauseDown, st.taskID, st.backend, a.err)
	case st.paused != pauseDown || a.sent.Before(st.since):
		// An answer from before the pause says nothing about it.
	case a.err != nil:
		st.ups = 0
	default:
		if st.ups++; st.ups >= serverUpsToResume {
			st.upAt = a.sent
			s.resumeServer(ctx, st)
		}
	}
}

// pauseServer makes every route on server wait, for reason. taskID and backend
// are of the task that found it, and cause what it found. A server already
// paused stays as it is.
func (s *Scheduler) pauseServer(ctx context.Context, server, reason, taskID, backend string, cause error) {
	st := s.serverState(server)
	if st.paused != "" {
		return
	}
	now := s.now()
	quiet := !st.resumedAt.IsZero() && now.Sub(st.resumedAt) < serverQuiet
	st.paused, st.since, st.ups, st.upAt = reason, now, 0, time.Time{}
	st.probeAt = now.Add(serverProbeEvery)
	st.taskID, st.backend = taskID, backend
	st.announced = false

	name, routes := providers.RedactServer(server), s.routesOn(server)
	s.deferReasons[taskID] = deferServerDown + name
	detail := ""
	if cause != nil {
		detail = providers.ScrubServer(cause.Error(), server)
	}
	s.logger().Warn("model server paused; the tasks of its routes wait for it",
		"server", name, "reason", reason, "routes", strings.Join(routes, ", "), "err", detail)
	extra := map[string]any{"server": name, "routes": routes, "reason": reason}
	if reason == pauseKey {
		if st.keySince.IsZero() {
			st.keySince = now
		} else {
			// The same pause, after a retry: the attention item keeps its date.
			extra["since"] = state.FormatTS(st.keySince)
		}
	}
	s.recordServer(ctx, EventRoutePaused, st, extra)
	if !quiet {
		s.announcePause(ctx, st)
	}
}

func (s *Scheduler) announcePause(ctx context.Context, st *serverState) {
	st.announced = true
	if s.Notify != nil {
		s.Notify.ServerDown(ctx, providers.RedactServer(st.url), s.routesOn(st.url), st.paused)
	}
}

func (s *Scheduler) resumeServer(ctx context.Context, st *serverState) {
	now := s.now()
	waited := now.Sub(st.since)
	// A timed pause ends without the server having said anything.
	answered := st.paused == pauseDown
	st.paused, st.ups, st.resumedAt = "", 0, now

	name := providers.RedactServer(st.url)
	s.logger().Info("model server resumed; its tasks try again", "server", name, "waited", waited.Round(time.Second))
	s.recordServer(ctx, EventRouteResumed, st,
		map[string]any{"server": name, "routes": s.routesOn(st.url), "waited_s": int(waited.Seconds())})
	// A pause nobody was told of ends without a message.
	if s.Notify != nil && answered && st.announced {
		s.Notify.ServerBack(ctx, name, waited)
	}
}

func (s *Scheduler) recordServer(ctx context.Context, eventType string, st *serverState, extra map[string]any) {
	if s.Backend == nil {
		return
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, eventType, st.taskID, st.backend, extra); err != nil {
		s.logger().Error("recording the model server's state failed", "event", eventType, "task", st.taskID, "err", err)
	}
}

// classifyServer says whether a failed attempt on a route with a server is the
// server's failure, not the task's. It runs in the supervising goroutine, so it
// may ask the server and touches no state of the run loop: downs is the task's
// serverDowns as it was at the spawn.
func (s *Scheduler) classifyServer(server string, downs int, out *Outcome) {
	if server == "" {
		return
	}
	// Only the CLI's own error says anything: a line of its output may be a
	// tool's. A timeout's message is orch's, with a number of seconds in it.
	message := ""
	if !out.TimedOut && out.Result.ErrorStructured {
		message = strings.ToLower(out.Result.ErrorMessage)
	}
	pause, probeErr := "", error(nil)
	if containsAny(message, keyMarkers) || keyStatus.MatchString(message) {
		pause = pauseKey
	} else if err := s.prober()(context.Background(), server); err != nil {
		pause, probeErr = pauseDown, err
	} else if !containsAny(message, refusedMarkers) && !containsAny(message, failingMarkers) &&
		!failingStatus.MatchString(message) && !terminatedError.MatchString(message) {
		return
	}
	if pause == pauseKey {
		out.Result.ErrorMessage = keyRejected
	} else {
		out.Result.ErrorMessage = providers.ScrubServer(out.Result.ErrorMessage, server)
	}
	// A server that does not answer is waited for, however long it takes, and
	// so is a rejected key, which is a person's to fix.
	if pause == "" && downs >= serverFreePerTask {
		out.ServerOver = true
		return
	}
	out.ServerPause, out.ServerErr = pause, probeErr
	out.Failure = providers.FailureServerDown
	// The server's failure is not the provider running out of quota.
	out.Result.QuotaExhausted = false
}

func containsAny(text string, markers []string) bool {
	return slices.ContainsFunc(markers, func(m string) bool { return strings.Contains(text, m) })
}

// countServer takes what a finished attempt says about its route's server:
// pauses it, or counts it towards failing, and counts it against its task's
// free attempts. Any other end sets both counts to zero; the task's only its
// own end does.
func (s *Scheduler) countServer(ctx context.Context, entry *InFlight, out Outcome) {
	server := entry.Server
	if server == "" {
		return
	}
	switch id := entry.Task.ID; {
	case out.Failure == providers.FailureServerDown && out.ServerPause == "":
		if s.serverDowns == nil {
			s.serverDowns = map[string]int{}
		}
		s.serverDowns[id]++
	case out.Failure != providers.FailureServerDown && !out.ServerOver:
		delete(s.serverDowns, id)
	}
	st := s.serverState(server)
	reason := out.ServerPause
	switch {
	case out.Failure != providers.FailureServerDown:
		st.fails, st.keySince = 0, time.Time{}
		return
	case reason == "":
		if st.fails++; st.fails < serverFailsToPause {
			return
		}
		reason = pauseFailing
	}
	s.pauseServer(ctx, server, reason, entry.Task.ID, string(entry.Route.Backend), out.ServerErr)
}

// waitForServer puts a server_down attempt back in line: the same number and
// route, serverRetryIn later, on top of the work it left. It is no try of the
// task's, so no retry note, no escalation and no event of a retry.
func (s *Scheduler) waitForServer(ctx context.Context, entry *InFlight, out Outcome) error {
	id := entry.Task.ID
	if s.Worktree != nil && s.Opts.WorktreeMode && entry.Conflict != nil {
		// Mid-merge: nothing to commit, and nothing of it removed.
		s.retryWorktree[id] = entry.Dispatch.Cwd
	} else if s.Worktree != nil && s.Opts.WorktreeMode {
		cwd := entry.Dispatch.Cwd
		// commitWork removes the feedback file, which the next agent, a redo
		// of this one, is still to read.
		feedbackPath := filepath.Join(cwd, CIFeedbackFile)
		feedback, feedbackErr := os.ReadFile(feedbackPath) // #nosec G304 -- the engine's own file in its worktree
		if why := s.commitWork(ctx, id, cwd); why != "" {
			return s.blockTask(ctx, entry, truncateReason(why), out)
		}
		if feedbackErr == nil {
			if err := os.WriteFile(feedbackPath, feedback, 0o600); err != nil { // #nosec G703 -- the same file, read just above
				s.logger().Error("keeping the feedback file failed; the next attempt runs without it", "task", id, "err", err)
			}
		}
		s.retryWorktree[id] = cwd
	}
	// What this attempt was given, the next one is given again.
	if entry.LastFailure != "" {
		s.lastFailure[id] = entry.LastFailure
	}
	if entry.Conflict != nil {
		s.conflictRetry[id] = entry.Conflict
	}
	s.logger().Warn("the model server failed, not the task; it runs again", "task", id,
		"attempt", entry.Attempt, "in", serverRetryIn)
	if err := s.Queue.MarkTodo(id); err != nil {
		s.logger().Error("resetting to todo failed", "task", id, "err", err)
	}
	if s.Backend != nil {
		if err := transitionThroughTodo(ctx, s.Backend, id, model.StatusTodo,
			"its model server failed; the attempt does not count"); err != nil {
			s.logger().Error("recording todo failed", "task", id, "err", err)
		}
	}
	s.retryQueue = append(s.retryQueue, RetryItem{
		Task: entry.Task, Route: entry.Route, Attempt: entry.Attempt, EarliestAt: s.now().Add(serverRetryIn),
	})
	return nil
}

// routesOn are the keys of the routes whose server is this one, sorted.
func (s *Scheduler) routesOn(server string) []string {
	var keys []string
	for key, route := range s.Routes {
		if serverOf(route) == server {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// stopProbes cancels the probes that are out and waits for them: a run leaves
// no goroutine behind.
func (s *Scheduler) stopProbes() {
	if s.servers.cancel == nil {
		return
	}
	s.servers.cancel()
	s.servers.wg.Wait()
}
