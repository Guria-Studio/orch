// Package remote is the client side of the remote workspace
// (docs/arch/002-remote-workspace.md, C6): a Client implements
// workspace.Host over a wire.Conn to a server's daemon, so the desktop's
// bound methods do not care which machine serves a folder.
//
// This is the skeleton of F5.1.T5: Info and Terminals over the wire, and the
// other parts answering remote.protocol until their phases fill them (F6.1
// files, git and search; F7.1 orch; F8.1 agents). A Client is built on a
// connection that is already up and ends with it: the connect sequence is
// Dial's (connect.go), and a Link (reconnect.go) keeps a server's Host
// across connections, reconnecting and re-attaching after a dead link.
package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Client is one server's workspace.Host over one connection. It owns the
// goroutines of its terminal attachments, which end with the connection
// (NFR-14: a stalled server holds only its own client's work). One Client
// per wire.Conn: New registers the connection's notification handlers.
type Client struct {
	conn   *wire.Conn
	server string
	hello  *wire.ServerHello // when built by Connect
	terms  *terminals
	// searches holds the sinks of the searches in flight (search.go).
	searches searchSinks
	// fileTimeout bounds a file call (fileDeadline when 0); tests inject theirs.
	fileTimeout time.Duration
	// gitDeadlines bounds the git calls (git.go's defaults when zero);
	// SetGitDeadlines injects a test's.
	gitDeadlines GitDeadlines
	// deadline bounds one call by d (context.WithTimeout when nil). It is
	// per Client, like everything a call waits on: nothing here is shared
	// across servers, so a stalled server's calls wait only on their own
	// deadlines (NFR-14). Tests inject one they fire themselves, so a
	// stalled call ends when the test says, not on the wall clock.
	deadline func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc)

	// choiceMu orders ShareChoice's sends; choiceTold is what the last one said.
	choiceMu   sync.Mutex
	choiceTold wire.Consent

	mu     sync.Mutex
	failed error // why the client closed the connection itself (fail), if it did
}

// New is the Host of server (its 8-hex id) over conn. conn must not serve
// requests from the daemon, and must not have received any notification
// yet: the daemon sends none before the client's first term.attach.
func New(conn *wire.Conn, server string) *Client {
	c := &Client{conn: conn, server: server}
	c.terms = newTerminals(c)
	conn.HandleNotify(wire.MethodTermExit, c.terms.onExit)
	conn.HandleNotify(wire.MethodSearchBatch, c.searches.onBatch)
	return c
}

// Handshake exchanges HELLO on rwc and starts a client wire.Conn over it.
// The daemon speaks first; the client answers with hello. ctx bounds the
// exchange (closing rwc when it ends first, which a byte stream with no
// deadlines needs to be interrupted); the caller gives it a deadline. On
// any failure rwc is closed.
func Handshake(ctx context.Context, rwc io.ReadWriteCloser, hello wire.ClientHello) (*wire.Conn, wire.ServerHello, error) {
	stop := context.AfterFunc(ctx, func() { _ = rwc.Close() }) // its error is reported below, by the Close that follows
	sh, err := wire.ReadServerHello(rwc)
	if err != nil {
		err = annotate(err, "remote: server HELLO")
	} else if werr := wire.WriteHello(rwc, hello); werr != nil {
		err = annotate(werr, "remote: client HELLO")
	}
	if !stop() { // ctx ended: rwc is closed, whatever the exchange said
		return nil, wire.ServerHello{}, fmt.Errorf("remote: HELLO: %w", ctx.Err())
	}
	if err != nil {
		return nil, wire.ServerHello{}, errors.Join(err, closeErr(rwc.Close()))
	}
	return wire.NewConn(rwc, wire.Client), sh, nil
}

// annotate prefixes err with what failed, unless err is a *workspace.Coded
// that says it all: added text would hide its code from the page
// (workspace.CodeOf).
func annotate(err error, what string) error {
	if code, _ := workspace.CodeOf(err); code != "" {
		return err
	}
	return fmt.Errorf("%s: %w", what, err)
}

// closeErr is a Close's error unless it only says the stream was closed
// already.
func closeErr(err error) error {
	if errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
		return nil
	}
	return err
}

// Connect is Handshake then New: the Host of server over rwc, which keeps
// the daemon's HELLO for Info.
func Connect(ctx context.Context, rwc io.ReadWriteCloser, server string, hello wire.ClientHello) (*Client, error) {
	conn, sh, err := Handshake(ctx, rwc, hello)
	if err != nil {
		return nil, err
	}
	c := New(conn, server)
	c.hello = &sh
	return c, nil
}

// bound is ctx bounded by the call deadline d: the injected deadline when
// a test set one, else context.WithTimeout.
func (c *Client) bound(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if c.deadline != nil {
		return c.deadline(ctx, d)
	}
	return context.WithTimeout(ctx, d)
}

// callWithin is conn.Call bounded by d (through bound, so a test's injected
// deadline ends it). When d ends it, wire.Conn sends $/cancel and the call
// fails with remote.timeout; a ctx the caller ended keeps its own error.
func (c *Client) callWithin(ctx context.Context, d time.Duration, method string, params, result any) error {
	cctx, cancel := c.bound(ctx, d)
	defer cancel()
	err := c.conn.Call(cctx, method, params, result)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return timeoutErr(d)
	}
	return err
}

// Server is the server's id, as New was given it.
func (c *Client) Server() string { return c.server }

// Info is the daemon's host.info. A field it leaves empty is taken from
// the daemon's HELLO when Connect built the client: the os, arch and home
// it announced, and its orch version. A dev build's version ("dev") is its
// build key (dev-<sha12>) instead, the name the upgrade ask gives it too.
func (c *Client) Info(ctx context.Context) (workspace.HostInfo, error) {
	var info workspace.HostInfo
	if err := c.conn.Call(ctx, wire.MethodHostInfo, nil, &info); err != nil {
		return workspace.HostInfo{}, err
	}
	if h := c.hello; h != nil {
		info.OS = orElse(info.OS, h.OS)
		info.Arch = orElse(info.Arch, h.Arch)
		info.Home = orElse(info.Home, h.Home)
		info.Version = versionName(orElse(info.Version, h.Orch), h.Build)
	}
	return info, nil
}

// orElse is v, or fallback when v is empty.
func orElse(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// unfilled is a part of the remote Host no phase has filled yet: its
// interface has no methods, and Err says why it serves nothing.
type unfilled struct{ part string }

// Err is remote.protocol naming the part: the server does not speak it in
// this build.
func (u unfilled) Err() error {
	return workspace.NewCoded("remote.protocol", "the server does not serve "+u.part+" in this build", "part", u.part)
}

func (c *Client) Files() workspace.Files   { return newFiles(c) }  // F6.1: List and Read; F6.2 the rest
func (c *Client) Git() workspace.Git       { return newGit(c) }    // F6.1 skeleton; F6.4
func (c *Client) Search() workspace.Search { return newSearch(c) } // F6.1 skeleton; F6.5
func (c *Client) Orch() workspace.Orch     { return newOrch(c) }   // F7.1.T2 HTTP; F7.2, F7.3 the rest
func (c *Client) Agents() workspace.Agents { return newAgents(c) } // F8.1.T1 open/send/close/attach; F8.2 the rest

// Terminals runs shells on the server, over term.*.
func (c *Client) Terminals() workspace.Terminals { return c.terms }

// sessionJSON is one entry of sessions.list's result (frozen v1).
type sessionJSON struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Dir     string `json:"dir"`
	Started string `json:"started"`
}

// Sessions is the daemon's live terminals and chats (sessions.list). It is
// in the frozen v1 control set: a daemon of another build answers it too
// (FR-14). Runs (orch run) are not sessions and are never listed (D9).
func (c *Client) Sessions(ctx context.Context) ([]workspace.Session, error) {
	var got []sessionJSON
	if err := c.conn.Call(ctx, wire.MethodSessionsList, nil, &got); err != nil {
		return nil, err
	}
	out := make([]workspace.Session, 0, len(got))
	for _, s := range got {
		out = append(out, workspace.Session{ID: s.ID, Kind: s.Kind, Title: s.Title, Dir: s.Dir, Started: s.Started})
	}
	return out, nil
}

// Shutdown asks the daemon to end every session and exit
// (daemon.shutdown{endSessions:true}, frozen v1): it answers once the
// sessions' commands have exited, and exits when the client hangs up.
// Detached runs are not its children and keep running (C10, D9). Only an
// upgrade the person agreed to calls it (FR-14).
//
// expect is the ids of the sessions the person agreed to end, sent as
// daemon.shutdown's expect (#819): a daemon with a live session outside it
// ends nothing and refuses with remote.sessions_changed. It always goes,
// [] when nil, so a session opened after an empty list is not ended either.
// A daemon from before expect ignores it and ends whatever is live.
func (c *Client) Shutdown(ctx context.Context, expect []string) error {
	if expect == nil {
		expect = []string{}
	}
	return c.conn.Call(ctx, wire.MethodDaemonShutdown, struct {
		EndSessions bool     `json:"endSessions"`
		Expect      []string `json:"expect"`
	}{true, expect}, nil)
}

// Hello is the daemon's HELLO, when Connect built the client.
func (c *Client) Hello() (wire.ServerHello, bool) {
	if c.hello == nil {
		return wire.ServerHello{}, false
	}
	return *c.hello, true
}

// Close hangs the connection up: pending calls fail with remote.offline and
// every attachment's goroutine ends after handing its sink what had
// arrived. It returns what closing the stream returned.
func (c *Client) Close() error { return c.conn.Close() }

// Done is closed when the connection is gone.
func (c *Client) Done() <-chan struct{} { return c.conn.Done() }

// wait returns once the goroutines of the client's attachments have ended.
// Called after Done, it returns promptly: each attachment hands its sink
// what had arrived, then stops, and its pending exchanges with the daemon
// fail with the connection. A Link waits on it before re-attaching, so no
// sink is handed chunks of two connections at once.
func (c *Client) wait() { c.terms.wg.Wait() }

// Err is why the connection ended, nil while it is up: the failure that
// made the client close it (an attachment the daemon could not be told
// about, a broken term.exit), or else the connection's own cause
// (remote.offline, remote.protocol).
func (c *Client) Err() error {
	c.mu.Lock()
	failed := c.failed
	c.mu.Unlock()
	if failed != nil {
		return failed
	}
	return c.conn.Err()
}

// fail closes the connection for a failure the daemon could not otherwise
// see, as the daemon does for one the client could not see: the
// connection's end is something the caller reports and reconnects after
// (F5.7), while a stream left half-open would just go quiet. The first
// failure is kept for Err, with what closing the stream returned.
func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.failed != nil || c.conn.Err() != nil {
		c.mu.Unlock()
		return
	}
	c.failed = err
	c.mu.Unlock()
	if cerr := closeErr(c.conn.Close()); cerr != nil {
		c.mu.Lock()
		c.failed = errors.Join(err, cerr)
		c.mu.Unlock()
	}
}
