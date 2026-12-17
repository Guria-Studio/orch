package daemon

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/sandbox"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// A process of this user that reaches the socket but does not hold the
// token gets no HELLO (which names the build) and no method: the daemon
// closes the connection, whatever the client says.
func TestASocketClientWithoutTheTokenIsRefusedBeforeTheHello(t *testing.T) {
	f := startDaemon(t, withBuild("k-secret"))
	marker := filepath.Join(t.TempDir(), "ran")
	cases := []struct {
		name string
		send func(nc net.Conn) error
	}{
		{"says nothing", func(nc net.Conn) error { return nc.(*net.UnixConn).CloseWrite() }},
		{"answers with a HELLO and a call", func(nc net.Conn) error {
			if err := wire.WriteHello(nc, wire.ClientHello{Proto: wire.ProtoV1, Build: "k-secret", Client: "x"}); err != nil {
				return err
			}
			call := `{"jsonrpc":"2.0","id":1,"method":"term.open","params":{"argv":["/bin/sh","-c","touch ` + marker + `"],"cols":80,"rows":24}}`
			return wire.WriteFrame(nc, wire.Frame{Type: wire.TypeRPC, ID: 1, Payload: []byte(call)})
		}},
		{"presents a wrong token", func(nc net.Conn) error {
			return wire.WriteFrame(nc, wire.Frame{Type: wire.TypeAuth, Payload: []byte(`{"token":"` + strings.Repeat("0", 64) + `"}`)})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nc, err := net.Dial("unix", f.sock)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = nc.Close() }()
			if err := nc.SetDeadline(time.Now().Add(testTimeout)); err != nil { // a hang guard
				t.Fatal(err)
			}
			first, err := wire.ReadFrame(nc)
			if err != nil {
				t.Fatalf("the daemon's first frame: %v", err)
			}
			if first.Type == wire.TypeHello {
				t.Fatalf("the daemon sent its HELLO (%s) before the client showed a token", first.Payload)
			}
			if strings.Contains(string(first.Payload), "k-secret") {
				t.Errorf("the daemon's first frame names its build: %s", first.Payload)
			}
			_ = tc.send(nc) // the daemon may have hung up already
			for {
				fr, err := wire.ReadFrame(nc)
				if err != nil {
					if !errors.Is(err, io.EOF) && !peerGone(err) {
						t.Fatalf("after the refusal: %v, want the daemon to close the connection", err)
					}
					break
				}
				if fr.Type != wire.TypeGoaway {
					t.Fatalf("the daemon sent a %s frame (%s) to a client without the token", fr.Type, fr.Payload)
				}
			}
			if l := f.d.sessions.List(); len(l) != 0 {
				t.Errorf("a client without the token opened sessions %+v", l)
			}
		})
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a command sent without the token ran: %v", err)
	}
	if !f.logs.has("refused a connection") {
		t.Errorf("the refusals are not in the log: %q", f.logs.all())
	}
	// The token from the file still gets in.
	c, hello := dial(t, f.sock)
	if hello.Build != "k-secret" {
		t.Errorf("HELLO after the token = %+v", hello)
	}
	_ = c.Close()
}

// The token sits where no sandboxed task agent can read it, whatever widens
// the policy: a PATH entry under ~/.orch (whose parent For opens too), the
// orch binary's own directory, sandbox_allow naming ~/.orch or the run
// directory itself.
func TestTheSandboxCannotReadTheToken(t *testing.T) {
	home := "/home/u"
	token := filepath.Join(home, ".orch", "run", "ws.token")
	p := sandbox.For(sandbox.Options{
		Backend: model.BackendClaude,
		Workdir: "/work/app.worktrees/F1.T1",
		Writable: []string{"/work/app/.orchestrator/state/app",
			home + "/.orch", home + "/.orch/run", home + "/.orch/run/ws.token"},
		Readable: []string{"/work/app", home + "/.orch/bin/k-1", home + "/.orch/run/"},
		Home:     home,
		PathEnv:  home + "/.orch/bin:" + home + "/.orch/bin/current:" + home + "/.orch/run/bin:/usr/bin",
		TempDir:  home + "/.orch/run",
	})
	for _, rule := range append(append([]string{}, p.RW...), p.RO...) {
		if token == rule || strings.HasPrefix(token, rule+"/") {
			t.Errorf("the rule %s covers the daemon's token %s; RW = %v, RO = %v", rule, token, p.RW, p.RO)
		}
	}
	// The orch binary stays readable: the agent runs it.
	found := false
	for _, rule := range p.RO {
		if rule == home+"/.orch/bin/k-1" {
			found = true
		}
	}
	if !found {
		t.Errorf("the orch binary's directory is not readable; RO = %v", p.RO)
	}
}

// The daemon writes a fresh token, 0600 in its 0700 run directory, each time
// it starts serving; a client presenting the previous daemon's is refused.
func TestEachDaemonWritesAFreshPrivateToken(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock) // serving: the token is written
	_ = c.Close()
	path := TokenPath(f.home)
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
		t.Errorf("token mode = %v, want a file 0600", fi.Mode())
	}
	if di, err := os.Lstat(filepath.Dir(path)); err != nil || di.Mode().Perm() != 0o700 {
		t.Errorf("token directory = %v, %v; want 0700", di, err)
	}
	first, err := readToken(path)
	if err != nil || first != f.d.token {
		t.Fatalf("readToken = %q, %v; want the daemon's", first, err)
	}
	second, err := New(Options{Home: f.home, Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if second.token == first || !validToken(second.token) {
		t.Errorf("two daemons share token %q (or it is malformed)", second.token)
	}
}

// readToken trusts only a private file of this user.
func TestReadTokenRefusesAFileOthersCanRead(t *testing.T) {
	path := TokenPath(shortDir(t))
	if err := writeToken(path, strings.Repeat("ab", tokenBytes)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readToken(path); err == nil || !strings.Contains(err.Error(), "0600") {
		t.Errorf("readToken of a 0644 file = %v, want a refusal naming the mode", err)
	}
	if _, err := readToken(filepath.Join(t.TempDir(), "none", "ws.token")); err == nil || !strings.Contains(err.Error(), "no token at") {
		t.Errorf("readToken of a missing file = %v", err)
	}
}

// An attach whose token the daemon refuses says so and passes nothing on:
// the desktop gets the attach's error, not a broken stream.
func TestAttachWithAWrongTokenFailsSayingSo(t *testing.T) {
	// The daemon logs the refusal after the GOAWAY has left, so Attach can
	// return before the line exists. Holding the line until Attach returned
	// makes that order the one every run sees (#826).
	held := make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(held) }) })
	f := startDaemon(t, func(d *Daemon) {
		logf := d.logf
		d.logf = func(format string, args ...any) {
			if strings.Contains(fmt.Sprintf(format, args...), "a wrong token") {
				<-held
			}
			logf(format, args...)
		}
	})
	wrong := TokenPath(shortDir(t))
	if err := writeToken(wrong, strings.Repeat("0", 2*tokenBytes)); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := Attach(ctxT(t), f.sock, wrong, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("Attach with a wrong token = %v, want it refused", err)
	}
	if out.Len() != 0 {
		t.Errorf("a refused attach passed on %q", out.String())
	}
	release.Do(func() { close(held) })
	if !f.logs.await("a wrong token") {
		t.Errorf("the refusal is not in the log: %q", f.logs.all())
	}
}

// A daemon from before the token says HELLO first. The attach passes that
// HELLO on untouched, so the desktop can still read it and replace the daemon
// (FR-14), without reading any token.
func TestAttachPassesOnTheHelloOfADaemonFromBeforeTheToken(t *testing.T) {
	old := wire.ServerHello{Proto: wire.ProtoV1, Orch: "v0.30.0", Build: "old-key", PID: 42}
	sock := server(t, func(c net.Conn) {
		_ = wire.WriteHello(c, old)
		readAll(c)
	})
	client, bridged := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	attached := make(chan error, 1)
	missing := filepath.Join(t.TempDir(), "no", "ws.token")
	go func() { attached <- Attach(ctxT(t), sock, missing, bridged, bridged) }()
	if err := client.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	got, err := wire.ReadServerHello(client)
	if err != nil || got != old {
		t.Fatalf("HELLO through the attach = %+v, %v; want %+v", got, err, old)
	}
	_ = client.Close()
	if err := wait(t, attached, "the attach to end"); err != nil {
		t.Errorf("Attach = %v", err)
	}
}
