package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// testTimeout bounds every wait, so a regression fails instead of hanging;
// nothing here sleeps or asserts how long something took.
const testTimeout = 15 * time.Second

const server = "ab12cd34"

var size = workspace.Size{Cols: 80, Rows: 24}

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

// done is a channel closed once fn returns.
func done(fn func()) <-chan struct{} {
	ch := make(chan struct{})
	go func() { defer close(ch); fn() }()
	return ch
}

// pipeClient is a Client connected over the pipe dialer to an in-process
// daemon on a temp HOME; the stream it was dialed over is returned too.
func pipeClient(t *testing.T) (*Client, string, io.ReadWriteCloser) {
	t.Helper()
	// The daemons' terminals inherit this process's environment (F5.4.T3
	// gives them their own): a temp HOME and /bin/sh keep the user's shell
	// profile out of them.
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "") // macOS sh saves history on hang-up, into the HOME being removed
	p := sshx.NewPipeDialer(sshx.PipeOptions{Dir: dir, Version: "v0.0.0-test", Logf: t.Logf})
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("PipeDialer.Close: %v", err)
		}
	})
	rwc, err := p.Dial(ctxT(t), "box")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Connect(ctxT(t), rwc, server, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() }) // net.Pipe's Close never fails
	home, _ := p.Home("box")
	return c, home, rwc
}

// recorder is a sink that keeps every chunk it is handed.
type recorder struct {
	mu     sync.Mutex
	chunks []workspace.TermChunk
	signal chan struct{} // cap 1: a chunk arrived
	hold   chan struct{} // when set, the first chunk waits for it to close
	held   chan struct{} // closed once the first chunk is being held
	once   sync.Once
}

func newRecorder() *recorder { return &recorder{signal: make(chan struct{}, 1)} }

func (r *recorder) sink(c workspace.TermChunk) {
	if r.hold != nil {
		r.once.Do(func() {
			close(r.held)
			<-r.hold
		})
	}
	c.Data = bytes.Clone(c.Data)
	r.mu.Lock()
	r.chunks = append(r.chunks, c)
	r.mu.Unlock()
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

func (r *recorder) all() []workspace.TermChunk {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]workspace.TermChunk(nil), r.chunks...)
}

func text(chunks []workspace.TermChunk) string {
	var b strings.Builder
	for _, c := range chunks {
		b.Write(c.Data)
	}
	return b.String()
}

// waitFor waits until ok holds for the chunks received so far.
func (r *recorder) waitFor(t *testing.T, what string, ok func([]workspace.TermChunk) bool) []workspace.TermChunk {
	t.Helper()
	ctx := ctxT(t)
	for {
		got := r.all()
		if ok(got) {
			return got
		}
		select {
		case <-r.signal:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s; got %q", what, text(got))
		}
	}
}

func (r *recorder) waitText(t *testing.T, marker string) []workspace.TermChunk {
	t.Helper()
	return r.waitFor(t, "output "+marker, func(c []workspace.TermChunk) bool { return strings.Contains(text(c), marker) })
}

func (r *recorder) waitExit(t *testing.T) []workspace.TermChunk {
	t.Helper()
	return r.waitFor(t, "the exit chunk", func(c []workspace.TermChunk) bool { return len(c) > 0 && c[len(c)-1].Exit != nil })
}

// openAttached opens a login shell in home and attaches rec to it.
func openAttached(t *testing.T, c *Client, rec *recorder) (string, func()) {
	t.Helper()
	terms := c.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	detach, err := terms.Attach(ctxT(t), id, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	return id, detach
}

func write(t *testing.T, c *Client, id, s string) {
	t.Helper()
	if err := c.Terminals().Write(ctxT(t), id, []byte(s)); err != nil {
		t.Fatalf("Write %q: %v", s, err)
	}
}

// The tty echoes each command line, and where the prompt lands depends on
// the shell (CI's sh prints "$ " first). Each marker below is computed by
// the shell ("h""i:$((40+2))" prints hi:42), so it shows up only in the
// output, never in the echo of the command.

// --- The spec's "Done when" ---

func TestInfoReportsTheDaemonsTempHome(t *testing.T) {
	c, home, _ := pipeClient(t)
	info, err := c.Info(ctxT(t))
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Home != home || info.Version != "v0.0.0-test" || info.OS == "" || info.Arch == "" {
		t.Errorf("Info = %+v, want home %s and the daemon's version", info, home)
	}
}

func TestHomeTerminalOpenAttachWriteDeliversOutput(t *testing.T) {
	c, _, _ := pipeClient(t)
	rec := newRecorder()
	id, _ := openAttached(t, c, rec)
	write(t, c, id, "echo \"h\"\"i:$((40+2))\"\n")
	rec.waitText(t, "hi:42")
}

func TestCloseEndsTheTerminalWithAnExitChunk(t *testing.T) {
	c, _, _ := pipeClient(t)
	rec := newRecorder()
	id, _ := openAttached(t, c, rec)
	write(t, c, id, "echo \"u\"\"p:$((1+1))\"\n")
	rec.waitText(t, "up:2")
	if err := c.Terminals().Close(ctxT(t), id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	rec.waitExit(t)
	// The exit chunk is the last: the attachment's goroutine ends with it.
	wait(t, done(c.terms.wg.Wait), "the attachment to end after its exit")
	got := rec.all()
	last := got[len(got)-1]
	if last.Exit.Reason != "closed" || len(last.Data) != 0 {
		t.Errorf("last chunk = %+v (exit %+v), want an exit with reason closed", last, *last.Exit)
	}
	for _, ch := range got[:len(got)-1] {
		if ch.Exit != nil {
			t.Errorf("an exit before the last chunk: %+v", ch)
		}
	}
	if want := int64(len(text(got))); last.Offset != want {
		t.Errorf("exit offset = %d, want %d (every byte delivered before it)", last.Offset, want)
	}
	// The id is gone with its exit.
	if err := c.Terminals().Write(ctxT(t), id, []byte("x")); err == nil {
		t.Error("Write after the exit succeeded")
	}
}

func TestACallAfterThePipeClosedIsOffline(t *testing.T) {
	c, _, rwc := pipeClient(t)
	if err := rwc.Close(); err != nil {
		t.Fatal(err)
	}
	wait(t, c.Done(), "the client to see the pipe close")
	if code, _ := workspace.CodeOf(c.Err()); code != "remote.offline" {
		t.Errorf("Err = %v, want remote.offline", c.Err())
	}
	if _, err := c.Info(ctxT(t)); !isCode(err, "remote.offline") {
		t.Errorf("Info = %v, want remote.offline", err)
	}
	if _, err := c.Terminals().Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size); !isCode(err, "remote.offline") {
		t.Errorf("Open = %v, want remote.offline", err)
	}
	if err := c.Terminals().Write(ctxT(t), "000000000000", []byte("x")); !isCode(err, "remote.offline") {
		t.Errorf("Write = %v, want remote.offline (the bytes are dropped, FR-21)", err)
	}
}

func isCode(err error, code string) bool {
	got, _ := workspace.CodeOf(err)
	return got == code
}

// --- Beyond the spec's list ---

func TestOutputThenExitCodeInOrder(t *testing.T) {
	c, _, _ := pipeClient(t)
	rec := newRecorder()
	id, _ := openAttached(t, c, rec)
	write(t, c, id, "echo \"o\"\"k:$((1+1))\"; exit 3\n")
	got := rec.waitExit(t)
	last := got[len(got)-1]
	if last.Exit.Code != 3 || last.Exit.Reason != "exited" {
		t.Errorf("exit = %+v, want code 3, exited", *last.Exit)
	}
	if !strings.Contains(text(got), "ok:2") {
		t.Errorf("output before the exit = %q, want ok:2", text(got))
	}
}

func TestOpenOutsideHomeIsRefusedWithTheDaemonsCode(t *testing.T) {
	c, _, _ := pipeClient(t)
	_, err := c.Terminals().Open(ctxT(t), "/etc", nil, size)
	if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != "/etc" {
		t.Errorf("Open /etc = %v, want files.not_added", err)
	}
}

func TestDetachStopsDeliveryAndTheSessionKeepsRunning(t *testing.T) {
	c, _, _ := pipeClient(t)
	first := newRecorder()
	id, detach := openAttached(t, c, first)
	write(t, c, id, "echo \"o\"\"ne:$((0+1))\"\n")
	first.waitText(t, "one:1")
	detach()
	detach() // twice is fine
	if err := c.Terminals().Write(ctxT(t), id, []byte("x")); err == nil {
		t.Error("Write with no attachment succeeded")
	}

	second := newRecorder()
	if _, err := c.Terminals().Attach(ctxT(t), id, 0, second.sink); err != nil {
		t.Fatalf("reattach: %v", err)
	}
	write(t, c, id, "echo \"t\"\"wo:$((1+1))\"\n")
	second.waitText(t, "two:2")
	if strings.Contains(text(first.all()), "two:2") {
		t.Error("the detached sink got output written after its detach")
	}
}

func TestASecondAttachReplacesTheFirst(t *testing.T) {
	c, _, _ := pipeClient(t)
	first := newRecorder()
	id, detachFirst := openAttached(t, c, first)
	second := newRecorder()
	if _, err := c.Terminals().Attach(ctxT(t), id, 0, second.sink); err != nil {
		t.Fatalf("second Attach: %v", err)
	}
	write(t, c, id, "echo \"a\"\"b:$((2+2))\"\n")
	second.waitText(t, "ab:4")
	// The replaced attachment's detach leaves the second one attached.
	detachFirst()
	write(t, c, id, "echo \"c\"\"d:$((3+3))\"\n")
	second.waitText(t, "cd:6")
	if s := text(first.all()); strings.Contains(s, "ab:4") || strings.Contains(s, "cd:6") {
		t.Errorf("the replaced sink got %q", s)
	}
}

func TestWriteNeedsAnAttachment(t *testing.T) {
	c, _, _ := pipeClient(t)
	id, err := c.Terminals().Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Terminals().Write(ctxT(t), id, []byte("echo x\n")); err == nil {
		t.Error("Write before any Attach succeeded")
	}
}

func TestResizeAndUnknownSessions(t *testing.T) {
	c, _, _ := pipeClient(t)
	rec := newRecorder()
	id, _ := openAttached(t, c, rec)
	if err := c.Terminals().Resize(ctxT(t), id, workspace.Size{Cols: 101, Rows: 37}); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	write(t, c, id, "stty size | sed 's/^/S:/'\n")
	rec.waitText(t, "S:37 101")

	terms := c.Terminals()
	if err := terms.Resize(ctxT(t), "000000000000", size); !isCode(err, "remote.session_ended") {
		t.Errorf("Resize of an unknown session = %v, want the daemon's remote.session_ended", err)
	}
	if _, err := terms.Attach(ctxT(t), "000000000000", 0, rec.sink); !isCode(err, "remote.session_ended") {
		t.Errorf("Attach of an unknown session = %v, want the daemon's remote.session_ended", err)
	}
}

func TestUnfilledPartsAnswerProtocol(t *testing.T) {
	c, _, _ := pipeClient(t)
	for name, part := range map[string]any{
		"files": c.Files(), "git": c.Git(), "search": c.Search(), "orch": c.Orch(), "agents": c.Agents(),
	} {
		u, ok := part.(interface{ Err() error })
		if !ok {
			t.Errorf("%s = %T, want a part that answers remote.protocol", name, part)
			continue
		}
		if code, params := workspace.CodeOf(u.Err()); code != "remote.protocol" || params["part"] != name {
			t.Errorf("%s.Err() = %v (%v), want remote.protocol naming it", name, u.Err(), params)
		}
	}
	if c.Server() != server {
		t.Errorf("Server() = %q", c.Server())
	}
}

func TestAttachmentGoroutinesEndWithTheConnection(t *testing.T) {
	c, _, _ := pipeClient(t)
	for range 3 {
		openAttached(t, c, newRecorder())
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wait(t, done(c.terms.wg.Wait), "the attachments' goroutines to end")
	c.terms.mu.Lock()
	n := len(c.terms.attached)
	c.terms.mu.Unlock()
	if n != 0 {
		t.Errorf("%d attachments left after the connection closed", n)
	}
}

// --- Against a scripted server, for orders a real daemon rarely shows ---

// fake is a Client wired to a server-side wire.Conn the test scripts.
type fake struct {
	c   *Client
	srv *wire.Conn
}

func newFake(t *testing.T, handlers map[string]wire.Handler) fake {
	t.Helper()
	a, b := net.Pipe()
	srv := wire.NewConn(b, wire.Daemon)
	for m, h := range handlers {
		srv.Handle(m, h)
	}
	// The client sends nothing until a test calls it, so the table is in
	// place before the first request.
	c := New(wire.NewConn(a, wire.Client), server)
	t.Cleanup(func() { _ = c.Close(); _ = srv.Close() })
	return fake{c: c, srv: srv}
}

func exitParams(id string, code int, reason string) map[string]any {
	return map[string]any{"id": id, "code": code, "reason": reason}
}

func TestExitBeforeTheAttachAnswerStillComesLast(t *testing.T) {
	var f fake
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(context.Context, json.RawMessage) (any, error) {
			// A session that ended before the attach: its output and its
			// exit reach the client ahead of the answer.
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			if err := st.Send(0, []byte("abc")); err != nil {
				return nil, err
			}
			if err := f.srv.Notify(wire.MethodTermExit, exitParams("s1", 7, "exited")); err != nil {
				return nil, err
			}
			return map[string]any{"channel": st.ID(), "start": 0, "gap": 0}, nil
		},
	})
	rec := newRecorder()
	if _, err := f.c.Terminals().Attach(ctxT(t), "s1", 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	got := rec.waitExit(t)
	if text(got) != "abc" {
		t.Errorf("output = %q, want abc", text(got))
	}
	last := got[len(got)-1]
	if last.Offset != 3 || last.Exit.Code != 7 || last.Exit.Reason != "exited" {
		t.Errorf("exit chunk = %+v (%+v), want offset 3, code 7", last, *last.Exit)
	}
}

func TestGapsAreReportedFromTheAnswerAndTheOffsets(t *testing.T) {
	var f fake
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(context.Context, json.RawMessage) (any, error) {
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			// From 0, the server holds bytes from 10 on; later 20 more go missing.
			if err := st.Send(10, []byte("x")); err != nil {
				return nil, err
			}
			if err := st.Send(31, []byte("y")); err != nil {
				return nil, err
			}
			return map[string]any{"channel": st.ID(), "start": 10, "gap": 10}, nil
		},
	})
	rec := newRecorder()
	if _, err := f.c.Terminals().Attach(ctxT(t), "s1", 0, rec.sink); err != nil {
		t.Fatal(err)
	}
	got := rec.waitFor(t, "two chunks", func(c []workspace.TermChunk) bool { return len(c) == 2 })
	want := []workspace.TermChunk{{Offset: 10, Data: []byte("x"), Gap: 10}, {Offset: 31, Data: []byte("y"), Gap: 20}}
	for i := range want {
		if got[i].Offset != want[i].Offset || got[i].Gap != want[i].Gap || !bytes.Equal(got[i].Data, want[i].Data) {
			t.Errorf("chunk %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAnAbandonedAttachIsUndone(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	detached := make(chan string, 4)
	var f fake
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(_ context.Context, params json.RawMessage) (any, error) {
			var p struct{ ID string }
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			if p.ID == "s1" {
				close(entered)
				<-release // the caller gives up meanwhile
				if err := st.Send(0, []byte("late")); err != nil {
					return nil, err
				}
			}
			return map[string]any{"channel": st.ID(), "start": 0, "gap": 0}, nil
		},
		wire.MethodTermDetach: func(_ context.Context, params json.RawMessage) (any, error) {
			var p struct{ ID string }
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			detached <- p.ID
			return nil, nil
		},
	})
	rec := newRecorder()
	ctx, cancel := context.WithCancel(ctxT(t))
	errc := make(chan error, 1)
	go func() {
		_, err := f.c.Terminals().Attach(ctx, "s1", 0, rec.sink)
		errc <- err
	}()
	wait(t, entered, "the attach to reach the server")
	cancel()
	if err := wait(t, errc, "Attach to return when its ctx ended"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Attach = %v, want context.Canceled", err)
	}
	close(release)
	// The server attached after all: the client undoes it, before any other
	// attach goes out.
	if id := wait(t, detached, "the abandoned attach's term.detach"); id != "s1" {
		t.Errorf("term.detach for %q, want s1", id)
	}
	other := newRecorder()
	if _, err := f.c.Terminals().Attach(ctxT(t), "s2", 0, other.sink); err != nil {
		t.Fatalf("a later Attach: %v", err)
	}
	// That Attach waited for the undoing to finish.
	f.c.terms.mu.Lock()
	_, left := f.c.terms.attached["s1"]
	f.c.terms.mu.Unlock()
	if left {
		t.Error("the abandoned attachment is still registered")
	}
	if len(rec.all()) != 0 {
		t.Errorf("the abandoned sink got %q", text(rec.all()))
	}
	select {
	case <-f.c.Done():
		t.Errorf("the connection closed: %v", f.c.Err())
	default:
	}
}

func TestADetachLeavesALaterAttachOfTheSessionAlone(t *testing.T) {
	detached := make(chan string, 4)
	var f fake
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(context.Context, json.RawMessage) (any, error) {
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			return map[string]any{"channel": st.ID(), "start": 0, "gap": 0}, nil
		},
		wire.MethodTermDetach: func(_ context.Context, params json.RawMessage) (any, error) {
			detached <- string(params)
			return nil, nil
		},
	})
	terms := f.c.terms
	detach, err := terms.Attach(ctxT(t), "s1", 0, newRecorder().sink)
	if err != nil {
		t.Fatal(err)
	}
	// The detach's exchange with the daemon waits behind an attach of the
	// same session that the registry took first (the test holds ops, and
	// registers the later attachment as that Attach does).
	terms.ops <- struct{}{}
	detach()
	terms.register("s1", newRecorder().sink)
	terms.release()
	wait(t, done(terms.wg.Wait), "the detach to finish")
	select {
	case p := <-detached:
		t.Errorf("term.detach %s sent: it would end the later attachment on the daemon", p)
	default:
	}
}

func TestAMalformedExitEndsTheConnectionAsProtocol(t *testing.T) {
	f := newFake(t, nil)
	if err := f.srv.Notify(wire.MethodTermExit, "not an object"); err != nil {
		t.Fatal(err)
	}
	wait(t, f.c.Done(), "the client to close the connection")
	if !isCode(f.c.Err(), "remote.protocol") {
		t.Errorf("Err = %v, want remote.protocol", f.c.Err())
	}
}

// A sink that holds a chunk holds the daemon's flood at the stream window
// (wire credits) instead of overflowing the client's buffer; once released,
// the whole flood arrives, in order, and the connection stays up.
func TestAHeldSinkHoldsTheFloodAtTheWindowAndLosesNothing(t *testing.T) {
	var f fake
	const flood = 1 + wire.MaxStreamBuffer + wire.MaxDataChunk // more than the client would buffer
	sent := make(chan error, 1)
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(context.Context, json.RawMessage) (any, error) {
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			go func() {
				// A first chunk the sink holds, then the rest of the flood.
				err := st.Send(0, []byte("a"))
				if err == nil {
					err = st.Send(1, bytes.Repeat([]byte("b"), flood-1))
				}
				sent <- err
			}()
			return map[string]any{"channel": st.ID(), "start": 0, "gap": 0}, nil
		},
	})
	rec := newRecorder()
	rec.hold, rec.held = make(chan struct{}), make(chan struct{})
	if _, err := f.c.Terminals().Attach(ctxT(t), "s1", 0, rec.sink); err != nil {
		t.Fatal(err)
	}
	wait(t, rec.held, "the first chunk")
	select {
	case err := <-sent:
		t.Fatalf("the flood went out whole (%v) while the sink held its first chunk", err)
	default:
	}
	close(rec.hold)
	if err := wait(t, sent, "the flood"); err != nil {
		t.Fatalf("flood: %v", err)
	}
	got := rec.waitFor(t, "the whole flood", func(c []workspace.TermChunk) bool { return len(text(c)) >= flood })
	if txt := text(got); len(txt) != flood || txt[0] != 'a' || strings.Count(txt, "b") != flood-1 {
		t.Errorf("got %d bytes, want the %d of the flood in order", len(txt), flood)
	}
	for i, c := range got {
		if c.Gap != 0 {
			t.Errorf("chunk %d has a gap of %d, want none", i, c.Gap)
		}
	}
	if err := f.c.Err(); err != nil {
		t.Errorf("connection ended: %v", err)
	}
}

func TestADetachThatFailsClosesTheConnection(t *testing.T) {
	var f fake
	boom := errors.New("boom")
	f = newFake(t, map[string]wire.Handler{
		wire.MethodTermAttach: func(context.Context, json.RawMessage) (any, error) {
			st, err := f.srv.OpenStream()
			if err != nil {
				return nil, err
			}
			return map[string]any{"channel": st.ID(), "start": 0, "gap": 0}, nil
		},
		wire.MethodTermDetach: func(context.Context, json.RawMessage) (any, error) { return nil, boom },
	})
	detach, err := f.c.Terminals().Attach(ctxT(t), "s1", 0, newRecorder().sink)
	if err != nil {
		t.Fatal(err)
	}
	detach()
	wait(t, f.c.Done(), "the client to close the connection")
	if err := f.c.Err(); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("Err = %v, want the detach's failure", err)
	}
}

func TestInfoFillsWhatHostInfoLeavesOutFromTheHello(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	served := make(chan *wire.Conn, 1)
	go func() {
		if err := wire.WriteHello(b, wire.ServerHello{Proto: 1, Orch: "v9.9.9", OS: "linux", Arch: "arm64", Home: "/home/me"}); err != nil {
			t.Error(err)
		}
		if _, err := wire.ReadClientHello(b); err != nil {
			t.Error(err)
		}
		srv := wire.NewConn(b, wire.Daemon)
		srv.Handle(wire.MethodHostInfo, func(context.Context, json.RawMessage) (any, error) {
			return workspace.HostInfo{Hostname: "devbox"}, nil
		})
		served <- srv
	}()
	c, err := Connect(ctxT(t), a, server, wire.ClientHello{Proto: wire.ProtoV1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	srv := wait(t, served, "the server")
	t.Cleanup(func() { _ = srv.Close() })
	info, err := c.Info(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	want := workspace.HostInfo{OS: "linux", Arch: "arm64", Home: "/home/me", Hostname: "devbox", Version: "v9.9.9"}
	if info.OS != want.OS || info.Arch != want.Arch || info.Home != want.Home || info.Hostname != want.Hostname || info.Version != want.Version {
		t.Errorf("Info = %+v, want %+v", info, want)
	}
}

// A dev build's daemon says "dev" in host.info and in its HELLO's orch, which
// tells no two builds apart: Info names it by the HELLO's build key instead,
// the way the upgrade ask does (versionName). A release keeps its version.
func TestInfoNamesADevBuildByItsBuildKey(t *testing.T) {
	for _, tc := range []struct{ name, infoVersion, orch, build, want string }{
		{"dev build", "dev", "dev", "dev-676fddad3dcc", "dev-676fddad3dcc"},
		{"dev build, host.info empty", "", "dev", "dev-676fddad3dcc", "dev-676fddad3dcc"},
		{"release", "v0.33.0", "v0.33.0", "v0.33.0-linux-amd64", "v0.33.0"},
		{"dev build without a key", "dev", "dev", "", "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
			served := make(chan *wire.Conn, 1)
			go func() {
				if err := wire.WriteHello(b, wire.ServerHello{Proto: 1, Orch: tc.orch, Build: tc.build}); err != nil {
					t.Error(err)
				}
				if _, err := wire.ReadClientHello(b); err != nil {
					t.Error(err)
				}
				srv := wire.NewConn(b, wire.Daemon)
				srv.Handle(wire.MethodHostInfo, func(context.Context, json.RawMessage) (any, error) {
					return workspace.HostInfo{Version: tc.infoVersion}, nil
				})
				served <- srv
			}()
			c, err := Connect(ctxT(t), a, server, wire.ClientHello{Proto: wire.ProtoV1})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			srv := wait(t, served, "the server")
			t.Cleanup(func() { _ = srv.Close() })
			info, err := c.Info(ctxT(t))
			if err != nil {
				t.Fatal(err)
			}
			if info.Version != tc.want {
				t.Errorf("Info().Version = %q, want %q", info.Version, tc.want)
			}
		})
	}
}

func TestHandshakeHonoursItsContext(t *testing.T) {
	a, b := net.Pipe() // nobody writes a HELLO on b
	t.Cleanup(func() { _ = b.Close() })
	ctx, cancel := context.WithCancel(ctxT(t))
	errc := make(chan error, 1)
	go func() {
		_, _, err := Handshake(ctx, a, wire.ClientHello{Proto: wire.ProtoV1})
		errc <- err
	}()
	cancel()
	if err := wait(t, errc, "Handshake to give up"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Handshake = %v, want context.Canceled", err)
	}
	if _, err := a.Write([]byte{0}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("the stream is still open after a failed handshake: %v", err)
	}
}

func TestHandshakeRefusesAServerThatSaysSomethingElse(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = b.Close() })
	go func() { _ = wire.WriteFrame(b, wire.Frame{Type: wire.TypeRPC, Payload: []byte("{}")}) }()
	_, _, err := Handshake(ctxT(t), a, wire.ClientHello{Proto: wire.ProtoV1})
	if !isCode(err, "remote.protocol") {
		t.Fatalf("Handshake = %v, want remote.protocol", err)
	}
}
