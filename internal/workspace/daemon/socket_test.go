package daemon

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// longHome is a home whose ~/.orch/run/ws.sock is past 100 bytes.
func longHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(shortDir(t), strings.Repeat("h", 60), strings.Repeat("o", 40))
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if n := len(filepath.Join(home, ".orch", "run", "ws.sock")); n <= 100 {
		t.Fatalf("the long home's socket path is %d bytes, want more than 100", n)
	}
	return home
}

func fallbackDir(base string) string {
	return filepath.Join(base, "orch-"+strconv.Itoa(os.Getuid()))
}

func TestSocketPathFallsBackToTmpPast100Bytes(t *testing.T) {
	home := longHome(t)
	want := filepath.Join("/tmp", "orch-"+strconv.Itoa(os.Getuid()), "ws.sock")
	if got := SocketPath(home); got != want {
		t.Errorf("SocketPath(long home) = %q, want %q", got, want)
	}
	short := filepath.Join("/home", "me")
	if got, want := SocketPath(short), filepath.Join(short, ".orch", "run", "ws.sock"); got != want {
		t.Errorf("SocketPath(%q) = %q, want %q", short, got, want)
	}
	// Exactly 100 bytes stays at home; 101 falls back.
	at100 := "/" + strings.Repeat("x", 100-1-len("/.orch/run/ws.sock"))
	if got := socketPath(at100, "/tmp", 7); !strings.HasPrefix(got, at100) || len(got) != 100 {
		t.Errorf("socketPath at 100 bytes = %q (%d), want it under home", got, len(got))
	}
	if got := socketPath(at100+"y", "/tmp", 7); got != "/tmp/orch-7/ws.sock" {
		t.Errorf("socketPath at 101 bytes = %q, want /tmp/orch-7/ws.sock", got)
	}
}

func TestServeOnALongHomeListensInTheFallbackDirectory(t *testing.T) {
	base := privateFallback(t)
	home := longHome(t)
	t.Setenv("SHELL", "/bin/sh")
	sock := filepath.Join(fallbackDir(base), "ws.sock")
	if got := SocketPath(home); got != sock {
		t.Fatalf("SocketPath = %q, want %q", got, sock)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	listening := make(chan struct{})
	logf := func(format string, _ ...any) {
		if format == "serving on %s" {
			close(listening)
		}
	}
	go func() { served <- Serve(ctx, Options{Home: home, Logf: logf}) }()
	wait(t, listening, "Serve to listen")

	di, err := os.Lstat(fallbackDir(base))
	if err != nil {
		t.Fatal(err)
	}
	if !di.IsDir() || di.Mode().Perm() != 0o700 {
		t.Errorf("fallback directory mode = %v, want a directory 0700", di.Mode())
	}
	fi, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Type() != os.ModeSocket || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode = %v, want a socket 0600", fi.Mode())
	}
	// Only the token stays at home, never beside the socket in /tmp, which
	// a sandboxed agent can read and write (auth.go).
	if _, err := os.Lstat(filepath.Join(home, ".orch", "run", "ws.sock")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the long home got a socket anyway: %v", err)
	}
	if ti, err := os.Lstat(TokenPath(home)); err != nil || ti.Mode().Perm() != 0o600 {
		t.Errorf("the token at home: %v, %v; want a file 0600", ti, err)
	}
	if _, err := os.Lstat(filepath.Join(fallbackDir(base), "ws.token")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a token beside the fallback socket: %v", err)
	}
	c, hello := dialWith(t, sock, TokenPath(home))
	if hello.Home != home {
		t.Errorf("HELLO home = %q, want %q", hello.Home, home)
	}
	_ = c.Close()
	cancel()
	if err := wait(t, served, "Serve to return"); err != nil {
		t.Errorf("Serve = %v", err)
	}
}

func TestFallbackRefusesAPlantedSymlink(t *testing.T) {
	base := privateFallback(t)
	home := longHome(t)
	target := filepath.Join(shortDir(t), "elsewhere")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, fallbackDir(base)); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(SocketPath(home))
	if err == nil {
		_ = ln.Close()
		t.Fatal("Listen through a planted link succeeded, want it refused")
	}
	if errors.Is(err, ErrRunning) {
		t.Fatalf("Listen = %v, want a refusal, not ErrRunning", err)
	}
	entries, rerr := os.ReadDir(target)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(entries) != 0 {
		t.Errorf("the link was followed: the target holds %v", entries)
	}
	// Serve fails too: a refused directory is not "another daemon runs".
	if err := Serve(context.Background(), Options{Home: home, Logf: func(string, ...any) {}}); err == nil {
		t.Error("Serve through a planted link = nil, want an error")
	}
}

func TestFallbackRefusesADirectoryWithMode0755(t *testing.T) {
	base := privateFallback(t)
	home := longHome(t)
	dir := fallbackDir(base)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(SocketPath(home))
	if err == nil {
		_ = ln.Close()
		t.Fatal("Listen in a 0755 directory succeeded, want it refused")
	}
	if !strings.Contains(err.Error(), "0700") {
		t.Errorf("Listen = %v, want it to name the mode", err)
	}
	di, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o755 {
		t.Errorf("the refused directory was chmodded to %v", di.Mode().Perm())
	}
	if _, err := os.Lstat(filepath.Join(dir, "ws.sock")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a socket was bound in the refused directory: %v", err)
	}
}

// fakePeer makes every accepted connection look like uid's, or fail with err.
func fakePeer(t *testing.T, uid int, err error) {
	t.Helper()
	old := peerUID
	peerUID = func(net.Conn) (int, error) { return uid, err }
	t.Cleanup(func() { peerUID = old })
}

// closedBeforeHello dials sock and reports whether the daemon closed the
// connection without writing a byte (no HELLO).
func closedBeforeHello(t *testing.T, sock string) {
	t.Helper()
	nc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nc.Close() }()
	if err := nc.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(nc)
	if err != nil {
		t.Fatalf("read = %v, want the daemon to close the connection", err)
	}
	if len(b) != 0 {
		t.Errorf("the daemon wrote %d bytes (%q) to a refused peer, want none", len(b), b)
	}
}

func TestAConnectionFromAnotherUIDIsClosedBeforeHello(t *testing.T) {
	fakePeer(t, os.Getuid()+1, nil)
	f := startDaemon(t)
	closedBeforeHello(t, f.sock)
	if !f.logs.has("refused a connection") || !f.logs.has("uid "+strconv.Itoa(os.Getuid()+1)) {
		t.Errorf("the refusal is not in the log: %q", f.logs.all())
	}
}

func TestAConnectionWhoseUIDCannotBeReadIsClosed(t *testing.T) {
	fakePeer(t, -1, errors.New("no credentials"))
	f := startDaemon(t)
	closedBeforeHello(t, f.sock)
	if !f.logs.has("no credentials") {
		t.Errorf("the refusal is not in the log: %q", f.logs.all())
	}
}

func TestARefusedPeerDoesNotStopTheNextOne(t *testing.T) {
	refuse := true
	old := peerUID
	peerUID = func(nc net.Conn) (int, error) {
		if refuse {
			refuse = false // accepts run one at a time: no race on it
			return os.Getuid() + 1, nil
		}
		return old(nc)
	}
	t.Cleanup(func() { peerUID = old })
	f := startDaemon(t)
	closedBeforeHello(t, f.sock)
	c, _ := dial(t, f.sock)
	_ = c.Close()
}

func TestSocketPeerUIDIsThisUser(t *testing.T) {
	sock := filepath.Join(shortDir(t), "p.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			close(accepted)
			return
		}
		accepted <- c
	}()
	client, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	server := wait(t, accepted, "the accept")
	if server == nil {
		t.Fatal("accept failed")
	}
	defer func() { _ = server.Close() }()
	uid, err := socketPeerUID(server)
	if err != nil || uid != os.Getuid() {
		t.Errorf("socketPeerUID = %d, %v, want %d", uid, err, os.Getuid())
	}
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	if _, err := socketPeerUID(a); err == nil {
		t.Error("socketPeerUID on a pipe = nil error, want one: it is not a unix socket")
	}
}
