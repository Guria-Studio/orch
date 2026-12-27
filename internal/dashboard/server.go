package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/publish/snapshot"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/tunnel"
	"github.com/Guria-Studio/orch/internal/update"
)

// Server is the dashboard's HTTP surface.
//
// Ported from `create_app` in `orchestrator/dashboard/server.py`, minus
// FastAPI: the routes are plain handlers on a `http.ServeMux` and the access
// model is a decorator rather than middleware (see access.go for why).
//
// What this file owns is the plumbing — listening, routing, shutting down.
// Which routes exist is routes.go; who may reach them is access.go; serving
// the SPA is spa.go, which this never wraps.
type Server struct {
	cfg   Config
	paths config.Paths
	mux   *http.ServeMux
	http  *http.Server
	log   *slog.Logger
	state StateReader
	// ready is closed once Serve has a listener (or has failed to get one),
	// and boundAddr is what it bound. Both exist because `port: 0` is legal
	// and means "any free one": without them a caller that asked for an
	// ephemeral port has no way to learn which one it got, so the one config
	// a test or a tunnel wants most is the one it cannot use.
	ready     chan struct{}
	mu        sync.Mutex
	boundAddr string
	// now is the clock of the reads that say how long ago something was.
	now func() time.Time
	// static is the SPA handler, mounted at "/" and deliberately NOT gated.
	static http.Handler
	// portal and snapshot are Options.Portal and Options.Snapshot.
	portal        fs.FS
	snapshot      func(ctx context.Context) (snapshot.Snapshot, error)
	evidenceMedia func(sitePath string) (string, bool)
	// version and releases are Options.Version and Options.Releases.
	version  string
	releases func(ctx context.Context) ([]update.Release, error)
	// cliLatest is Options.CLILatest.
	cliLatest doctor.LatestFunc
	// steer is Options.Steer.
	steer *project.Steer
	// findings is Options.Findings.
	findings *FindingsDesk
	flow     ProjectFlow
	// editor is Options.Editor.
	editor *project.TaskEditor
	// knowledge is Options.Knowledge.
	knowledge *knowledge.Editor
	// curate is Options.Curate; curating is set while one it started runs.
	curate   func(ctx context.Context, out io.Writer, confirm func(taskID string) bool) error
	curating atomic.Bool
	// curated, when set (tests only), is called once a curation it started
	// ended and the next one may start.
	curated func()
	// tunnel is what the two tunnel routes need: whether it is configured,
	// and the manager when it is. Zero value = not configured, which is what
	// every project that has never set one up has.
	tunnel tunnelDeps
	// fallbackTokenHash is HashToken(cfg.Token), computed once here rather
	// than on every request. expectedTokenHash falls back to it whenever
	// the database has no rotated token for this project — the config/flag
	// value doesn't change while the process runs, so there is nothing to
	// re-resolve about it the way there is for the database's.
	fallbackTokenHash string
	// tools is the last doctor.Tools answer, for the sidebar's missing count.
	tools toolsCache
}

// StateReader is the slice of the state backend the dashboard reads.
//
// Narrow and read-only by construction: reads never go through a writer, and
// the profile guard rests on that. The local operator's edits (task edits,
// steering, review, config, knowledge, findings) are separate routes that go
// through the same functions as the CLI commands, never through this
// interface and never by driving the engine (CHECKLIST rule 13).
type StateReader interface {
	// StatusReader is the live status of every task, which every task-shaped
	// view overlays on tasks.json (project.Hydrate). The dashboard asks it
	// through project (Runtime, RuntimeOf, DoneRuntime) and filters in
	// memory where it needs the unfiltered totals in the same response.
	project.StatusReader
	// AllEvents is the event log across every task, oldest first. n <= 0
	// means all of it. The log view reads the tail; the per-task figures
	// (hours spent, last updated) are derived from the whole thing.
	AllEvents(ctx context.Context, n int) ([]project.Event, error)
	// LastEvent is the newest event of the project, false when it has none.
	// The portfolio row asks it, which must not read the log.
	LastEvent(ctx context.Context) (project.Event, bool, error)
	// AllSpend is every spend row newer than `since`, across every backend.
	// The metrics page asks for all of history; the budget summary asks for
	// today.
	AllSpend(ctx context.Context, since time.Time) ([]project.Spend, error)
	// SpendSince is one provider's rolling window, and it is here because
	// `budget.Gate` takes exactly this method: the dashboard reports the same
	// numbers the dispatch guardrail enforces by asking the same gate, rather
	// than by recomputing a window that could drift from it.
	SpendSince(ctx context.Context, backend string, since time.Time) ([]project.Spend, error)

	// CountDoneLastNDays is the numerator of velocity: tasks that finished
	// inside the window.
	CountDoneLastNDays(ctx context.Context, days int) (int, error)
	// ProviderStates is which providers the operator turned off, for the
	// Providers and quota page.
	ProviderStates(ctx context.Context) ([]project.ProviderState, error)
	// LastEventByTask is the newest event per task id, which is how a blocked
	// task explains itself. The sprint panel asks only about the blocked ones.
	LastEventByTask(ctx context.Context, taskIDs []string) (map[string]project.Event, error)
	// ServerEvents is the paused and resumed model servers from since on,
	// oldest first: the attention list reads them while a run is live.
	ServerEvents(ctx context.Context, since time.Time) ([]project.Event, error)
	// Events is one task's last n events, oldest first: its own history, which
	// the rest of the project's log does not push out.
	Events(ctx context.Context, taskID string, n int) ([]project.Event, error)

	// LatestEventID is where a live tail starts, so it carries only what
	// happens after the client connected.
	LatestEventID(ctx context.Context) (int64, error)
	// EventsSince is what that tail polls, keyed on the row id rather than on
	// a timestamp — see state.EventsSince for why.
	EventsSince(ctx context.Context, afterID int64, limit int) ([]project.Event, error)

	// RunInfoReader (LatestRun, RunEnd and InFlightDispatches) is what
	// project.ReadRun judges the latest run by, for /api/now and the
	// portfolio; the dispatches are also the agents /api/now shows at work.
	project.RunInfoReader

	// Attempts is every finished attempt, for /api/agent-metrics (#538).
	Attempts(ctx context.Context) ([]project.Attempt, error)

	// StakeholderToken is this project's rotated stakeholder token hash, if
	// any (G8.2/F3.3) — resolved fresh on every gated request (see
	// expectedTokenHash) rather than once at startup, so
	// `orch dashboard token rotate` takes effect without a restart.
	StakeholderToken(ctx context.Context) (tokenHash string, rotatedAt time.Time, ok bool, err error)
}

// TunnelOptions is the tunnel half of Options, kept as its own type so a
// caller that has no tunnel says so by leaving one field alone.
type TunnelOptions struct {
	Enabled bool
	// Command overrides the binary (tests); empty means cloudflared.
	Command string
	// URLParseTimeoutS is tunnel.url_parse_timeout_s.
	URLParseTimeoutS int
	Manager          *tunnel.Manager
}

// Options are what New needs beyond the config.
type Options struct {
	// Paths locates the project this dashboard reports on.
	Paths config.Paths
	// Static serves the built SPA. Required: a dashboard with no UI is a
	// JSON API nobody asked for, and a nil handler here would 404 the shell
	// while every API route worked — a failure that looks like a broken
	// build rather than a missing argument.
	Static http.Handler
	// State is the backend the read endpoints query.
	State StateReader
	// Tunnel is optional: the zero value means "no tunnel configured", and
	// `/api/tunnel/status` then answers 404 rather than pretending idle.
	Tunnel TunnelOptions
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// Portal is the client portal bundle (publish.Bundle), served at
	// /stakeholder/. Optional: nil keeps /stakeholder/ a data prefix only.
	Portal fs.FS
	// Snapshot builds the document the portal reads at
	// /stakeholder/data.json — the same builder `orch publish` uses, passed
	// in so this package never assembles one of its own.
	Snapshot func(ctx context.Context) (snapshot.Snapshot, error)
	// EvidenceMedia finds the file behind an evidence video or poster the
	// snapshot names (evidence/<hash>/<name>, #520); nil serves none.
	EvidenceMedia func(sitePath string) (string, bool)
	// Version is the running orch's; Releases lists orch's releases for the
	// What's new page (update.Check behind the CLI). nil Releases: update
	// checks are off.
	Version  string
	Releases func(ctx context.Context) ([]update.Release, error)
	// CLILatest reads an agent CLI's latest release for the Tools page
	// (#448); nil leaves it out. update.check_clis: false also does.
	CLILatest doctor.LatestFunc
	// Steer is what the stop and note endpoints write through (#356). Nil
	// turns them off. It is the one write the dashboard makes to the
	// project's state, and it writes requests the run acts on — the same
	// ones `orch task stop|note` write.
	Steer *project.Steer
	// Editor is what the task add and edit endpoints write tasks.json
	// through (v0.22) — the same editor as `orch task add|edit|set`. Nil
	// turns them off.
	Editor *project.TaskEditor
	// Knowledge is what the Knowledge page reads the lessons from and writes
	// them through (#453) — the same editor as `orch knowledge add|rm`. Nil
	// turns its endpoints off.
	Knowledge *knowledge.Editor
	// Curate is `orch knowledge curate` (#452), for the Knowledge page's
	// Curate now: it writes what the curation would do and cost to out, then
	// asks confirm with its task id; true dispatches it and Curate returns
	// when that run ends. Nil turns its endpoints off.
	Curate func(ctx context.Context, out io.Writer, confirm func(taskID string) bool) error
	// Findings is the agents' reports about orch, for the Findings page to
	// preview and send (#536). Nil shows an empty queue.
	Findings *FindingsDesk
	// Flow is the welcome page's plan and apply steps for this project, and
	// a run of it (#548) — internal/cli's, the same ones `orch start` takes.
	// Nil turns /api/flow off.
	Flow ProjectFlow
}

// New builds a server. It does not listen; Serve does.
func New(cfg Config, opts Options) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if opts.Static == nil {
		return nil, errors.New("dashboard: no SPA handler — see internal/dashboard/spa.go")
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}

	s := &Server{
		cfg:    cfg,
		paths:  opts.Paths,
		mux:    http.NewServeMux(),
		log:    log,
		state:  opts.State,
		static: opts.Static,
		portal: opts.Portal,

		snapshot:      opts.Snapshot,
		evidenceMedia: opts.EvidenceMedia,
		version:       opts.Version,
		releases:      opts.Releases,
		cliLatest:     opts.CLILatest,
		steer:         opts.Steer,
		editor:        opts.Editor,
		knowledge:     opts.Knowledge,
		curate:        opts.Curate,
		findings:      opts.Findings,
		flow:          opts.Flow,
		tunnel: tunnelDeps{
			Command:          opts.Tunnel.Command,
			URLParseTimeoutS: opts.Tunnel.URLParseTimeoutS,
			Manager:          opts.Tunnel.Manager,
		},
		fallbackTokenHash: HashToken(cfg.Token),
		ready:             make(chan struct{}),
		now:               time.Now,
	}
	s.tunnel.enabled.Store(opts.Tunnel.Enabled)
	s.registerRoutes()
	s.http = &http.Server{
		Addr:    cfg.Addr(),
		Handler: capture.HTTP(s.mux),
		// A dashboard reads a SQLite file and answers; nothing here should
		// take ten seconds. The write timeout is the one that matters when
		// the read endpoints land: a slow query holding a connection is the
		// shape that starves the single writer.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s, nil
}

// Ready is closed once Serve has finished with the listener — bound, or failed
// to bind. A waiter is released either way: a channel that only closes on
// success is a deadlock the first time a port is taken.
//
// After it closes, BoundAddr is the address, or "" if the listen failed.
func (s *Server) Ready() <-chan struct{} { return s.ready }

// BoundAddr is the address the listener actually got, which is not
// cfg.Addr() when the configured port is 0.
func (s *Server) BoundAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.boundAddr
}

// Handler exposes the mux, for a test that wants to drive the routes without
// a listener.
func (s *Server) Handler() http.Handler { return s.mux }

// Serve listens and blocks until the context is cancelled, then shuts down
// gracefully.
//
// The listener is opened before this returns control, so a caller that prints
// the URL prints one that already answers. Python's own runner prints it
// before uvicorn binds, which produces a URL that 404s for the first moment
// somebody is fast enough to click it.
func (s *Server) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		close(s.ready)
		return fmt.Errorf("listen on %s: %w", s.cfg.Addr(), err)
	}
	s.mu.Lock()
	s.boundAddr = ln.Addr().String()
	s.mu.Unlock()
	close(s.ready)
	s.log.Info("dashboard listening",
		"addr", ln.Addr().String(), "profile", string(s.cfg.Profile))

	errCh := make(chan error, 1)
	go func() {
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	// A fixed grace period rather than the caller's context: the context is
	// already cancelled, so passing it would make Shutdown return instantly
	// and drop every request in flight — which is the bug this pattern is
	// usually written to avoid and usually still contains.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.http.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("dashboard shutdown: %w", err)
	}
	return <-errCh
}

// ---- route registration ----------------------------------------------------

// route is one registered endpoint.
//
// `name` is Python's route name and is what the stakeholder allow-list matches
// on, so it is not decoration: changing one silently changes who can reach the
// route. They are the same strings `DEFAULT_STAKEHOLDER_ROUTES` uses.
type route struct {
	pattern string
	name    string
	handler http.HandlerFunc
}

// gated wraps a handler with the access model.
//
// Every data route goes through this and the SPA handler does not. That is the
// whole design: public is the default for what the static handler serves, so
// there is no path classification to get wrong, and a route registered without
// `gated` is a visible omission here rather than an invisible hole in a prefix
// list in another file.
func (s *Server) gated(r route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// While the tunnel is up the internet can reach this listener, and
		// no profile's rules were written for that: a relayed request needs a
		// token before anything else is decided (tunnelroutes.go).
		if s.tunnelUp() && !isLocalRequest(req) {
			verdict, portal := s.tunnelledVerdict(req, r.name)
			switch verdict {
			case Unauthorized:
				writePlain(w, http.StatusUnauthorized, "unauthorized")
				return
			case Forbidden:
				writePlain(w, http.StatusForbidden, "forbidden")
				return
			}
			if portal {
				req = req.WithContext(context.WithValue(req.Context(), portalViewKey{}, true))
			}
		}
		// The listening address's gate (#537). A tunnelled request was
		// judged above, by the tunnel's own rule, and carries the tunnel's
		// Host.
		if !s.tunnelUp() || isLocalRequest(req) {
			switch s.bindVerdict(req) {
			case Unauthorized:
				writePlain(w, http.StatusUnauthorized, "unauthorized")
				return
			case Forbidden:
				writePlain(w, http.StatusForbidden, "forbidden")
				return
			}
		}
		var expectedHash string
		// The operator profile never gates anything (decide's own first
		// check), so there is nothing to resolve — skipping the database
		// read here is what keeps an operator dashboard, the common case,
		// from taking one extra SQLite query per request for a check whose
		// answer is always "allow" anyway.
		if s.cfg.Profile != ProfileOperator {
			expectedHash = s.expectedTokenHash(req.Context())
		}
		switch s.cfg.decide(req.URL.Path, r.name, tokenFrom(req), expectedHash) {
		case Unauthorized:
			writePlain(w, http.StatusUnauthorized, "unauthorized")
		case Forbidden:
			writePlain(w, http.StatusForbidden, "forbidden")
		default:
			r.handler(w, req)
		}
	})
}

// expectedTokenHash resolves the hash a supplied token must match, fresh on
// every call.
//
// The database wins whenever this project has a row (G8.2/F3.3): a caller
// running `orch dashboard token rotate` against an already-running
// dashboard changes what the very next request compares against, with no
// restart.
//
// A read error is NOT the same as "no row", and must not be treated as
// one: "this project never rotated a token" (ok=false, err=nil) means the
// config/flag fallback is exactly correct, but "the database couldn't
// answer" (err != nil) says nothing about whether a row exists. Falling
// back to config.yaml/--token in that case would resurrect a token an
// operator deliberately rotated away — the database might hold today's
// real token while a lock, a moved file, or a full disk is the only reason
// this read failed, and that's precisely the moment `rotate` was meant to
// defend against (a leaked token still being live). Failing closed — "" is
// this package's own sentinel for "no token", which decide() already turns
// into Unauthorized — costs an operator a retry on a transient hiccup;
// failing open would cost them not knowing the old token still works.
//
// One resolution per gated request, with one exception: the SSE stream
// (stream.go) resolves this once when a client connects and then holds
// that connection open for hours, so a rotation doesn't reach an
// already-open stream until it reconnects. Not fixed here — a local,
// single-operator dashboard doesn't need every open connection to notice
// a rotation mid-stream — but worth knowing rather than assuming every
// consumer of this method re-checks as often as a plain request does.
func (s *Server) expectedTokenHash(ctx context.Context) string {
	// Options.State is not required the way Options.Static is — a test
	// server built only to exercise /api/whoami or /api/config/status
	// (neither of which reads state otherwise) legitimately has none. Those
	// routes are still gated, so this is reached for them too; falling back
	// rather than requiring State everywhere keeps that a valid shape
	// instead of a nil-pointer panic the first time this method runs.
	if s.state == nil {
		return s.fallbackTokenHash
	}
	hash, _, ok, err := s.state.StakeholderToken(ctx)
	if err != nil {
		s.log.Error("cannot read the stakeholder token; refusing every "+
			"request rather than falling back to a token that may have "+
			"been rotated away", "err", err)
		return ""
	}
	if ok {
		return hash
	}
	return s.fallbackTokenHash
}

func (s *Server) registerRoutes() {
	for _, r := range s.routes() {
		s.mux.Handle(r.pattern, s.gated(r))
	}
	// Anything under the data prefixes that no route above claimed answers
	// **404 with JSON**, instead of falling through to the SPA at "/".
	//
	// This is a rule, not a patch, because the same bug has now been found
	// three times: a path the Go port has not implemented answered 200 with
	// the SPA's HTML, and every client that fetched it got a page of markup
	// where it expected data. `/api/portfolio` (G8.5) crashed the portfolio
	// page's feature check; `/stakeholder/summary` crashes the landing page
	// with `Cannot read properties of undefined (reading 'done')`, because
	// axios hands the HTML string through and `if (!data)` finds a non-empty
	// string truthy. `/api/tunnel/logs` is the third, waiting for a consumer.
	//
	// A 404 is what every one of those clients already handles. The SPA's own
	// error branches exist and are unreachable while the server answers 200.
	//
	// Ungated, deliberately — the second exception to "every data route goes
	// through `gated`" after the SPA itself. It carries no data: it is the
	// statement that a route does not exist here. Gating it would make a
	// stakeholder dashboard answer 401 for something that exists nowhere,
	// which is as unusable an answer as the 200 was, one status code along.
	//
	// `http.ServeMux` resolves by specificity, so every real route above
	// still wins over these two prefixes.
	for _, prefix := range notFoundPrefixes {
		if prefix == portalPrefix && s.portal != nil {
			// The portal's own handler answers the same JSON 404 for any
			// file it does not have.
			s.mux.Handle(portalPrefix, s.portalHandler())
			continue
		}
		s.mux.HandleFunc(prefix, handleAPINotFound)
	}
	// /p/<id> is a portfolio's prefix, and the SPA takes it from the address
	// (web/src/lib/base.ts). There is none on this server, so a tab or a
	// bookmark a portfolio left on this port opens the project instead of
	// asking for /p/<id>/api/…. A 302: the browser would keep a 301 for the
	// next portfolio.
	s.mux.HandleFunc("GET /p/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, (&url.URL{Path: "/", RawQuery: r.URL.RawQuery}).String(), http.StatusFound)
	})
	// Last, and ungated. `http.ServeMux` resolves by pattern specificity, not
	// registration order, so "/api/whoami" wins over "/" wherever this line
	// sits — but keeping it last is how a reader sees that everything above
	// is gated and this one thing is not.
	s.mux.Handle("/", s.static)
}

// writePlain sends a bare status line.
//
// No path, no route name, no detail. A 401 that echoed what was asked for
// would confirm to an unauthenticated caller which routes exist, and
// `no-store` keeps a proxy from serving somebody else the rejection.
func writePlain(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintln(w, msg)
}

// writeJSON sends one object.
//
// Compact, like Python's `JSONResponse`, and with HTML escaping off — the SPA
// parses this, nothing interpolates it into a page, and the escaping turns
// `<` in a task title into `<` for no reader's benefit.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	// Encoded into a buffer first, not straight onto the ResponseWriter. The
	// streaming form writes a 200 and part of a body before it can discover
	// the value does not encode, and there is no taking a status code back.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		writePlain(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
