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
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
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

// Why a server is paused. Only pauseDown is probed.
const pauseDown = "down"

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
	server := providers.ServerURL(route)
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
	probe := s.probe
	if probe == nil {
		probe = func(ctx context.Context, server string) error { return providers.Probe(ctx, nil, server) }
	}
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

// pollServers takes the probes' answers and asks again about the servers that
// are down. It never blocks.
func (s *Scheduler) pollServers(ctx context.Context) {
	for waiting := true; waiting; {
		select {
		case a := <-s.servers.answers: // nil until the first probe
			s.takeAnswer(ctx, a)
		default:
			waiting = false
		}
	}
	for _, st := range s.servers.states {
		if st.paused == pauseDown && !st.checking && !s.now().Before(st.probeAt) {
			s.startProbe(ctx, st)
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

	name, routes := providers.RedactServer(server), s.routesOn(server)
	s.deferReasons[taskID] = deferServerDown + name
	detail := ""
	if cause != nil {
		detail = providers.ScrubServer(cause.Error(), server)
	}
	s.logger().Warn("model server paused; the tasks of its routes wait for it",
		"server", name, "reason", reason, "routes", strings.Join(routes, ", "), "err", detail)
	s.recordServer(ctx, EventRoutePaused, st, map[string]any{"server": name, "routes": routes, "reason": reason})
	if s.Notify != nil && !quiet {
		s.Notify.ServerDown(ctx, name, routes, reason)
	}
}

func (s *Scheduler) resumeServer(ctx context.Context, st *serverState) {
	now := s.now()
	waited := now.Sub(st.since)
	st.paused, st.ups, st.resumedAt = "", 0, now

	name := providers.RedactServer(st.url)
	s.logger().Info("model server answers again", "server", name, "waited", waited.Round(time.Second))
	s.recordServer(ctx, EventRouteResumed, st,
		map[string]any{"server": name, "routes": s.routesOn(st.url), "waited_s": int(waited.Seconds())})
	if s.Notify != nil {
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
