// Package daemon is the remote workspace's server process (docs/arch/002-remote-workspace.md,
// C4): one per OS user on a server, it serves the local Host to clients that
// attach over a unix socket, and holds the sessions that must outlive them.
//
// F5.1.T4 laid the socket (private directory, lock, stale-socket removal),
// the handler table, the session registry and the terminal methods; F5.3
// added the peer-uid check, the path fallback, the detached start, the idle
// exit (idle.go), sessions.list/end (sessions.go), the boot id in HELLO
// (bootid.go), daemon.shutdown and the version-mismatch mode (control.go),
// and adds GC; F5.4 the replay ring; F6.1 the folder registry, folders.sync
// and fs.browse (folders.go).
package daemon

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Options configure a daemon.
type Options struct {
	Socket  string // the unix socket's path; Serve creates its directory 0700
	Home    string // the OS user's home; "" is os.UserHomeDir
	Version string // orch's version, for HELLO and host.info
	Build   string // the install key, for HELLO
	// Portfolio opens the dashboard orch.http serves over the registry's
	// folders: the cli passes cli.PortfolioHandler (handlers_orch.go). nil
	// serves no project.
	Portfolio PortfolioFunc
	// Foreign is the probe for an orch of another version on the server's
	// PATH (local.ForeignOrch); nil runs the real one over Home and Version.
	// Tests inject it.
	Foreign func(ctx context.Context) *workspace.Notice
	// Logf records what no client can be told (a connection that broke the
	// protocol, an attachment the daemon ended). nil is the standard logger,
	// on stderr, which the detached start (F5.3.T2) sends to workspace.log.
	Logf func(format string, args ...any)
	// Telemetry is what this server's own files and build say about error
	// reports; the daemon adds what the connected computers said
	// (consent.go). nil: none is ever sent.
	Telemetry func() telemetry.Conditions
	// TelemetryChanged is called once the daemon serves and whenever
	// telemetry.MaySend's answer changes, one call at a time.
	TelemetryChanged func(telemetry.Conditions)
}

// Daemon serves one Host and its session registry to every connection.
type Daemon struct {
	opts     Options
	home     string
	host     workspace.Host
	prs      *local.PRLister // the host's (hostopts.go); Close waits for its refreshes
	sessions Registry
	folders  *registry // the folder registry: what the daemon admits (folders.go)
	// portfolio is what orch.http serves, reopened when folders.sync changes
	// the registry (handlers_orch.go).
	portfolio *portfolio
	started   time.Time
	// token is what every socket client presents before the HELLO
	// (auth.go); ServeListener writes it to TokenPath(home).
	token  string
	boot   string       // the kernel's boot id, for HELLO ("" when unknown)
	linger lingerSource // what logind says, for host.info's notices (linger.go)
	logf   func(format string, args ...any)
	// foreign is the foreign-orch probe, run once, at the first host.info.
	foreign     *workspace.Notice
	foreignOnce sync.Once

	// shutdownCh is closed once daemon.shutdown ended the sessions: serve
	// stops accepting and the daemon exits (control.go).
	shutdownCh   chan struct{}
	shutdownOnce sync.Once

	// helloTimeout and after are the handshake's bound and the accept
	// backoff's timer; tests replace them so nothing waits on the clock.
	helloTimeout time.Duration
	after        func(time.Duration) <-chan time.Time
	// wrapChannel, when set, wraps each attachment's channel (tests inject
	// stream failures with it).
	wrapChannel func(channel) channel
	// clock and idleAfter drive the idle exit; tests swap the clock for a
	// fake before serving.
	clock     Clock
	idleAfter time.Duration
	idle      *idleWatch
	// gc is the version GC of ~/.orch/bin, run once after the HELLO of a
	// client of this build (gc.go).
	gc versionGC
	// repos serves repo.clone and repo.create (handlers_repo.go): the
	// server's local.Repos; tests swap it.
	repos workspace.Repos
	// consent is what the connected computers said about error reports, and
	// silent how long a connection has been quiet; tests replace it.
	consent consents
	silent  func(*wire.Conn) time.Duration

	mu      sync.Mutex
	closing bool              // Close ran, or a shutdown is ending sessions: no new session opens
	closed  bool              // Close ran: closing stays for good
	byTerm  map[string]string // local Terminals id -> session id, while it is registered
	// termsOpening counts the term.open calls between the terminal's start
	// (admission and the spawn, outside d.mu, #819) and its registration,
	// and termsEarly holds, by local id, what the host said in that window of
	// a terminal byTerm does not have yet (termExited, forgetTerm): the open
	// applies it when it registers that terminal. Emptied whenever no open is
	// in that window, so it never grows.
	termsOpening int
	termsEarly   map[string]termEarly
	// chats is chat session id -> the local Agents id behind it, and
	// chatStreams the channels attached to each (handlers_chat.go).
	chats       map[string]string
	chatStreams map[string]map[*wire.Stream]struct{}
	// chatLogs is each chat session's event log, kept while nobody is
	// attached (handlers_chat.go, D17).
	chatLogs map[string]*chatLog
	// chatsOpening counts the agents.open calls between the agent's start
	// and its registration, and endedEarly holds the local ids whose agent
	// ended in that window (chatEnded found no session for them yet): the
	// open marks its session ended when it registers one of them. Emptied
	// whenever no open is in that window, so it never grows.
	chatsOpening int
	endedEarly   map[string]struct{}
	// beforeChatRegister, when set before serving, runs in agents.open
	// between the agent's start and its registration, with the local id
	// (tests hold an open there to let its agent end first).
	beforeChatRegister func(lid string)
	// chatClock times the 50 ms batches of chat attachments; nil is the
	// wall clock. Tests set it before serving.
	chatClock stream.Clock
	// onForget, when set before serving, sees every session that leaves the
	// registry (tests wait on it instead of sleeping).
	onForget func(id string)
	// onSearchEnd, when set before serving, sees every connection's search
	// whose sender is gone: delivered, replaced, cancelled or its connection
	// closed (handlers_search.go; tests wait on it instead of sleeping).
	onSearchEnd func(id string)
}

// New is a daemon for opts; it listens on nothing until Serve or ServeConn.
func New(opts Options) (*Daemon, error) {
	home := opts.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("daemon: home: %w", err)
		}
		home = h
	}
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	started := time.Now()
	reg := newRegistry(rand.Reader, registrySalt(started, os.Getpid()))
	idle := &idleWatch{}
	reg.onCount = idle.setSessions
	d := &Daemon{
		opts:         opts,
		home:         home,
		token:        token,
		sessions:     reg,
		started:      started,
		logf:         opts.Logf,
		helloTimeout: helloTimeout,
		after:        time.After,
		byTerm:       map[string]string{},
		termsEarly:   map[string]termEarly{},
		chats:        map[string]string{},
		chatStreams:  map[string]map[*wire.Stream]struct{}{},
		chatLogs:     map[string]*chatLog{},
		endedEarly:   map[string]struct{}{},
		clock:        realClock{},
		idleAfter:    idleTimeout,
		idle:         idle,
		shutdownCh:   make(chan struct{}),
		linger:       systemLinger,
		repos:        local.NewRepos(),
		silent:       (*wire.Conn).SilentFor,
		consent:      consents{yes: map[string]*wire.Conn{}, no: map[string]bool{}},
	}
	if d.logf == nil {
		d.logf = log.Printf
	}
	if boot, err := systemBoot.read(); err != nil {
		d.logf("%v (HELLO carries no boot id)", err)
	} else {
		d.boot = boot
	}
	folders, err := openRegistry(home)
	if err != nil {
		d.logf("%v (the daemon admits no folder until a client syncs)", err)
	}
	d.folders = folders
	if opts.Telemetry != nil {
		capture.Use(d.TelemetryConditions)
	}
	d.portfolio = &portfolio{open: opts.Portfolio, logf: d.logf}
	hopts := hostOptions(home, folders.roots, d.termExited, d.forgetTerm, d.chatEnded)
	hopts.Portfolio = d.portfolio.get
	hopts.Logf = d.logf
	hopts.OrchBin = runBinary(home, opts.Build) // run.start (handlers_runs.go)
	d.host = local.New(hopts)
	d.prs = hopts.PRs
	capture.Serves(folders.union()...) // each may turn error reports off
	d.portfolio.reopen(folders.union())
	return d, nil
}

// termExited is the local host's word that terminal term's command is gone,
// attached or not: its session is no longer live (sessions.list leaves it
// out, the idle exit does not count it), but it stays in the registry while
// the local host keeps its output and exit, so a client that attaches late (a
// command that failed at once, or one that ended while the Mac was away)
// still gets both (#814). A terminal whose term.open has not registered it
// yet (it exited at once) is noted for that open, which ends its session.
func (d *Daemon) termExited(term string, _ workspace.TermExit) {
	d.mu.Lock()
	id, ok := d.byTerm[term]
	if !ok && d.termsOpening > 0 {
		e := d.termsEarly[term]
		e.exited = true
		d.termsEarly[term] = e
	}
	d.mu.Unlock()
	if ok {
		d.sessions.Ended(id)
	}
}

// forgetTerm takes the session of terminal term out of the registry. A
// session leaves it only when the local host no longer holds it (its
// OnForget: it was closed once ended, which the daemon does after an
// attachment sent its term.exit, or the host let an ended session go past
// its cap), or when Close hung it up. The local host owns the retention of
// ended sessions; the registry follows it. A terminal whose term.open has
// not registered it yet is noted for that open, which lets its session go.
func (d *Daemon) forgetTerm(term string) {
	d.mu.Lock()
	id, ok := d.byTerm[term]
	delete(d.byTerm, term)
	if !ok && d.termsOpening > 0 {
		e := d.termsEarly[term]
		e.forgotten = true
		d.termsEarly[term] = e
	}
	onForget := d.onForget
	d.mu.Unlock()
	if !ok {
		return
	}
	d.sessions.End(id)
	if onForget != nil {
		onForget(id)
	}
}

// Close ends every session the daemon holds: a session lives until its
// process exits, it is ended, or the daemon exits (arch 002, C4). After it,
// no session opens. A session whose terminal refuses to hang up stays in the
// registry, so a later Close tries it again, and the error names it. It
// returns once no pull-request listing the host started still runs.
func (d *Daemon) Close() error {
	d.mu.Lock()
	d.closing = true
	d.closed = true
	d.mu.Unlock()
	var errs []error
	for _, s := range d.sessions.List() {
		e, ok := d.sessions.Get(s.ID)
		if !ok { // its command exited meanwhile
			continue
		}
		if e.Kind == "chat" {
			if err := d.endChat(context.Background(), s.ID); err != nil && !isNoChat(err) {
				errs = append(errs, fmt.Errorf("daemon: chat %s did not close cleanly: %w", s.ID, err))
			}
			continue
		}
		err := d.host.Terminals().Close(context.Background(), e.Term)
		if err != nil && !errors.Is(err, local.ErrNoTerminal) {
			errs = append(errs, fmt.Errorf("daemon: session %s did not close: %w", s.ID, err))
			continue
		}
		d.forgetTerm(e.Term)
	}
	d.portfolio.close()
	if d.prs != nil {
		d.prs.Close()
	}
	return errors.Join(errs...)
}

// conn is one client's connection: its wire.Conn and the terminal streams it
// has attached.
type conn struct {
	d *Daemon
	w *wire.Conn
	// client is the computer the HELLO named.
	client string

	mu            sync.Mutex
	ended         bool                   // stopAll ran: no attachment is added
	attached      map[string]*attachment // by session id
	askedShutdown bool                   // this client called daemon.shutdown

	// search is this connection's project search: its own running search and
	// the queue its events leave from (handlers_search.go, #819).
	search *connSearch
}

// handlers is the method table a connection serves.
func (c *conn) handlers() map[string]wire.Handler {
	table := map[string]wire.Handler{
		wire.MethodHostInfo:   c.hostInfo,
		wire.MethodTermOpen:   c.termOpen,
		wire.MethodTermAttach: c.termAttach,
		wire.MethodTermDetach: c.termDetach,
		wire.MethodTermResize: c.termResize,
		wire.MethodTermClose:  c.termClose,

		wire.MethodFoldersSync: c.foldersSync,
		wire.MethodFsBrowse:    c.fsBrowse,

		wire.MethodSessionsList: c.sessionsList,
		wire.MethodSessionsEnd:  c.sessionsEnd,

		wire.MethodDaemonShutdown: c.daemonShutdown,

		wire.MethodTelemetryConsent: c.telemetryConsent,
		wire.MethodTelemetryAnswer:  c.telemetryAnswer,
	}
	for _, part := range []map[string]wire.Handler{c.filesHandlers(), c.gitHandlers(), c.searchHandlers(), c.uploadHandlers(), c.orchHandlers(), c.runHandlers(), c.chatHandlers(), c.repoHandlers(), c.overviewHandlers(), c.claudeHandlers(), c.judgeHandlers()} {
		for m, h := range part {
			table[m] = h
		}
	}
	return table
}

func (c *conn) hostInfo(ctx context.Context, _ json.RawMessage) (any, error) {
	info, err := c.d.host.Info(ctx)
	if err != nil {
		return nil, err
	}
	info.Version = c.d.opts.Version
	c.d.addLingerNotice(ctx, &info)
	if n := c.d.foreignNotice(ctx); n != nil {
		info.Notices = append(info.Notices, *n)
	}
	return info, nil
}

// decode reads a request's params into v; missing or malformed params are
// -32602.
func decode(params json.RawMessage, v any) error {
	if len(params) == 0 {
		return &wire.Error{Code: wire.CodeInvalidParams, Message: "missing params"}
	}
	if err := json.Unmarshal(params, v); err != nil {
		return &wire.Error{Code: wire.CodeInvalidParams, Message: "params: " + err.Error()}
	}
	return nil
}

// foreignNotice is remote.foreign_orch when the server's PATH has an orch of
// another version outside ~/.orch/bin. The probe runs once per daemon: the
// answer does not change while it lives, and it must not delay every info.
func (d *Daemon) foreignNotice(ctx context.Context) *workspace.Notice {
	d.foreignOnce.Do(func() {
		if d.opts.Foreign != nil {
			d.foreign = d.opts.Foreign(context.WithoutCancel(ctx))
			return
		}
		// The inherited PATH is left out: what counts is what the user's login
		// shell builds, not what this process was started with.
		var env []string
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "PATH=") {
				env = append(env, kv)
			}
		}
		d.foreign = local.ForeignOrch(context.WithoutCancel(ctx), local.ForeignOrchOptions{Home: d.home, Version: d.opts.Version, Environ: env})
	})
	return d.foreign
}
