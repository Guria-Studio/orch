package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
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

// workspaceConn is a client of the daemon `orch workspace serve` runs for
// home, and stop, which ends that daemon.
func workspaceConn(t *testing.T, home string) (c *wire.Conn, stop func()) {
	t.Helper()
	d, err := daemon.New(workspaceDaemonOptions(home, "", "test", "", t.Logf))
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute) // a hang guard, not a timing assertion
	served := make(chan struct{})
	go func() { defer close(served); _ = d.ServeConn(ctx, server) }() // the test closes the pipe: it ends with an error
	c, _, err = remote.Handshake(ctx, client, wire.ClientHello{Proto: wire.ProtoV1, Orch: "test", Client: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	return c, sync.OnceFunc(func() {
		_ = c.Close()
		cancel()
		<-served
		if err := d.Close(); err != nil {
			t.Errorf("daemon Close: %v", err)
		}
	})
}

// portfolioRows is /api/portfolio through orch.http: the projects' ids and,
// by folder, why one is unavailable. Each project's own route answers too.
func portfolioRows(t *testing.T, c *wire.Conn) (ids []string, unavailable map[string]string) {
	t.Helper()
	get := func(path string, into any) {
		t.Helper()
		var resp workspace.HTTPResponse
		if err := c.Call(t.Context(), wire.MethodOrchHTTP, workspace.HTTPRequest{Method: http.MethodGet, Path: path}, &resp); err != nil {
			t.Fatalf("orch.http %s: %v", path, err)
		}
		if resp.Status != http.StatusOK {
			t.Fatalf("orch.http %s = %d %s", path, resp.Status, resp.Body)
		}
		if err := json.Unmarshal(resp.Body, into); err != nil {
			t.Fatalf("orch.http %s: %v: %s", path, err, resp.Body)
		}
	}
	var pf struct {
		Projects []struct {
			ID string `json:"project_id"`
		} `json:"projects"`
		Unavailable []struct{ Root, Reason string }
	}
	get("/api/portfolio", &pf)
	for _, p := range pf.Projects {
		var tasks struct {
			ID string `json:"project_id"`
		}
		if get("/p/"+url.PathEscape(p.ID)+"/api/tasks", &tasks); tasks.ID != p.ID {
			t.Errorf("the tasks of %q are of %q", p.ID, tasks.ID)
		}
		ids = append(ids, p.ID)
	}
	unavailable = map[string]string{}
	for _, u := range pf.Unavailable {
		unavailable[u.Root] = u.Reason
	}
	return ids, unavailable
}

// The registry is written before the portfolio is opened and read by every
// later start, so a folder that panicked there stayed: one Mac adding "mi app"
// kept the daemon from starting again for every Mac of the server.
func TestAFolderAddedOnAServerNeverStopsItsDaemon(t *testing.T) {
	home, code := t.TempDir(), t.TempDir()
	folder := func(name string) string { return filepath.Join(code, name) }
	for _, name := range []string{"demo", "mi app", "{x}", "a[b"} {
		scaffoldProject(t, folder(name), "spec_root: specs\n")
	}
	scaffoldProject(t, folder("broken"), "spec_root: [\n")

	// What the first Mac left: a folder whose config does not load and one
	// that is gone, beside a good one.
	registry := filepath.Join(home, ".orch", "workspace", "folders.json")
	if err := os.MkdirAll(filepath.Dir(registry), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{"clients": map[string][]string{
		"mac-a": {folder("demo"), folder("broken"), folder("gone")}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, b, 0o600); err != nil {
		t.Fatal(err)
	}

	check := func(c *wire.Conn, want ...string) {
		t.Helper()
		ids, unavailable := portfolioRows(t, c)
		if !slices.Equal(ids, want) {
			t.Errorf("projects = %q, want %q", ids, want)
		}
		if why := unavailable[folder("broken")]; len(unavailable) != 1 || !strings.Contains(why, "config load failed") {
			t.Errorf("unavailable = %q, want broken alone, and why", unavailable)
		}
	}
	c, stop := workspaceConn(t, home)
	defer func() { stop() }()
	check(c, "demo")

	// A second Mac adds more, one at a time: each did its own harm (two panics
	// in the routes, and a glob that does not parse). After each, the daemon
	// starts again over the same registry.
	want, added := []string{"demo"}, []string{}
	for _, name := range []string{"mi app", "{x}", "a[b"} {
		added, want = append(added, folder(name)), append(want, name)
		slices.Sort(want)
		var got struct{ Admitted []string }
		// Not fatal: what stays in the registry matters most at the next start.
		if err := c.Call(t.Context(), wire.MethodFoldersSync, map[string]any{"client": "mac-b", "folders": added}, &got); err != nil {
			t.Errorf("folders.sync with %q: %v", name, err)
		} else if !slices.Equal(got.Admitted, added) {
			t.Errorf("admitted = %q, want %q", got.Admitted, added)
		} else {
			check(c, want...)
		}
		stop()
		c, stop = workspaceConn(t, home)
		check(c, want...)
	}

	// Gone, a[b is no longer a folder's name but a glob that does not parse.
	if err := os.RemoveAll(folder("a[b")); err != nil {
		t.Fatal(err)
	}
	stop()
	c, stop = workspaceConn(t, home)
	check(c, "demo", "mi app", "{x}")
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
