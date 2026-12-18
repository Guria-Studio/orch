package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// shortSocket is a socket path under os.MkdirTemp: a unix socket path has at
// most 104 bytes on macOS, and t.TempDir's are often longer. The directory
// is 0700 and this user's, as daemon.Listen wants it.
func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "orchws")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "ws.sock")
}

// startDaemon serves a daemon on socket until the test ends, and checks it
// then drained without an error. It returns the file its clients' token is
// in.
func startDaemon(t *testing.T, socket string) string {
	t.Helper()
	home := t.TempDir()
	d, err := daemon.New(daemon.Options{Socket: socket, Home: home, Version: "test",
		Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := daemon.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.ServeListener(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the daemon's drain: %v", err)
		}
	})
	return daemon.TokenPath(home)
}

// firstWrite is an io.Writer that closes got on its first Write.
type firstWrite struct {
	once sync.Once
	got  chan struct{}
}

func (w *firstWrite) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.got) })
	return len(p), nil
}

func TestWorkspaceAttachEndsOnASignalAndTheDaemonGoesOn(t *testing.T) {
	socket := shortSocket(t)
	tokenFile := startDaemon(t, socket)

	// stdin stays open, as the ssh session's does: only the signal (ctx)
	// ends the bridge.
	in, inW := io.Pipe()
	t.Cleanup(func() { _ = inW.Close() }) // lets the copy Attach left behind end
	out := &firstWrite{got: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- attachWorkspace(ctx, socket, tokenFile, in, out) }()

	<-out.got // the daemon's HELLO came through: the bridge is up
	cancel()
	err := <-ended
	if err == nil || !strings.Contains(err.Error(), "stopped by a signal") {
		t.Fatalf("attach after the signal: %v, want it stopped by a signal", err)
	}

	// The daemon is still there for the next attach.
	nc, err := daemon.Dial(context.Background(), socket, tokenFile)
	if err != nil {
		t.Fatalf("the daemon is gone after attach was stopped: %v", err)
	}
	t.Cleanup(func() { _ = nc.Close() })
	if err := nc.SetDeadline(time.Now().Add(time.Minute)); err != nil { // a hang guard, not a timing assertion
		t.Fatal(err)
	}
	if _, err := wire.ReadServerHello(nc); err != nil {
		t.Fatalf("no HELLO from the daemon after attach was stopped: %v", err)
	}
}

// installedOrch makes home/.orch/bin/<key>/orch, the layout the desktop's
// install leaves (sshx.InstallScript), and returns the binary's path.
func installedOrch(t *testing.T, home, key string) string {
	t.Helper()
	dir := filepath.Join(home, ".orch", "bin", key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "orch")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return exe
}

// serveWith serves a daemon of opts on opts.Socket until the test ends.
func serveWith(t *testing.T, opts daemon.Options) {
	t.Helper()
	d, err := daemon.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := daemon.Listen(opts.Socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.ServeListener(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the daemon's drain: %v", err)
		}
	})
}

// hostInfoAs dials socket, exchanges HELLO as a client of build and calls
// host.info, which a daemon of another build refuses. It returns the
// daemon's HELLO and the call's error.
func hostInfoAs(t *testing.T, socket, tokenFile, build string) (wire.ServerHello, error) {
	t.Helper()
	nc, err := daemon.Dial(context.Background(), socket, tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute) // a hang guard, not a timing assertion
	defer cancel()
	conn, sh, err := remote.Handshake(ctx, nc, wire.ClientHello{Proto: wire.ProtoV1, Orch: "test", Build: build, Client: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }() // the test is done with it
	return sh, conn.Call(ctx, wire.MethodHostInfo, nil, nil)
}

// The daemon `orch workspace serve` runs from the desktop's install,
// ~/.orch/bin/<key>/orch, says <key> in its HELLO, so the desktop that
// installed it (its HELLO carrying the same key) gets every method, not the
// frozen control set and remote.version_mismatch. Before, its build was
// always "": every connect asked to replace it, and the replacement, started
// from the same binary, said "" again.
func TestWorkspaceServeFromAnInstallKnowsItsBuild(t *testing.T) {
	const key = "dev-f306ca9e35ff"
	home := t.TempDir()
	exe := installedOrch(t, home, key)
	socket := shortSocket(t)
	opts := workspaceDaemonOptions(home, socket, "test", exe, func(string, ...any) {})
	if opts.Build != key {
		t.Errorf("Build of a daemon run from %s = %q, want %q", exe, opts.Build, key)
	}
	serveWith(t, opts)

	sh, err := hostInfoAs(t, socket, daemon.TokenPath(home), key)
	if sh.Build != key {
		t.Errorf("the daemon's HELLO says build %q, want %q", sh.Build, key)
	}
	if err != nil {
		t.Errorf("host.info from a client of the daemon's own build: %v", err)
	}

	// A client of another build still gets the frozen set only.
	_, err = hostInfoAs(t, socket, daemon.TokenPath(home), "v9.9.9-0123456789ab")
	if code, _ := workspace.CodeOf(err); code != "remote.version_mismatch" {
		t.Errorf("host.info from a client of another build: %v, want remote.version_mismatch", err)
	}
}

// A serve that is not an install (a dev build, an orch on PATH) does not
// know its build: "", which no desktop matches, so the desktop replaces it
// with the one it installs.
func TestWorkspaceServeOutsideAnInstallHasNoBuild(t *testing.T) {
	home := t.TempDir()
	installedOrch(t, home, "dev-f306ca9e35ff")
	other := filepath.Join(t.TempDir(), "orch")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, exe := range []string{other, ""} {
		if got := workspaceDaemonOptions(home, "ws.sock", "test", exe, nil).Build; got != "" {
			t.Errorf("Build of a daemon run from %q = %q, want \"\"", exe, got)
		}
	}
}

func TestWorkspaceAttachWithNoDaemonNamesTheSocket(t *testing.T) {
	socket := shortSocket(t)
	err := attachWorkspace(context.Background(), socket, daemon.TokenPath(t.TempDir()), strings.NewReader(""), io.Discard)
	if err == nil {
		t.Fatal("attach with no daemon succeeded")
	}
	if want := "orch workspace attach: no orch workspace daemon on " + socket + ": "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error %q, want it to start %q", err, want)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("error %q is more than one line", err)
	}
}
