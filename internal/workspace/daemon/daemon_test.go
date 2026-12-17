package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// testTimeout bounds every wait, so a regression fails instead of hanging;
// nothing here sleeps or asserts how long something took.
const testTimeout = 15 * time.Second

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	t.Cleanup(cancel)
	return ctx
}

// wait receives from ch, failing the test if it takes past testTimeout.
func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctxT(t).Done():
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// shortDir is a fresh directory with a short path: a unix socket's path must
// fit sun_path (104 bytes on macOS), and t.TempDir's often does not.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "orchd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// logs collects a daemon's log lines.
type logs struct {
	mu    sync.Mutex
	lines []string
	grew  chan struct{} // closed, and replaced, by each logf: await's wake-up
}

func (l *logs) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
	if l.grew != nil {
		close(l.grew)
		l.grew = nil
	}
}

func (l *logs) has(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.lines {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// all is a copy of the lines so far. The daemon logs from its own goroutines,
// so a test reads lines only through here (or has), never the field: that read
// raced with a late logf (#826).
func (l *logs) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// await reports whether every sub reached the log within testTimeout. The
// daemon logs after it acted: a refusal, say, is logged after the GOAWAY left,
// so the client can see the effect before the line exists. Checking for a line
// right after the effect was a race (#826); await waits for it instead.
func (l *logs) await(subs ...string) bool {
	timeout := time.After(testTimeout)
	for {
		l.mu.Lock()
		missing := false
		for _, sub := range subs {
			if !slices.ContainsFunc(l.lines, func(s string) bool { return strings.Contains(s, sub) }) {
				missing = true
			}
		}
		if !missing {
			l.mu.Unlock()
			return true
		}
		if l.grew == nil {
			l.grew = make(chan struct{})
		}
		grew := l.grew
		l.mu.Unlock()
		select {
		case <-grew:
		case <-timeout:
			return false
		}
	}
}

// fixture is a daemon serving a temp socket with a temp HOME.
type fixture struct {
	home, sock string
	d          *Daemon
	logs       *logs
	forgotten  chan string // every session that left the registry
	// shutdown ends the daemon and returns what ServeListener returned;
	// cleanup calls it too, and fails on an error the test did not take.
	shutdown func() error
}

// startDaemon serves a fresh daemon; each setup runs on it before it serves.
func startDaemon(t *testing.T, setup ...func(*Daemon)) fixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	lg := &logs{}
	d, err := New(Options{Socket: sock, Version: "v0.0.0-test", Logf: lg.logf})
	if err != nil {
		t.Fatal(err)
	}
	forgotten := make(chan string, 64)
	d.onForget = func(id string) { forgotten <- id }
	for _, s := range setup {
		s(d)
	}
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- d.ServeListener(ctx, ln) }()
	var once sync.Once
	var result error
	taken := false
	shutdown := func() error {
		once.Do(func() {
			cancel()
			select {
			case result = <-served:
			case <-time.After(testTimeout):
				result = errors.New("ServeListener did not return after its context ended")
			}
		})
		taken = true
		return result
	}
	t.Cleanup(func() {
		if taken {
			return
		}
		if err := shutdown(); err != nil {
			t.Errorf("ServeListener: %v", err)
		}
	})
	return fixture{home: home, sock: sock, d: d, logs: lg, forgotten: forgotten, shutdown: shutdown}
}

// waitForgotten waits until session id leaves the registry.
func (f fixture) waitForgotten(t *testing.T, id string) {
	t.Helper()
	for {
		if got := wait(t, f.forgotten, "session "+id+" to leave the registry"); got == id {
			return
		}
	}
}

// handshakeErr does the client's half of HELLO on nc, bounded by deadline,
// and starts a wire.Conn.
func handshakeErr(nc net.Conn, deadline time.Time) (*wire.Conn, wire.ServerHello, error) {
	if err := nc.SetDeadline(deadline); err != nil {
		return nil, wire.ServerHello{}, fmt.Errorf("handshake deadline: %w", err)
	}
	sh, err := wire.ReadServerHello(nc)
	if err != nil {
		return nil, sh, fmt.Errorf("server HELLO: %w", err)
	}
	if err := wire.WriteHello(nc, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"}); err != nil {
		return nil, sh, fmt.Errorf("client HELLO: %w", err)
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		return nil, sh, fmt.Errorf("clear handshake deadline: %w", err)
	}
	return wire.NewConn(nc, wire.Client), sh, nil
}

// handshake is handshakeErr for a test: nc is closed at cleanup whatever
// happens (registered before the exchange), and the exchange is bounded, so
// a regression fails the test instead of hanging it.
func handshake(t *testing.T, nc net.Conn) (*wire.Conn, wire.ServerHello) {
	t.Helper()
	t.Cleanup(func() { _ = nc.Close() })
	c, sh, err := handshakeErr(nc, time.Now().Add(testTimeout))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, sh
}

// dial connects to sock, presenting the token of the daemon of $HOME (the
// fixtures' daemons write it there), and exchanges HELLO.
func dial(t *testing.T, sock string) (*wire.Conn, wire.ServerHello) {
	t.Helper()
	return dialWith(t, sock, homeToken(t))
}

// dialWith is dial presenting the token in tokenFile.
func dialWith(t *testing.T, sock, tokenFile string) (*wire.Conn, wire.ServerHello) {
	t.Helper()
	nc, err := Dial(ctxT(t), sock, tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	return handshake(t, nc)
}

// homeToken is TokenPath of $HOME, where a daemon New made without a Home
// writes its token.
func homeToken(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return TokenPath(home)
}

// exits collects the term.exit notifications c receives.
func exits(c *wire.Conn) <-chan TermExit {
	ch := make(chan TermExit, 16)
	c.HandleNotify(wire.MethodTermExit, func(params json.RawMessage) {
		var e TermExit
		if json.Unmarshal(params, &e) == nil {
			ch <- e
		}
	})
	return ch
}

func open(t *testing.T, c *wire.Conn, argv ...string) string {
	t.Helper()
	var opened termOpenResult
	if err := c.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Argv: argv, Cols: 80, Rows: 24}, &opened); err != nil {
		t.Fatalf("term.open: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(opened.ID) {
		t.Errorf("session id %q is not 12 hex", opened.ID)
	}
	return opened.ID
}

func attach(t *testing.T, c *wire.Conn, id string) *wire.Stream {
	t.Helper()
	var att termAttachResult
	if err := c.Call(ctxT(t), wire.MethodTermAttach, termAttachParams{ID: id}, &att); err != nil {
		t.Fatalf("term.attach: %v", err)
	}
	st, err := c.AcceptStream(att.Channel)
	if err != nil {
		t.Fatalf("accept channel %d: %v", att.Channel, err)
	}
	return st
}

// openShell opens a login shell and attaches to it.
func openShell(t *testing.T, c *wire.Conn) (string, *wire.Stream) {
	t.Helper()
	id := open(t, c)
	return id, attach(t, c, id)
}

// readUntil reads st until what arrived matches re.
func readUntil(t *testing.T, st *wire.Stream, re *regexp.Regexp) string {
	t.Helper()
	ctx := ctxT(t)
	var got strings.Builder
	for !re.MatchString(got.String()) {
		ch, err := st.Recv(ctx)
		if err != nil {
			t.Fatalf("output so far %q: %v", got.String(), err)
		}
		got.Write(ch.Data)
	}
	return got.String()
}

// queued is what st holds now, without waiting for more.
func queued(st *wire.Stream) string {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var got strings.Builder
	for {
		ch, err := st.Recv(ctx)
		if err != nil {
			return got.String()
		}
		got.Write(ch.Data)
	}
}

func input(t *testing.T, st *wire.Stream, s string) {
	t.Helper()
	if _, err := st.Write([]byte(s)); err != nil {
		t.Fatalf("input %q: %v", s, err)
	}
}

// --- The spec's "Done when" ---

func TestHostInfoAnswersTheTempHome(t *testing.T) {
	f := startDaemon(t)
	c, hello := dial(t, f.sock)
	if hello.Home != f.home || hello.Proto != wire.ProtoV1 {
		t.Errorf("HELLO = %+v, want home %s", hello, f.home)
	}
	var info workspace.HostInfo
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, &info); err != nil {
		t.Fatalf("host.info: %v", err)
	}
	if info.Home != f.home {
		t.Errorf("host.info home = %q, want %q", info.Home, f.home)
	}
	if info.Version != "v0.0.0-test" || info.OS == "" {
		t.Errorf("host.info = %+v", info)
	}
}

func TestTermOpenAttachEchoes(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	_, st := openShell(t, c)
	// The tty echoes the command line, and where the prompt lands depends on
	// the shell (sh on Linux prints "$ hi"). The shell computes R:42, so it
	// shows up only in the output, never in the echo of the command.
	input(t, st, "echo R:$((40+2))\n")
	readUntil(t, st, regexp.MustCompile(`R:42`))
}

func TestTermOpenOutsideHomeIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	err := c.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Dir: "/etc", Cols: 80, Rows: 24}, nil)
	if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != "/etc" {
		t.Fatalf("term.open /etc = %v (code %q, params %v), want files.not_added", err, code, params)
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("a refused open left sessions %+v", l)
	}
}

func TestTermCloseEndsTheShellAndSendsExit(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	exited := exits(c)
	id, _ := openShell(t, c)
	if err := c.Call(ctxT(t), wire.MethodTermClose, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("term.close: %v", err)
	}
	e := wait(t, exited, "term.exit after term.close")
	if e.ID != id || e.Reason != "closed" {
		t.Errorf("term.exit = %+v, want id %s reason closed", e, id)
	}
	// The exit comes once the shell is reaped, and the session left the
	// registry before it was sent: another close names no session.
	if _, ok := f.d.sessions.Get(id); ok {
		t.Error("the session is still registered after its term.exit")
	}
	var we *wire.Error
	if err := c.Call(ctxT(t), wire.MethodTermClose, termIDParams{ID: id}, nil); !errors.As(err, &we) || we.Code != wire.CodeInvalidParams {
		t.Errorf("second term.close = %v, want a no-session error", err)
	}
}

func TestSocketAndDirectoryModes(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Type() != os.ModeSocket || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode = %v, want a socket 0600", fi.Mode())
	}
	di, err := os.Lstat(filepath.Dir(sock))
	if err != nil {
		t.Fatal(err)
	}
	if !di.IsDir() || di.Mode().Perm() != 0o700 {
		t.Errorf("socket directory mode = %v, want 0700", di.Mode())
	}
	if err := ln.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
	if _, err := os.Lstat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after Close the socket is still there: %v", err)
	}
}

func TestAttachBridgesAPipeAndExitsWhenItCloses(t *testing.T) {
	f := startDaemon(t)
	client, bridged := net.Pipe()
	attached := make(chan error, 1)
	go func() { attached <- Attach(context.Background(), f.sock, TokenPath(f.home), bridged, bridged) }()

	c, hello := handshake(t, client)
	if hello.Home != f.home {
		t.Errorf("HELLO through attach: home %q, want %q", hello.Home, f.home)
	}
	var info workspace.HostInfo
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, &info); err != nil || info.Home != f.home {
		t.Fatalf("host.info through attach = %+v, %v", info, err)
	}
	_ = c.Close() // closes the pipe's client end
	if err := wait(t, attached, "Attach to return after the pipe closed"); err != nil {
		t.Errorf("Attach = %v, want nil once the pipe closed", err)
	}
}

// --- Finding: terminal exit cleanup without an attachment ---

func TestExitWithNoClientAttachedLeavesTheRegistry(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	id := open(t, c, "/bin/sh", "-c", "exit 3")
	f.waitForgotten(t, id)
	if _, ok := f.d.sessions.Get(id); ok {
		t.Error("an exited session is still registered")
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("List = %+v, want empty", l)
	}
}

// --- Findings: term.detach coverage; exit after the last client detached ---

// The script answers lines on the tty until "stop", then waits on a FIFO the
// test writes, prints after:<line> and exits.
const detachScript = `echo ready; while read l; do [ "$l" = stop ] && break; echo "echo:$l"; done; read l < "$1"; echo "after:$l"`

func TestTermDetachStopsForwardingAndReattachFindsTheSessionAlive(t *testing.T) {
	f := startDaemon(t)
	fifo := filepath.Join(t.TempDir(), "go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := dial(t, f.sock)
	exited := exits(c)
	id := open(t, c, "/bin/sh", "-c", detachScript, "sh", fifo)
	first := attach(t, c, id)
	readUntil(t, first, regexp.MustCompile(`ready`))
	if err := c.Call(ctxT(t), wire.MethodTermDetach, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("term.detach: %v", err)
	}

	// Reattached, the session is alive: it answers input.
	second := attach(t, c, id)
	input(t, second, "hello\n")
	readUntil(t, second, regexp.MustCompile(`echo:hello`))

	// "stop" goes up before the detach: it still reaches the shell.
	input(t, second, "stop\n")
	if err := c.Call(ctxT(t), wire.MethodTermDetach, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("second term.detach: %v", err)
	}
	// Now nobody is attached: the script prints and exits.
	wrote := make(chan error, 1)
	go func() {
		w, err := os.OpenFile(fifo, os.O_WRONLY, 0) // #nosec G304 -- the test's own FIFO
		if err == nil {
			_, err = w.WriteString("x\n")
			err = errors.Join(err, w.Close())
		}
		wrote <- err
	}()
	if err := wait(t, wrote, "the script to read its FIFO"); err != nil {
		t.Fatal(err)
	}
	// It left the registry with nobody attached (its exit ran after its last
	// client detached), and nothing it printed after a detach was forwarded:
	// a round trip after that proves every DATA sent before it arrived.
	f.waitForgotten(t, id)
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, nil); err != nil {
		t.Fatalf("host.info: %v", err)
	}
	for name, st := range map[string]*wire.Stream{"first": first, "second": second} {
		if got := queued(st); strings.Contains(got, "after:") {
			t.Errorf("the %s attachment got output after its detach: %q", name, got)
		}
	}
	select {
	case e := <-exited:
		t.Errorf("a detached client got %+v", e)
	default:
	}
}

// --- Finding: resize is exercised end to end ---

func TestTermResizeReachesThePTY(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	id, st := openShell(t, c)
	if err := c.Call(ctxT(t), wire.MethodTermResize, termResizeParams{ID: id, Cols: 101, Rows: 37}, nil); err != nil {
		t.Fatalf("term.resize: %v", err)
	}
	// Wrapped in a marker the command line itself cannot echo, so the
	// prompt's position (sh on Linux prints "$ 37 101") does not matter.
	input(t, st, "printf 'S:%s:\\n' \"$(stty size)\"\n")
	readUntil(t, st, regexp.MustCompile(`S:37 101:`))

	var we *wire.Error
	err := c.Call(ctxT(t), wire.MethodTermResize, termResizeParams{ID: "000000000000", Cols: 80, Rows: 24}, nil)
	if !errors.As(err, &we) || we.Code != wire.CodeInvalidParams {
		t.Errorf("term.resize of no session = %v, want an invalid-params error", err)
	}
}

// --- Injected failures ---

var errBoom = errors.New("boom")

// faults makes a daemon's terminals fail on demand.
type faults struct {
	mu           sync.Mutex
	write, close error
}

func (f *faults) set(write, close error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.write, f.close = write, close
}

func (f *faults) get() (write, close error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.write, f.close
}

type faultyTerms struct {
	workspace.Terminals
	f *faults
}

func (t faultyTerms) Write(ctx context.Context, id string, data []byte) error {
	if err, _ := t.f.get(); err != nil {
		return err
	}
	return t.Terminals.Write(ctx, id, data)
}

func (t faultyTerms) Close(ctx context.Context, id string) error {
	if _, err := t.f.get(); err != nil {
		return err
	}
	return t.Terminals.Close(ctx, id)
}

type faultyHost struct {
	workspace.Host
	terms workspace.Terminals
}

func (h faultyHost) Terminals() workspace.Terminals { return h.terms }

// startFaulty serves a daemon whose terminals fail as the returned faults
// say. The faults are cleared before the daemon shuts down at cleanup.
func startFaulty(t *testing.T) (fixture, *faults) {
	t.Helper()
	flt := &faults{}
	f := startDaemon(t, func(d *Daemon) {
		d.host = faultyHost{Host: d.host, terms: faultyTerms{Terminals: d.host.Terminals(), f: flt}}
	})
	t.Cleanup(func() { flt.set(nil, nil) }) // runs before startDaemon's
	return f, flt
}

// --- Finding: a failed close keeps the session ---

func TestTermCloseThatFailsKeepsTheSession(t *testing.T) {
	f, flt := startFaulty(t)
	c, _ := dial(t, f.sock)
	id := open(t, c)
	flt.set(nil, errBoom)
	if err := c.Call(ctxT(t), wire.MethodTermClose, termIDParams{ID: id}, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("term.close with a failing hang-up = %v, want the failure", err)
	}
	if _, ok := f.d.sessions.Get(id); !ok {
		t.Fatal("a session whose close failed left the registry: nothing can retry it")
	}
	flt.set(nil, nil)
	if err := c.Call(ctxT(t), wire.MethodTermClose, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("term.close retried = %v", err)
	}
	f.waitForgotten(t, id)
}

// --- Finding: shutdown reports close failures and keeps those sessions ---

func TestShutdownNamesASessionThatDidNotCloseAndKeepsIt(t *testing.T) {
	f, flt := startFaulty(t)
	c, _ := dial(t, f.sock)
	id := open(t, c)
	flt.set(nil, errBoom)
	err := f.shutdown()
	if err == nil || !strings.Contains(err.Error(), id) || !errors.Is(err, errBoom) {
		t.Fatalf("ServeListener = %v, want the failure naming session %s", err, id)
	}
	if _, ok := f.d.sessions.Get(id); !ok {
		t.Fatal("a session that did not close left the registry: a later Close cannot find it")
	}
	flt.set(nil, nil)
	if err := f.d.Close(); err != nil {
		t.Fatalf("Close retried = %v", err)
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("after Close: %+v, want no sessions", l)
	}
	if _, err := (&conn{d: f.d}).termOpen(ctxT(t), json.RawMessage(`{"cols":80,"rows":24}`)); !errors.Is(err, errShuttingDown) {
		t.Errorf("term.open after Close = %v, want it refused", err)
	}
}

// --- Finding: input the terminal refuses is not dropped in silence ---

func TestRefusedInputHangsTheTerminalUp(t *testing.T) {
	f, flt := startFaulty(t)
	c, _ := dial(t, f.sock)
	exited := exits(c)
	id, st := openShell(t, c)
	flt.set(errBoom, nil)
	input(t, st, "echo hi\n")
	e := wait(t, exited, "term.exit after the terminal refused input")
	if e.ID != id || e.Reason != "closed" {
		t.Errorf("term.exit = %+v, want session %s hung up", e, id)
	}
	if _, ok := f.d.sessions.Get(id); ok {
		t.Error("the hung-up session is still registered")
	}
	if !f.logs.has("refused input") {
		t.Errorf("the refusal is not in the log: %q", f.logs.all())
	}
}

func TestRefusedInputThatCannotHangUpClosesTheConnection(t *testing.T) {
	f, flt := startFaulty(t)
	c, _ := dial(t, f.sock)
	id, st := openShell(t, c)
	flt.set(errBoom, errBoom)
	input(t, st, "echo hi\n")
	wait(t, c.Done(), "the connection to close")
	if _, ok := f.d.sessions.Get(id); !ok {
		t.Error("a session that did not hang up left the registry")
	}
	if !f.logs.has("hang-up failed") {
		t.Errorf("the failure is not in the log: %q", f.logs.all())
	}
}

// --- Finding: output that cannot be sent ends the attachment, not the session ---

// failingSend is a channel whose Send fails.
type failingSend struct{ channel }

func (failingSend) Send(uint64, []byte) error { return errBoom }

func TestOutputSendFailureEndsTheAttachmentNotTheSession(t *testing.T) {
	var first atomic.Bool
	first.Store(true)
	f := startDaemon(t, func(d *Daemon) {
		d.wrapChannel = func(ch channel) channel {
			if first.CompareAndSwap(true, false) {
				return failingSend{ch}
			}
			return ch
		}
	})
	c, _ := dial(t, f.sock)
	id, st := openShell(t, c)
	_, _ = st.Write([]byte("echo hi\n")) // output, whose send fails (the prompt may fail it first)
	wait(t, c.Done(), "the connection whose output failed to close")
	if !f.logs.has("boom") {
		t.Errorf("the failure is not in the log: %q", f.logs.all())
	}
	// The terminal is still there: another connection attaches and uses it.
	c2, _ := dial(t, f.sock)
	st2 := attach(t, c2, id)
	// A marker only the output can carry, wherever the prompt lands (sh on
	// Linux prints "$ again"): the echo of the line shows A:$((6*7)).
	input(t, st2, "echo A:$((6*7))\n")
	readUntil(t, st2, regexp.MustCompile(`A:42`))
}

// --- Finding: context cancellation interrupts HELLO ---

func TestServeConnStopsTheHandshakeWhenCtxEnds(t *testing.T) {
	d, err := New(Options{Home: t.TempDir(), Logf: (&logs{}).logf})
	if err != nil {
		t.Fatal(err)
	}
	d.helloTimeout = time.Hour // only the cancellation can end the handshake
	a, b := net.Pipe()         // nobody reads a: the server's HELLO blocks
	t.Cleanup(func() { _ = a.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- d.ServeConn(ctx, b) }()
	cancel()
	if err := wait(t, served, "ServeConn to return after its context ended"); !errors.Is(err, context.Canceled) {
		t.Errorf("ServeConn = %v, want it to name the cancellation", err)
	}
}

// --- Finding: test helpers are bounded ---

func TestHandshakeHelperFailsOnASilentServer(t *testing.T) {
	a, b := net.Pipe() // b never says anything
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	done := make(chan error, 1)
	go func() {
		_, _, err := handshakeErr(a, time.Now()) // a deadline already passed
		done <- err
	}()
	if err := wait(t, done, "the handshake helper to give up"); err == nil {
		t.Error("the handshake helper succeeded against a silent server")
	}
}

// --- Findings: the socket's directory ---

func TestListenRefusesAnOpenDirectory(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { // #nosec G302 -- the open directory under test
		t.Fatal(err)
	}
	if _, err := Listen(filepath.Join(dir, "ws.sock")); err == nil {
		t.Error("Listen in a 0755 directory succeeded")
	}
}

func TestListenNeverChmodsADirectoryItDidNotCreate(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750); err != nil { // #nosec G302 -- the open directory under test
		t.Fatal(err)
	}
	if _, err := Listen(filepath.Join(dir, "ws.sock")); err == nil {
		t.Error("Listen in an existing 0750 directory succeeded")
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o750 {
		t.Errorf("an existing directory was changed to %v", fi.Mode().Perm())
	}
}

func TestListenFixesTheModeOfTheDirectoryItCreates(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	old := syscall.Umask(0o277) // Mkdir(0700) gives 0500, a bind 0500
	t.Cleanup(func() { syscall.Umask(old) })
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if di, err := os.Lstat(filepath.Dir(sock)); err != nil || di.Mode().Perm() != 0o700 {
		t.Errorf("created directory = %v, %v; want 0700", di.Mode(), err)
	}
	if fi, err := os.Lstat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket = %v, %v; want 0600", fi.Mode(), err)
	}
}

func TestListenRefusesALinkedDirectory(t *testing.T) {
	base := shortDir(t)
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "run")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(filepath.Join(link, "ws.sock")); err == nil {
		t.Error("Listen through a symlinked directory succeeded")
	}
	if _, err := os.Lstat(filepath.Join(target, "ws.sock")); err == nil {
		t.Error("a socket was bound behind the link")
	}
}

// --- Finding: the bind is tied to the verified directory ---

func TestListenRefusesABindOutsideTheCheckedDirectory(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	sock := filepath.Join(dir, "ws.sock")
	// Between the checks and the bind, the path's directory is swapped for
	// another one: the bind lands there, not in the directory checked.
	testHookBeforeBind = func() {
		if err := os.Rename(dir, dir+".checked"); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { testHookBeforeBind = nil })
	ln, err := Listen(sock)
	if err == nil {
		_ = ln.Close()
		t.Fatal("Listen served a socket bound outside the directory it checked")
	}
	if !strings.Contains(err.Error(), "not in the directory checked") {
		t.Errorf("Listen = %v", err)
	}
	// The stray socket is left where the bind put it; nothing serves it.
	if _, err := net.Dial("unix", sock); err == nil {
		t.Error("the stray socket accepts connections")
	}
}

// --- Findings: stale sockets, the probe, two starters ---

// deadSocket leaves a socket at path that nobody answers on.
func deadSocket(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
}

func isSocket(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().Type() == os.ModeSocket
}

func TestListenReplacesADeadDaemonsSocket(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	deadSocket(t, sock)
	ln, err := Listen(sock)
	if err != nil {
		t.Fatalf("Listen over a dead daemon's socket = %v", err)
	}
	defer func() { _ = ln.Close() }()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("the new socket does not answer: %v", err)
	}
	_ = c.Close()
}

func TestListenWhileAnotherDaemonRunsLeavesItsSocket(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	first, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	if _, err := Listen(sock); !errors.Is(err, ErrRunning) {
		t.Fatalf("a second Listen = %v, want ErrRunning", err)
	}
	accepted := make(chan error, 1)
	go func() {
		c, err := first.Accept()
		if err == nil {
			_ = c.Close()
		}
		accepted <- err
	}()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("the first daemon's socket is gone: %v", err)
	}
	_ = c.Close()
	if err := wait(t, accepted, "the first daemon to accept"); err != nil {
		t.Errorf("the first daemon's Accept = %v", err)
	}
}

func TestListenLeavesADeadSocketWhileTheLockIsHeld(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	sock := filepath.Join(dir, "ws.sock")
	deadSocket(t, sock)
	// Another starter holds the lock: it may be about to bind.
	lock, err := os.OpenFile(filepath.Join(dir, "ws.lock"), os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304 -- a temp path
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil { // #nosec G115 -- a descriptor
		t.Fatal(err)
	}
	if _, err := Listen(sock); !errors.Is(err, ErrRunning) {
		t.Errorf("Listen while another holds the lock = %v, want ErrRunning", err)
	}
	if !isSocket(sock) {
		t.Error("the socket was removed without the lock")
	}
}

func TestListenRefusesALiveSocketItHasNoLockFor(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "ws.sock")
	live, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	if _, err := Listen(sock); !errors.Is(err, ErrRunning) {
		t.Errorf("Listen over a live socket = %v, want ErrRunning", err)
	}
	if !isSocket(sock) {
		t.Error("a live socket was removed")
	}
}

func TestListenLeavesASocketItCannotProbe(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root connects whatever the mode")
	}
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	deadSocket(t, sock)
	if err := os.Chmod(sock, 0); err != nil { // a connect now fails with EACCES, not ECONNREFUSED
		t.Fatal(err)
	}
	if _, err := Listen(sock); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Errorf("Listen over a socket it cannot probe = %v, want the probe's EACCES", err)
	}
	if !isSocket(sock) {
		t.Error("a socket whose probe was not refused was removed")
	}
}

// --- Accepting ---

// flakyListener fails its first Accept, then hands out conns, then blocks
// until Close.
type flakyListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
	failed atomic.Bool
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.failed.CompareAndSwap(false, true) {
		return nil, syscall.EMFILE
	}
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *flakyListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *flakyListener) Addr() net.Addr { return &net.UnixAddr{Name: "flaky", Net: "unix"} }

func TestServeKeepsAcceptingAfterAFailedAccept(t *testing.T) {
	lg := &logs{}
	d, err := New(Options{Home: t.TempDir(), Logf: lg.logf})
	if err != nil {
		t.Fatal(err)
	}
	now := make(chan time.Time)
	close(now)
	d.after = func(time.Duration) <-chan time.Time { return now }
	ln := &flakyListener{conns: make(chan net.Conn, 1), closed: make(chan struct{})}
	a, b := net.Pipe()
	ln.conns <- b
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- d.serve(ctx, ln) }()
	tokenFile := TokenPath(d.home)
	if err := writeToken(tokenFile, d.token); err != nil {
		t.Fatal(err)
	}
	authed, err := present(ctxT(t), a, "the pipe", tokenFile)
	if err != nil {
		t.Fatalf("token over the pipe: %v", err)
	}
	c, _ := handshake(t, authed)
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, nil); err != nil {
		t.Fatalf("host.info after a failed accept: %v", err)
	}
	cancel()
	if err := wait(t, served, "serve to return"); err != nil {
		t.Errorf("serve = %v", err)
	}
	if !lg.has("accept") {
		t.Errorf("the failed accept is not in the log: %q", lg.all())
	}
}

func TestServeConnInProcess(t *testing.T) {
	home := t.TempDir()
	d, err := New(Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	a, b := net.Pipe()
	served := make(chan error, 1)
	go func() { served <- d.ServeConn(context.Background(), b) }()
	c, _ := handshake(t, a)
	var info workspace.HostInfo
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, &info); err != nil || info.Home != home {
		t.Fatalf("host.info = %+v, %v", info, err)
	}
	_ = c.Close()
	if err := wait(t, served, "ServeConn to return after the client closed"); err != nil {
		t.Errorf("ServeConn = %v", err)
	}
}

func TestRegistryIDsAreUniqueAndListed(t *testing.T) {
	r := NewRegistry()
	a, err := r.Register(Entry{Session: workspace.Session{Kind: "terminal"}, Term: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := r.Register(Entry{Session: workspace.Session{Kind: "terminal"}, Term: "t2"})
	if a == b {
		t.Fatalf("two sessions got id %s", a)
	}
	if l := r.List(); len(l) != 2 || l[0].ID != a || l[1].ID != b {
		t.Errorf("List = %+v, want %s then %s", l, a, b)
	}
	if e, ok := r.Get(a); !ok || e.Term != "t1" || e.ID != a {
		t.Errorf("Get(%s) = %+v, %v", a, e, ok)
	}
	if _, ok := r.End(a); !ok {
		t.Error("End of a live session reported false")
	}
	if _, ok := r.Get(a); ok {
		t.Error("an ended session is still there")
	}
	if _, ok := r.End(a); ok {
		t.Error("ending twice reported true")
	}
}

func TestCloseEndsEverySession(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	open(t, c)
	open(t, c)
	if err := f.d.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("after Close: %+v, want no sessions", l)
	}
}

// --- Attach: either side closing, the drain bound, the half-close, out ---

func TestAttachWithNoDaemonNamesTheSocket(t *testing.T) {
	sock := filepath.Join(shortDir(t), "ws.sock")
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	err := Attach(context.Background(), sock, filepath.Join(filepath.Dir(sock), "ws.token"), b, b)
	if err == nil || !strings.Contains(err.Error(), sock) {
		t.Errorf("Attach with no daemon = %v, want an error naming %s", err, sock)
	}
}

// server listens on a fresh socket and runs serve on its first connection.
func server(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	sock := filepath.Join(shortDir(t), "ws.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		serve(c)
	}()
	return sock
}

// readAll reads c to its end.
func readAll(c net.Conn) []byte {
	b, _ := io.ReadAll(c)
	return b
}

func TestAttachDrainsTheReplyAfterInputEnds(t *testing.T) {
	// A server that answers only once its client has finished writing.
	sock := server(t, func(c net.Conn) {
		_, _ = c.Write(append([]byte("reply to "), readAll(c)...))
	})
	sc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := bridge(ctxT(t), sc, strings.NewReader("request"), &out, time.After); err != nil {
		t.Fatalf("Attach = %v", err)
	}
	if got := out.String(); got != "reply to request" {
		t.Errorf("Attach delivered %q, want the whole reply after input ended", got)
	}
}

func TestAttachReturnsWhenTheDaemonCloses(t *testing.T) {
	sock := server(t, func(net.Conn) {}) // accepts and hangs up
	in, w := io.Pipe()                   // input that never ends
	t.Cleanup(func() { _ = w.Close() })
	attached := make(chan error, 1)
	sc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { attached <- bridge(context.Background(), sc, in, io.Discard, time.After) }()
	if err := wait(t, attached, "Attach to return after the daemon hung up"); err != nil {
		t.Errorf("Attach = %v", err)
	}
}

// notifyingWriter signals once what it was given contains want.
type notifyingWriter struct {
	mu   sync.Mutex
	b    strings.Builder
	want string
	seen chan struct{}
	once sync.Once
}

func (w *notifyingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.b.Write(p)
	if strings.Contains(w.b.String(), w.want) {
		w.once.Do(func() { close(w.seen) })
	}
	return len(p), nil
}

// fakeTimer is an after func the test fires; armed says it was started.
type fakeTimer struct {
	armed, fire chan struct{}
	once        sync.Once
}

func newFakeTimer() *fakeTimer {
	return &fakeTimer{armed: make(chan struct{}), fire: make(chan struct{})}
}

func (f *fakeTimer) after(time.Duration) <-chan time.Time {
	f.once.Do(func() { close(f.armed) })
	ch := make(chan time.Time, 1)
	go func() {
		<-f.fire
		ch <- time.Time{}
	}()
	return ch
}

func TestAttachReturnsWhenThePeerKeepsItsSideOpen(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	// A peer that reads the request to its end, replies, and never closes.
	sock := server(t, func(c net.Conn) {
		readAll(c)
		_, _ = c.Write([]byte("reply"))
		<-release
	})
	sc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	timer := newFakeTimer()
	out := &notifyingWriter{want: "reply", seen: make(chan struct{})}
	attached := make(chan error, 1)
	// No deadline on the context: only the drain bound can end it.
	go func() { attached <- bridge(context.Background(), sc, strings.NewReader("request"), out, timer.after) }()
	wait(t, timer.armed, "the drain bound to start")
	wait(t, out.seen, "the reply to be passed on while draining")
	close(timer.fire)
	if err := wait(t, attached, "Attach to return at the drain bound"); err != nil {
		t.Errorf("Attach = %v", err)
	}
}

// halfCloseFails is a conn whose CloseWrite fails with err.
type halfCloseFails struct {
	net.Conn
	err error
}

func (c halfCloseFails) CloseWrite() error { return c.err }

func TestAttachReportsAFailedHalfClose(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = b.Close() })
	go func() { _, _ = io.Copy(io.Discard, b) }()
	err := bridge(ctxT(t), halfCloseFails{Conn: a, err: errBoom}, strings.NewReader("x"), io.Discard, newFakeTimer().after)
	if !errors.Is(err, errBoom) {
		t.Errorf("bridge = %v, want the half-close failure", err)
	}

	// A half-close that fails because the daemon is already gone is no error.
	c, d := net.Pipe()
	t.Cleanup(func() { _ = d.Close() })
	go func() { _, _ = io.Copy(io.Discard, d) }()
	timer := newFakeTimer()
	close(timer.fire)
	if err := bridge(ctxT(t), halfCloseFails{Conn: c, err: syscall.ENOTCONN}, strings.NewReader("x"), io.Discard, timer.after); err != nil {
		t.Errorf("bridge with the peer gone = %v, want nil", err)
	}
}

// gatedOut is an out whose Write blocks until release; active counts the
// writes in progress.
type gatedOut struct {
	entered, release chan struct{}
	once             sync.Once
	active           atomic.Int32
}

func (w *gatedOut) Write(p []byte) (int, error) {
	w.active.Add(1)
	defer w.active.Add(-1)
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return len(p), nil
}

// releasingConn releases out's blocked Write when the bridge closes it, as
// a closed stdout would fail it.
type releasingConn struct {
	net.Conn
	out  *gatedOut
	once sync.Once
}

func (c *releasingConn) Close() error {
	c.once.Do(func() { close(c.out.release) })
	return c.Conn.Close()
}

func (c *releasingConn) CloseWrite() error { return nil }

// blockingReader blocks until fail is closed, then fails with errBoom.
type blockingReader struct{ fail chan struct{} }

func (r blockingReader) Read([]byte) (int, error) {
	<-r.fail
	return 0, errBoom
}

func TestBridgeNeverUsesOutAfterItReturns(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   func(fail chan struct{}) io.Reader
		end  func(cancel context.CancelFunc, timer *fakeTimer, fail chan struct{})
		want error
	}{
		{
			name: "context ended",
			in:   func(fail chan struct{}) io.Reader { return blockingReader{fail} },
			end:  func(cancel context.CancelFunc, _ *fakeTimer, _ chan struct{}) { cancel() },
			want: context.Canceled,
		},
		{
			name: "drain bound passed",
			in:   func(chan struct{}) io.Reader { return strings.NewReader("") },
			end:  func(_ context.CancelFunc, timer *fakeTimer, _ chan struct{}) { close(timer.fire) },
		},
		{
			name: "input failed",
			in:   func(fail chan struct{}) io.Reader { return blockingReader{fail} },
			end:  func(_ context.CancelFunc, _ *fakeTimer, fail chan struct{}) { close(fail) },
			want: errBoom,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			t.Cleanup(func() { _ = b.Close() })
			out := &gatedOut{entered: make(chan struct{}), release: make(chan struct{})}
			sc := &releasingConn{Conn: a, out: out}
			go func() { _, _ = b.Write([]byte("output")) }()
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			fail := make(chan struct{})
			t.Cleanup(func() {
				select {
				case <-fail:
				default:
					close(fail)
				}
			})
			timer := newFakeTimer()
			returned := make(chan error, 1)
			go func() {
				err := bridge(ctx, sc, tc.in(fail), out, timer.after)
				if n := out.active.Load(); n != 0 {
					err = errors.Join(err, fmt.Errorf("returned with %d writes to out in progress", n))
				}
				returned <- err
			}()
			wait(t, out.entered, "a write to out")
			if tc.name == "drain bound passed" {
				wait(t, timer.armed, "the drain bound to start")
			}
			tc.end(cancel, timer, fail)
			err := wait(t, returned, "bridge to return")
			if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("bridge = %v, want %v", err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "in progress") {
				t.Error(err)
			}
		})
	}
}
