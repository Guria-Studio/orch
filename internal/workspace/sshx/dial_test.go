package sshx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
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

func newPipe(t *testing.T) *PipeDialer {
	t.Helper()
	// The daemons' terminals inherit this process's environment: a temp
	// HOME and /bin/sh keep the user's shell profile out of them.
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "") // macOS sh saves history on hang-up, into the HOME being removed
	p := NewPipeDialer(PipeOptions{Dir: dir, Version: "v0.0.0-test", Logf: t.Logf})
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("PipeDialer.Close: %v", err)
		}
	})
	return p
}

// connect dials target and does the client's half of HELLO, bounded by the
// test's deadline (the daemon writes its HELLO first).
func connect(t *testing.T, p *PipeDialer, target string) (*wire.Conn, wire.ServerHello) {
	t.Helper()
	rwc, err := p.Dial(ctxT(t), target)
	if err != nil {
		t.Fatalf("Dial %s: %v", target, err)
	}
	t.Cleanup(func() { _ = rwc.Close() }) // net.Pipe's Close never fails
	nc, ok := rwc.(net.Conn)
	if !ok {
		t.Fatalf("the pipe dialer returned a %T, want a net.Conn", rwc)
	}
	if err := nc.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	sh, err := wire.ReadServerHello(nc)
	if err != nil {
		t.Fatalf("server HELLO: %v", err)
	}
	if err := wire.WriteHello(nc, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"}); err != nil {
		t.Fatalf("client HELLO: %v", err)
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c := wire.NewConn(nc, wire.Client)
	t.Cleanup(func() { _ = c.Close() })
	return c, sh
}

func openTerm(t *testing.T, c *wire.Conn) string {
	t.Helper()
	var opened struct {
		ID string `json:"id"`
	}
	if err := c.Call(ctxT(t), wire.MethodTermOpen, map[string]any{"dir": "", "home": true, "cols": 80, "rows": 24}, &opened); err != nil {
		t.Fatalf("term.open: %v", err)
	}
	return opened.ID
}

func attachErr(t *testing.T, c *wire.Conn, id string) error {
	t.Helper()
	return c.Call(ctxT(t), wire.MethodTermAttach, map[string]any{"id": id, "from": 0}, &json.RawMessage{})
}

func TestTwoPipeDialsReachTwoIndependentDaemons(t *testing.T) {
	p := newPipe(t)
	a, ha := connect(t, p, "alpha")
	b, hb := connect(t, p, "beta")

	homeA, okA := p.Home("alpha")
	homeB, okB := p.Home("beta")
	if !okA || !okB || homeA == homeB {
		t.Fatalf("homes = %q (%v), %q (%v), want two different ones", homeA, okA, homeB, okB)
	}
	if ha.Home != homeA || hb.Home != homeB {
		t.Errorf("HELLO homes = %q, %q, want %q, %q", ha.Home, hb.Home, homeA, homeB)
	}
	if ha.PID != hb.PID || ha.Started == "" {
		// One process serves both, so the pid is the same; each daemon has
		// its own home, its own sessions and its own HELLO.
		t.Errorf("HELLOs = %+v, %+v", ha, hb)
	}
	for _, h := range []string{homeA, homeB} {
		if filepath.Dir(h) != p.opts.Dir {
			t.Errorf("home %s is not under the dialer's directory %s", h, p.opts.Dir)
		}
	}

	// A session opened on alpha's daemon is unknown to beta's.
	id := openTerm(t, a)
	var we *wire.Error
	if err := attachErr(t, b, id); !errors.As(err, &we) || we.Code != wire.CodeInvalidParams {
		t.Errorf("beta attaching alpha's session %s = %v, want a no-session error", id, err)
	}
	if err := attachErr(t, a, id); err != nil {
		t.Errorf("alpha attaching its own session: %v", err)
	}
}

func TestRedialingATargetReachesTheSameDaemon(t *testing.T) {
	p := newPipe(t)
	first, h1 := connect(t, p, "box")
	id := openTerm(t, first)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, h2 := connect(t, p, "box")
	if h1.Home != h2.Home || h1.Started != h2.Started {
		t.Errorf("HELLOs = %+v, %+v, want the same daemon", h1, h2)
	}
	if err := attachErr(t, second, id); err != nil {
		t.Errorf("the session opened before the redial: %v", err)
	}
}

func TestDialHonoursItsContext(t *testing.T) {
	p := newPipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if rwc, err := p.Dial(ctx, "box"); !errors.Is(err, context.Canceled) {
		if rwc != nil {
			_ = rwc.Close()
		}
		t.Fatalf("Dial with a cancelled context = %v, want context.Canceled", err)
	}
	if _, ok := p.Home("box"); ok {
		t.Error("a refused dial started a daemon")
	}
}

func TestCloseEndsTheDaemonsAndRefusesDials(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "") // macOS sh saves history on hang-up, into the HOME being removed
	p := NewPipeDialer(PipeOptions{Dir: dir, Logf: t.Logf})
	c, _ := connect(t, p, "box")
	id := openTerm(t, c)
	if err := attachErr(t, c, id); err != nil {
		t.Fatal(err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Close ended the daemon's side of the connection; the client's reader
	// sees it go.
	select {
	case <-c.Done():
	case <-ctxT(t).Done():
		t.Fatal("the client's connection is still open after Close")
	}
	if code, _ := workspace.CodeOf(c.Call(ctxT(t), wire.MethodHostInfo, nil, nil)); code != "remote.offline" {
		t.Errorf("a call after Close: code %q, want remote.offline", code)
	}
	if rwc, err := p.Dial(ctxT(t), "box"); err == nil {
		_ = rwc.Close()
		t.Error("Dial after Close succeeded")
	}
	if err := p.Close(); err != nil {
		t.Errorf("a second Close = %v, want nil", err)
	}
}

// The Dialer interface is what F5.5's ssh and exec dialers implement too.
var _ Dialer = (*PipeDialer)(nil)

// A pipe dial is a plain byte stream: closing it is the client hanging up.
func TestClosingTheDialedStreamEndsOnlyThatConnection(t *testing.T) {
	p := newPipe(t)
	rwc, err := p.Dial(ctxT(t), "box")
	if err != nil {
		t.Fatal(err)
	}
	if err := rwc.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := rwc.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("read after close = %v", err)
	}
	c, _ := connect(t, p, "box") // the daemon still serves new dials
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, nil); err != nil {
		t.Errorf("host.info on a new dial: %v", err)
	}
}
