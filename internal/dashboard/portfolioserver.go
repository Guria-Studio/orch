package dashboard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry/capture"
)

// Portfolio serves N projects from one process (G8.5 / F3.6).
//
// # What it is, and what it is not
//
// It is a front door, not a second dashboard. Each project keeps its own
// *Server — its own Paths, its own state backend, its own profile and its own
// rotated token — and `/p/<project_id>/…` hands the request to that Server's
// handler with the prefix stripped. So a project configured as `stakeholder`
// still demands its own token on its own routes, resolved against its own row
// (G8.2/F3.3), and this type contains no second copy of the access model to
// drift from the first.
//
// The only data it serves itself is `/api/portfolio`: the one question that
// cannot be answered by any single project. `/api/whoami` tells the page that
// this is where it is, so that it asks for nothing of a project here; any other
// data route is a 404, as on a project's own server.
//
// # Operator only, and what that does and does not mean
//
// NewPortfolio refuses a non-operator profile. The portfolio row for a project
// is NOT gated by that project's token — it is the operator's own view of
// their own machine, and the boundary is the same one a single-project
// operator dashboard has today: the listener, bound to 127.0.0.1 by default.
// "Operator only" here means "there is no stakeholder portfolio", not
// "authenticated". Worth stating because the asymmetry is real: a project
// whose per-project routes require a token still contributes counters to a row
// that does not.
//
// Bound to loopback, what the portfolio serves itself refuses a foreign Host,
// as each project's routes do (own): the listener is no boundary for a page
// that rebinds its domain to it.
type Portfolio struct {
	cfg      Config
	projects []PortfolioProject
	// byID is projects by id, what /p/<id>/ is routed by.
	byID map[string]*Server
	// unavailable are directories that could not be opened at startup.
	unavailable []unavailableRow

	mux  *http.ServeMux
	http *http.Server
	log  *slog.Logger

	ready     chan struct{}
	mu        sync.Mutex
	boundAddr string

	// now is the clock sprintHealth projects from, injectable so a test does
	// not have to guess today's date.
	now func() time.Time
}

// PortfolioProject is one opened project: its identity and the server that
// owns its routes.
type PortfolioProject struct {
	// ID is the project id, and the path segment under /p/, escaped: it is a
	// folder's name, so it can hold a space, a brace or a "%". Must be unique
	// across the set — NewPortfolio refuses a duplicate rather than letting
	// the second silently shadow the first.
	ID string
	// Server serves this project's routes. Never Serve()d: only its
	// Handler() is used, so it is a bundle of routes plus a gate rather than
	// a listener.
	Server *Server
}

// UnavailableProject is a directory the caller could not open.
//
// Reported rather than dropped: an operator whose glob matched a directory
// that is not an orch project needs to see which one and why, not a portfolio
// that is quietly one project short.
type UnavailableProject struct {
	Root   string
	Reason string
}

// PortfolioOptions is everything NewPortfolio needs.
//
// The caller opens the projects. This package does not glob directories or
// open databases for the same reason `New` takes a StateReader instead of a
// path: the filesystem and the driver belong to internal/cli, and a test here
// should not need either.
type PortfolioOptions struct {
	Config      Config
	Projects    []PortfolioProject
	Unavailable []UnavailableProject
	// Static is the SPA, mounted at "/" and at every /p/<id>/ prefix's root.
	Static http.Handler
	Logger *slog.Logger
	// Now defaults to time.Now.
	Now func() time.Time
}

// ErrPortfolioProfile is what a non-operator profile gets.
var ErrPortfolioProfile = errors.New(
	"dashboard: --portfolio is operator-only; a stakeholder profile has no " +
		"portfolio view, and the per-project routes keep their own tokens")

// NewPortfolio wires the front door over already-opened projects.
func NewPortfolio(opts PortfolioOptions) (*Portfolio, error) {
	if opts.Config.Profile != ProfileOperator {
		return nil, fmt.Errorf("%w (profile is %q)", ErrPortfolioProfile, opts.Config.Profile)
	}
	if len(opts.Projects) == 0 && len(opts.Unavailable) == 0 {
		return nil, errors.New("dashboard: portfolio has no projects")
	}
	if opts.Static == nil {
		return nil, errors.New("dashboard: no SPA handler — see internal/dashboard/spa.go")
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	p := &Portfolio{
		cfg:   opts.Config,
		mux:   http.NewServeMux(),
		log:   log,
		byID:  make(map[string]*Server, len(opts.Projects)),
		ready: make(chan struct{}),
		now:   now,
	}
	for _, u := range opts.Unavailable {
		// A conversion rather than a field-by-field literal, and on purpose:
		// the two types are identical today, and the day the wire row grows
		// a field this stops compiling until somebody decides what the
		// caller's type should say about it. A literal would leave the new
		// field zero for every unavailable project, quietly.
		p.unavailable = append(p.unavailable, unavailableRow(u))
	}

	for _, proj := range opts.Projects {
		if proj.ID == "" {
			return nil, errors.New("dashboard: a portfolio project has no id")
		}
		if proj.Server == nil {
			return nil, fmt.Errorf("dashboard: project %q has no server", proj.ID)
		}
		// With a duplicate id one of the two projects would be unreachable
		// while still appearing in the list.
		if p.byID[proj.ID] != nil {
			return nil, fmt.Errorf("dashboard: two portfolio projects share the id %q", proj.ID)
		}
		p.byID[proj.ID] = proj.Server
		p.projects = append(p.projects, proj)
	}

	p.mux.Handle("GET /api/portfolio", p.own(http.HandlerFunc(p.handlePortfolio)))
	p.mux.Handle("GET /api/whoami", p.own(http.HandlerFunc(p.handleWhoami)))
	// The same rule as a project's server (registerRoutes): a project's route
	// asked for here is a 404 in JSON and never the page, which would read its
	// own HTML as the answer.
	for _, prefix := range notFoundPrefixes {
		p.mux.Handle(prefix, p.own(http.HandlerFunc(handleAPINotFound)))
	}
	// One pattern for every project, and the id looked up: never the id in a
	// pattern. It is a folder's name, and ServeMux reads "mi app" as a method
	// and {x} as a wildcard; what it cannot parse panics, which took every
	// other project down too.
	p.mux.HandleFunc("/p/{project_id}/", p.handleProject)
	// Without this, /p/<id> (no trailing slash) falls through to the SPA at
	// "/" and renders the portfolio page under a project URL.
	p.mux.Handle("/p/{project_id}", p.own(http.HandlerFunc(p.addSlash)))
	// The project's own mux would redirect this one with the prefix already
	// off: to /stakeholder/ of the root, which is no one's.
	p.mux.Handle("/p/{project_id}"+strings.TrimSuffix(portalPrefix, "/"), p.own(http.HandlerFunc(p.addSlash)))
	// Two pages the SPA draws before it asks what server it is on. A portfolio
	// has no token to ask for and no project to set up. A 302: the browser would
	// keep a 301 for a dashboard of one project on this port.
	for _, page := range []string{"/login", "/welcome"} {
		p.mux.Handle("GET "+page, p.own(http.RedirectHandler("/", http.StatusFound)))
	}
	p.mux.Handle("/", p.own(opts.Static))

	// The same four timeouts Server sets, and they have to be the same four:
	// a project's routes run under THIS http.Server once they are delegated,
	// so a portfolio with different limits would give the same endpoint
	// different behaviour depending on which door it came through. The 30s
	// write timeout included — `/p/<id>/api/events/stream` clears its own
	// deadline with an http.ResponseController, which reaches the underlying
	// connection regardless of which server owns it and of handleProject in
	// between (it changes the request, not the ResponseWriter).
	p.http = &http.Server{
		Addr:              opts.Config.Addr(),
		Handler:           capture.HTTP(p.mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return p, nil
}

// own is the gate of every route no project serves: foreignHost (#537). No
// tunnel reaches a portfolio, so there is no relayed Host to let in.
func (p *Portfolio) own(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if foreignHost(p.cfg.Host, r) {
			writePlain(w, http.StatusForbidden, "forbidden")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Handler exposes the mux, for a caller that serves the routes without a
// listener (the desktop app, a server's daemon) and for tests. Such a caller
// sends a loopback Host.
func (p *Portfolio) Handler() http.Handler { return p.mux }

// Ready closes once the listener is open (or has failed to open).
func (p *Portfolio) Ready() <-chan struct{} { return p.ready }

// BoundAddr is the address the listener actually got.
func (p *Portfolio) BoundAddr() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.boundAddr
}

// Projects is the ids being served, in the order they were given.
func (p *Portfolio) Projects() []string {
	out := make([]string, 0, len(p.projects))
	for _, proj := range p.projects {
		out = append(out, proj.ID)
	}
	return out
}

// handleProject hands /p/<id>/… to that project's server, whose own gate
// judges it. An id nobody opened is a 404, not the SPA.
func (p *Portfolio) handleProject(w http.ResponseWriter, r *http.Request) {
	id, below := belowProject(r)
	s := p.byID[id]
	if s == nil {
		p.own(unknownProject(id)).ServeHTTP(w, r)
		return
	}
	s.Handler().ServeHTTP(w, below)
}

// belowProject is the id in r's path, and r with /p/<id> taken off it.
// http.StripPrefix would want the prefix spelled one way in both the decoded
// and the escaped path, and answers 404 when it is not: R&D is R%26D in the
// second as the pages escape it, and the p can come as %70. So the escaped
// path, which is what the mux matched, is cut at its slashes.
//
// The id is not r.PathValue: a CONNECT is matched with its path uncleaned, and
// for /p//x net/http records no value and PathValue panics.
func belowProject(r *http.Request) (string, *http.Request) {
	_, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	segment, rest, _ := strings.Cut(rest, "/")
	id, err := url.PathUnescape(segment)
	if err != nil { // not from EscapedPath
		id = segment
	}
	r2 := new(http.Request)
	*r2 = *r
	r2.URL = new(url.URL)
	*r2.URL = *r.URL
	r2.URL.Path = strings.TrimPrefix(r.URL.Path, "/p/"+id)
	if r.URL.RawPath != "" {
		r2.URL.RawPath = "/" + rest
	}
	return id, r2
}

// addSlash redirects an address of a project to the same one with a slash at
// its end, spelled as it was asked and with its query: a link's ?token= is there.
func (p *Portfolio) addSlash(w http.ResponseWriter, r *http.Request) {
	if id, _ := belowProject(r); p.byID[id] == nil {
		unknownProject(id)(w, r)
		return
	}
	to := r.URL.EscapedPath() + "/"
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, to, http.StatusMovedPermanently) // #nosec G710 -- the mux matched /p/<id>: it stays on this server
}

func unknownProject(id string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		// The id is echoed because this is the operator's own surface and the
		// likely cause is a typo or a glob that did not match — the reticence
		// writePlain shows on the gated routes is about not confirming which
		// routes exist to an unauthenticated caller, which does not apply here.
		writePlain(w, http.StatusNotFound, fmt.Sprintf("no project %q in this portfolio", id))
	}
}

func (p *Portfolio) handleWhoami(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, whoamiPayload{Profile: string(p.cfg.Profile), Portfolio: true})
}

func (p *Portfolio) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	now := p.now()
	payload := portfolioPayload{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Projects:    make([]portfolioProject, 0, len(p.projects)),
		Unavailable: p.unavailable,
	}
	if payload.Unavailable == nil {
		payload.Unavailable = []unavailableRow{}
	}
	// Sequentially, not in parallel: the expensive part is SQLite reads
	// against N local files, the page is polled rather than hot, and N
	// goroutines racing N different databases is a concurrency surface added
	// for a saving nobody has measured.
	for _, proj := range p.projects {
		payload.Projects = append(payload.Projects, proj.Server.portfolioRow(r.Context(), now))
	}
	writeJSON(w, http.StatusOK, payload)
}

// Serve listens and blocks until the context is cancelled, then shuts down
// gracefully. Same shape as Server.Serve, including the fixed grace period —
// see that method for why it is not the caller's context.
func (p *Portfolio) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.cfg.Addr())
	if err != nil {
		close(p.ready)
		return fmt.Errorf("listen on %s: %w", p.cfg.Addr(), err)
	}
	p.mu.Lock()
	p.boundAddr = ln.Addr().String()
	p.mu.Unlock()
	close(p.ready)
	p.log.Info("portfolio dashboard listening",
		"addr", ln.Addr().String(), "projects", strings.Join(p.Projects(), ","))

	errCh := make(chan error, 1)
	go func() {
		if err := p.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.http.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("portfolio shutdown: %w", err)
	}
	return <-errCh
}
