package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The frozen v1 control set and daemon.shutdown (arch 002, C3 *Handshake*,
// C4 *Upgrade*, FR-14). A client of another build may only list the
// daemon's sessions and shut it down, so the desktop can replace a daemon of
// any version, and say and ask what was chosen about error reports, so that a
// person's "no" reaches a daemon whatever its build. Everything else it is
// refused with remote.version_mismatch.

// frozenControl is what a connection whose client HELLO carries another
// build may call. Its names and shapes never change.
var frozenControl = map[string]bool{
	wire.MethodSessionsList:   true,
	wire.MethodDaemonShutdown: true,
	// Since 0.43.0 (consent.go).
	wire.MethodTelemetryConsent: true,
	wire.MethodTelemetryAnswer:  true,
}

// shutdownGrace bounds how long the daemon, once shut down, keeps the
// connection that asked for it open for its answer to leave; a client that
// read the answer hangs up first.
const shutdownGrace = 2 * time.Second

// mismatched is table with every method outside the frozen control set
// replaced by a refusal: remote.version_mismatch {from, to, sessions}, from
// being this daemon's build, to the client's, sessions how many are live.
func (c *conn) mismatched(table map[string]wire.Handler, clientBuild string) map[string]wire.Handler {
	refuse := func(context.Context, json.RawMessage) (any, error) {
		return nil, c.d.versionMismatch(clientBuild)
	}
	out := make(map[string]wire.Handler, len(table))
	for method, h := range table {
		if frozenControl[method] {
			out[method] = h
		} else {
			out[method] = refuse
		}
	}
	// Only a "no" of another build's is taken: its yes would end with a
	// connection that is about to close, and take what was waiting with it.
	out[wire.MethodTelemetryConsent] = onlyNo(table[wire.MethodTelemetryConsent])
	return out
}

// onlyNo is h for a "no"; any other consent is heard and left.
func onlyNo(h wire.Handler) wire.Handler {
	return func(ctx context.Context, params json.RawMessage) (any, error) {
		var p wire.Consent
		if err := decode(params, &p); err != nil || telemetry.Answer(p.Answer) != telemetry.AnswerNo {
			return nil, err
		}
		return h(ctx, params)
	}
}

// versionMismatch is the refusal a client of build to gets.
func (d *Daemon) versionMismatch(to string) error {
	from := d.opts.Build
	n := len(d.sessions.List())
	return workspace.NewCoded("remote.version_mismatch",
		fmt.Sprintf("the server runs orch build %q and this app is build %q; replacing it ends %d session(s)", from, to, n),
		"from", from, "to", to, "sessions", strconv.Itoa(n))
}

// shutdownParams is daemon.shutdown's params; frozen v1, and Expect is an
// additive optional field (#819). Expect is the ids of the sessions the
// client listed and agreed to end: nil (missing or null, as an older client
// sends) checks nothing; a non-nil one, even empty, refuses the shutdown
// when a live session is not in it.
type shutdownParams struct {
	EndSessions bool      `json:"endSessions"`
	Expect      *[]string `json:"expect,omitempty"`
}

// daemonShutdown hangs up every PTY and waits for each session to end, then
// answers and stops the daemon: it stops accepting, closes every other
// connection, and once this one is done (its client hung up, or after
// shutdownGrace) releases the lock and exits. Runs (orch run) are not the
// daemon's children and are never touched (C10, D9, D15). endSessions must
// be true: the only shutdown v1 knows ends them. With expect, a live session
// it does not name refuses the shutdown with remote.sessions_changed: the
// daemon ends nothing and serves on.
func (c *conn) daemonShutdown(ctx context.Context, params json.RawMessage) (any, error) {
	var p shutdownParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !p.EndSessions {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "daemon.shutdown needs endSessions: true"}
	}
	if err := c.d.endSessions(ctx, p.Expect); err != nil {
		if code, _ := workspace.CodeOf(err); code == codeSessionsChanged {
			return nil, err // the refusal travels with its code
		}
		return nil, &wire.Error{Code: wire.CodeInternal, Message: err.Error()}
	}
	c.mu.Lock()
	c.askedShutdown = true
	c.mu.Unlock()
	c.d.requestShutdown()
	return nil, nil
}

// endSessions stops new sessions, hangs up every terminal, and waits until
// each one's command has exited and left the registry (sessionEndTimeout
// for all of them). A session that outlives it is named in the error.
//
// With a non-nil expect, every live session must be in it first. The check
// and setting closing are one critical section of d.mu, which term.open and
// agents.open hold to register a session, so none slips in between. When
// one is missing it returns remote.sessions_changed without setting closing.
// An id of expect that is no longer live (it ended in the meantime) does not
// matter: the check is that live ⊆ expect.
//
// A refused or failed shutdown must leave a daemon that still opens
// sessions: when ending them fails, closing is cleared again, unless Close
// ran meanwhile. A daemon that refuses every new session while it keeps
// serving leaves the client nothing to do but fail.
func (d *Daemon) endSessions(ctx context.Context, expect *[]string) (err error) {
	d.mu.Lock()
	if expect != nil {
		if n := unexpected(d.sessions.List(), *expect); n > 0 {
			d.mu.Unlock()
			return workspace.NewCoded("remote.sessions_changed",
				fmt.Sprintf("the server's sessions changed since they were listed: %d session(s) would end without being asked about", n),
				"sessions", strconv.Itoa(n))
		}
	}
	d.closing = true
	d.mu.Unlock()
	defer func() {
		if err != nil {
			d.mu.Lock()
			d.closing = d.closed
			d.mu.Unlock()
		}
	}()
	type ending struct {
		id   string
		gone <-chan struct{}
	}
	var waits []ending
	var errs []error
	for _, s := range d.sessions.List() {
		e, ok := d.sessions.Get(s.ID)
		gone := d.sessions.Gone(s.ID)
		if !ok || gone == nil { // its command exited meanwhile
			continue
		}
		if e.Kind == "chat" { // endChat answers once the agent has ended
			if err := d.endChat(ctx, s.ID); err != nil && !isNoChat(err) {
				errs = append(errs, fmt.Errorf("daemon: chat %s did not close cleanly: %w", s.ID, err))
			}
			continue
		}
		err := d.host.Terminals().Close(ctx, e.Term)
		switch {
		case errors.Is(err, local.ErrNoTerminal):
			d.forgetTerm(e.Term)
		case err != nil:
			errs = append(errs, fmt.Errorf("daemon: session %s did not hang up: %w", s.ID, err))
		default:
			waits = append(waits, ending{s.ID, gone})
		}
	}
	timeout := d.after(sessionEndTimeout)
	for _, w := range waits {
		select {
		case <-w.gone:
		case <-ctx.Done():
			return errors.Join(append(errs, ctx.Err())...)
		case <-timeout:
			errs = append(errs, fmt.Errorf("daemon: session %s was hung up but its command has not exited", w.id))
		}
	}
	return errors.Join(errs...)
}

// codeSessionsChanged is the refusal of a daemon.shutdown whose expect
// misses a live session (#819).
const codeSessionsChanged = "remote.sessions_changed"

// unexpected is how many of live are not in expect.
func unexpected(live []workspace.Session, expect []string) int {
	agreed := make(map[string]bool, len(expect))
	for _, id := range expect {
		agreed[id] = true
	}
	n := 0
	for _, s := range live {
		if !agreed[s.ID] {
			n++
		}
	}
	return n
}

// requestShutdown stops the daemon (serve sees shutdownCh); later calls do
// nothing.
func (d *Daemon) requestShutdown() {
	d.shutdownOnce.Do(func() { close(d.shutdownCh) })
}

// shuttingDown reports whether daemon.shutdown was asked.
func (d *Daemon) shuttingDown() bool {
	select {
	case <-d.shutdownCh:
		return true
	default:
		return false
	}
}

// asked reports whether this connection asked for the shutdown.
func (c *conn) asked() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.askedShutdown
}
