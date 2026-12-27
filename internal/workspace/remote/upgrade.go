package remote

// The upgrade question and restart detection (docs/arch/002-remote-
// workspace.md, C3 *Handshake (frozen)*, C4 *Crash* and *Upgrade*, C6;
// FR-14, FR-20).
//
// Upgrade. When the daemon's HELLO names another build than the client's,
// the daemon serves only the frozen v1 control set. Dial then lists its
// sessions (sessions.list) and, when there are any, ends with an
// *UpgradeNeeded whose UpgradeAsk names the server's version and those
// sessions: the state it publishes is offline with remote.version_mismatch
// and the ask. Nothing is ended without the person's answer:
//
//   - yes: dial again with ConnectOptions.Upgrade set to the ask. A daemon
//     whose live sessions are all in it is told daemon.shutdown{endSessions:
//     true}, and the connect runs again from the start (installing when the
//     build is missing), reaching the new build's daemon;
//   - no: DeclineUpgrade, which leaves the server offline with
//     remote.version_mismatch and every session running.
//
// A session the person was not shown (opened meanwhile, from another Mac)
// asks again rather than being ended. A daemon of another build with no
// live session is replaced without a question: nothing ends (FR-14 asks only
// about live sessions). Detached runs are not sessions and are never ended
// (D9): the daemon does not own them.
//
// That holds up to the shutdown itself (#819): daemon.shutdown names the
// sessions just listed (expect, [] for none), and a daemon with a live
// session outside them, opened between the list and the shutdown, ends
// nothing and refuses with remote.sessions_changed; the connect then asks
// about the sessions listed again. Only a daemon that has this check
// enforces it: one from before it ignores expect and ends what is live, so
// the first upgrade away from such a daemon keeps that one-round-trip
// window.
//
// Restart. After a reconnect, the new HELLO is compared with the last one: a
// new boot id means the server restarted, a new pid or start time that the
// daemon did (it crashed, or it was replaced). Either way the sessions the
// link had are gone with it, so each attached stream ends with an exit chunk
// whose Reason is "server_restarted" or "daemon_restarted" instead of being
// re-attached to nothing.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The Reasons of a stream ended by a restart (workspace.TermExit).
const (
	ReasonDaemonRestarted = "daemon_restarted"
	ReasonServerRestarted = "server_restarted"
)

// UpgradeAsk is the question put to the person before an upgrade ends the
// server's sessions (FR-14).
type UpgradeAsk struct {
	From     string              // the server's orch version (versionName)
	To       string              // this app's, which replaces it (versionName)
	Sessions []workspace.Session // what replacing it ends
}

// versionName is how the question names a side's orch: its version, or its
// build when the version says nothing (none, or a development build's "dev",
// which both sides of a dev upgrade share).
func versionName(orch, build string) string {
	if orch == "" || orch == "dev" {
		return orElse(build, orch)
	}
	return orch
}

// covers reports whether every session in live was shown in the ask.
func (a *UpgradeAsk) covers(live []workspace.Session) bool {
	if a == nil {
		return len(live) == 0
	}
	shown := make(map[string]bool, len(a.Sessions))
	for _, s := range a.Sessions {
		shown[s.ID] = true
	}
	for _, s := range live {
		if !shown[s.ID] {
			return false
		}
	}
	return true
}

// UpgradeNeeded is Dial's error when the daemon runs another build and has
// live sessions: Ask is the question, and the error is remote.version_mismatch
// {from, to, sessions}, as the daemon itself words its refusal.
type UpgradeNeeded struct {
	Ask UpgradeAsk
	err error
}

func (u *UpgradeNeeded) Error() string { return u.err.Error() }
func (u *UpgradeNeeded) Unwrap() error { return u.err }

// Mismatch is remote.version_mismatch: the state a declined upgrade leaves.
func (u *UpgradeNeeded) Mismatch() error { return u.err }

// versionMismatch is remote.version_mismatch for a daemon of build from, a
// client of build to, and n live sessions.
func versionMismatch(from, to string, n int) error {
	return workspace.NewCoded("remote.version_mismatch",
		fmt.Sprintf("remote: the server runs orch build %q and this app is build %q; replacing it ends %d session(s)", from, to, n),
		"from", from, "to", to, "sessions", strconv.Itoa(n))
}

// asUpgrade is err's *UpgradeNeeded, when it is one.
func asUpgrade(err error) (*UpgradeNeeded, bool) {
	var up *UpgradeNeeded
	ok := errors.As(err, &up)
	return up, ok
}

// offlineState is the offline state a failed connect publishes: with the ask
// when the failure is the upgrade question.
func offlineState(err error, since time.Time) State {
	s := State{State: StateOffline, Since: since, Err: err}
	if up, ok := asUpgrade(err); ok {
		ask := up.Ask
		s.Upgrade = &ask
	}
	return s
}

// DeclineUpgrade is the answer no to up (FR-14): nothing is sent to the
// server, whose sessions keep running, and the state published through
// opts.Publish is offline with remote.version_mismatch and no question. It
// returns that error.
func DeclineUpgrade(opts ConnectOptions, up *UpgradeNeeded) error {
	if opts.Clock == nil {
		opts.Clock = RealClock{}
	}
	if opts.Publish != nil {
		opts.Publish(State{State: StateOffline, Since: opts.Clock.Now(), LastContact: opts.LastContact, Err: up.err})
	}
	return up.err
}

// AcceptUpgrade is the answer yes to ask: opts with Upgrade set, for Dial or
// Keep, which then end the sessions shown and connect to the new build.
func AcceptUpgrade(opts ConnectOptions, ask UpgradeAsk) ConnectOptions {
	opts.Upgrade = &ask
	return opts
}

// errReplaced ends a connect whose daemon was shut down for the upgrade: the
// connect runs again to reach the new one.
var errReplaced = errors.New("remote: the daemon was shut down for the upgrade")

// runChecked is run, then the build check: a daemon of another build is
// either replaced (the person agreed, or it has no session) and the connect
// run once more, or the connect ends with the question.
func (c *connector) runChecked(ctx context.Context) (*Client, error) {
	cl, err := c.run(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.checkBuild(ctx, cl); !errors.Is(err, errReplaced) {
		if err != nil {
			return nil, err
		}
		c.tellChoice(ctx, cl)
		return cl, nil
	}
	if cl, err = c.run(ctx); err != nil {
		return nil, err
	}
	// The replacement must be of this build: one shutdown per connect, so a
	// server that keeps answering with another build cannot loop.
	if h := cl.hello; h != nil && h.Build != c.opts.Hello.Build {
		_ = cl.Close() // the connect fails with the mismatch, which says more
		<-cl.Done()
		return nil, versionMismatch(h.Build, c.opts.Hello.Build, 0)
	}
	c.tellChoice(ctx, cl)
	return cl, nil
}

// checkBuild compares the daemon's build with the client's. Equal, it
// returns nil and cl stays. Otherwise cl is closed, and the result is
// errReplaced once the daemon was shut down, the question when it holds
// sessions the person has not agreed to end, or why asking failed.
//
// The shutdown names the sessions just listed (expect): one opened between
// the list and the shutdown makes the daemon refuse it with
// remote.sessions_changed and end nothing, and the question comes back with
// the sessions listed again.
func (c *connector) checkBuild(ctx context.Context, cl *Client) error {
	h := cl.hello
	if h == nil || h.Build == c.opts.Hello.Build {
		return nil
	}
	defer func() {
		_ = cl.Close() // the frozen control set is all this connection serves
		<-cl.Done()
	}()
	// The one word for a daemon of another build that may not be replaced: it
	// goes on running, and may go on sending (ours to it is a "no" only).
	if c.opts.Consent != nil && c.opts.Consent().Answer == string(telemetry.AnswerNo) {
		c.tellChoice(ctx, cl)
	}
	sessions, err := cl.Sessions(ctx)
	if err != nil {
		return err
	}
	if !c.opts.Upgrade.covers(sessions) {
		return c.upgradeNeeded(h, sessions)
	}
	c.step(State{Step: StepStarting}) // the old daemon goes, the new one starts
	if err := cl.Shutdown(ctx, idsOf(sessions)); err != nil {
		if code, _ := workspace.CodeOf(err); code != codeSessionsChanged {
			return fmt.Errorf("remote: shutting the old daemon down: %w", err)
		}
		// Refused, the daemon serves on: ask about what it holds now.
		if sessions, err = cl.Sessions(ctx); err != nil {
			return err
		}
		return c.upgradeNeeded(h, sessions)
	}
	return errReplaced
}

// codeSessionsChanged is the daemon's refusal of a shutdown whose expect
// misses a live session (internal/workspace/daemon, #819).
const codeSessionsChanged = "remote.sessions_changed"

// upgradeNeeded is the question about replacing the daemon of h, which holds
// sessions.
func (c *connector) upgradeNeeded(h *wire.ServerHello, sessions []workspace.Session) *UpgradeNeeded {
	return &UpgradeNeeded{
		Ask: UpgradeAsk{
			From:     versionName(h.Orch, h.Build),
			To:       versionName(c.opts.Hello.Orch, c.opts.Hello.Build),
			Sessions: sessions,
		},
		err: versionMismatch(h.Build, c.opts.Hello.Build, len(sessions)),
	}
}

// idsOf is the ids of sessions, never nil.
func idsOf(sessions []workspace.Session) []string {
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

// restartReason is why the daemon of next is not the one of prev: a new boot
// id is ReasonServerRestarted, a new pid or start time
// ReasonDaemonRestarted; "" when it is the same daemon, or either HELLO is
// unknown. A boot id the daemon could not read ("") is not compared.
func restartReason(prev, next *wire.ServerHello) string {
	switch {
	case prev == nil || next == nil:
		return ""
	case prev.Boot != "" && next.Boot != "" && prev.Boot != next.Boot:
		return ReasonServerRestarted
	case prev.PID != next.PID || prev.Started != next.Started:
		return ReasonDaemonRestarted
	}
	return ""
}

// ended ends a stream whose session is gone from the server: its sink gets
// an exit chunk (code -1) at the offset it had reached, saying why.
func (a *linkAttachment) ended(at int64, reason string) {
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return
	}
	a.stopped = true
	a.detach = nil
	a.mu.Unlock()
	a.sink(workspace.TermChunk{Offset: at, Exit: &workspace.TermExit{Code: -1, Reason: reason}})
}

// noteUpgrade takes a reconnect's failure: when it is the upgrade question,
// the link stops reconnecting (each attempt would only ask again) and keeps
// it for the offline state and AnswerUpgrade.
func (l *Link) noteUpgrade(err error) {
	up, ok := asUpgrade(err)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.upgrade = up
	l.stopped, l.retry = true, false
}

// askStateLocked is the offline state of a link stopped on the upgrade
// question; false when no question is open.
func (l *Link) askStateLocked() (State, bool) {
	if l.upgrade == nil {
		return State{}, false
	}
	ask := l.upgrade.Ask
	return State{State: StateOffline, Since: l.clock.Now(), Err: l.upgrade.err, Upgrade: &ask}, true
}

// Upgrade is the open upgrade question, if the link stopped on one.
func (l *Link) Upgrade() (UpgradeAsk, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.upgrade == nil {
		return UpgradeAsk{}, false
	}
	return l.upgrade.Ask, true
}

// AnswerUpgrade answers the link's upgrade question (FR-14). Yes dials at
// once with the sessions shown agreed to end, then reconnects to the new
// build; their streams end with ReasonDaemonRestarted. No leaves the link
// offline with remote.version_mismatch and every session running, until
// RetryNow, which asks again. It fails when no question is open.
func (l *Link) AnswerUpgrade(yes bool) error {
	l.mu.Lock()
	up := l.upgrade
	if up == nil || l.closed {
		l.mu.Unlock()
		return errors.New("remote: no upgrade question is open")
	}
	l.upgrade = nil
	if !yes {
		l.mu.Unlock()
		l.publish(State{State: StateOffline, Since: l.clock.Now(), Err: up.err})
		return nil
	}
	ask := up.Ask
	l.accepted = &ask
	l.stopped, l.retry = false, true
	l.mu.Unlock()
	l.poke()
	return nil
}
