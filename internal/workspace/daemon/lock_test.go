package daemon

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// privateFallback points the /tmp fallback at a fresh short directory, so a
// test never touches the real /tmp/orch-<uid>.
func privateFallback(t *testing.T) string {
	t.Helper()
	base := shortDir(t)
	old := fallbackBase
	fallbackBase = base
	t.Cleanup(func() { fallbackBase = old })
	return base
}

func TestSecondServeOnTheSameHomeReturnsNilWithoutListening(t *testing.T) {
	privateFallback(t)
	home := shortDir(t)
	sock := SocketPath(home)
	if sock != filepath.Join(home, ".orch", "run", "ws.sock") {
		t.Fatalf("SocketPath(%q) = %q, want the path under home", home, sock)
	}
	first, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	before, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}

	lg := &logs{}
	// ctx never ends: a Serve that listened would not return at all.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, Options{Home: home, Logf: lg.logf}) }()
	if err := wait(t, served, "the second Serve to return"); err != nil {
		t.Fatalf("second Serve = %v, want nil (exit 0)", err)
	}
	if lg.has("serving on") {
		t.Errorf("the second Serve says it listened: %q", lg.lines)
	}
	if !lg.has("another daemon is running") {
		t.Errorf("the second Serve does not say why it did not serve: %q", lg.lines)
	}

	after, err := os.Lstat(sock)
	if err != nil {
		t.Fatalf("the first daemon's socket is gone: %v", err)
	}
	if !os.SameFile(before, after) {
		t.Error("the second Serve replaced the first daemon's socket")
	}
	// The first still accepts on it.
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
		t.Fatalf("dial the first daemon: %v", err)
	}
	_ = c.Close()
	if err := wait(t, accepted, "the first daemon to accept"); err != nil {
		t.Errorf("first Accept = %v", err)
	}
}

func TestServeTakesTheLockAndReleasesItOnReturn(t *testing.T) {
	privateFallback(t)
	home := shortDir(t)
	t.Setenv("SHELL", "/bin/sh")
	lg := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	listening := make(chan struct{})
	logf := func(format string, args ...any) {
		lg.logf(format, args...)
		if format == "serving on %s" {
			close(listening)
		}
	}
	go func() { served <- Serve(ctx, Options{Home: home, Logf: logf}) }()
	wait(t, listening, "Serve to listen")

	if _, err := Listen(SocketPath(home)); !errors.Is(err, ErrRunning) {
		t.Errorf("Listen while Serve runs = %v, want ErrRunning", err)
	}
	cancel()
	if err := wait(t, served, "Serve to return"); err != nil {
		t.Fatalf("Serve = %v", err)
	}
	ln, err := Listen(SocketPath(home))
	if err != nil {
		t.Fatalf("Listen after Serve returned = %v, want the lock free", err)
	}
	_ = ln.Close()
	if _, err := os.Lstat(filepath.Join(home, ".orch", "run", "ws.lock")); err != nil {
		t.Errorf("the lock file is not at ~/.orch/run/ws.lock: %v", err)
	}
}
