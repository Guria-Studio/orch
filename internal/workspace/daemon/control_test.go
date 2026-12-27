package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F5.3.T4: daemon.shutdown and the version-mismatch mode.

// dialBuild connects to sock as a client of build.
func dialBuild(t *testing.T, sock, build string) *wire.Conn {
	t.Helper()
	nc, err := Dial(ctxT(t), sock, homeToken(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = nc.Close() })
	if err := nc.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, err := wire.ReadServerHello(nc); err != nil {
		t.Fatalf("server HELLO: %v", err)
	}
	if err := wire.WriteHello(nc, wire.ClientHello{Proto: wire.ProtoV1, Build: build, Client: "test"}); err != nil {
		t.Fatalf("client HELLO: %v", err)
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c := wire.NewConn(nc, wire.Client)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func withBuild(build string) func(*Daemon) {
	return func(d *Daemon) { d.opts.Build = build }
}

// shellPID is the pid of the shell attached on st.
func shellPID(t *testing.T, st *wire.Stream) int {
	t.Helper()
	input(t, st, "echo pid:$$:\n")
	m := regexp.MustCompile(`pid:(\d+):`).FindStringSubmatch(readUntil(t, st, regexp.MustCompile(`pid:\d+:`)))
	pid, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func TestAMismatchedClientGetsSessionsListAndIsRefusedTermOpen(t *testing.T) {
	f := startDaemon(t, withBuild("build-new"))
	same := dialBuild(t, f.sock, "build-new")
	id := open(t, same) // one live session, which the refusal counts

	old := dialBuild(t, f.sock, "build-old")
	got := listSessions(t, old)
	if len(got) != 1 || got[0].ID != id {
		t.Fatalf("sessions.list for a mismatched client = %+v, want session %s", got, id)
	}

	err := old.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Home: true, Cols: 80, Rows: 24}, nil)
	code, params := workspace.CodeOf(err)
	if code != "remote.version_mismatch" {
		t.Fatalf("term.open from a mismatched client = %v, want remote.version_mismatch", err)
	}
	if params["from"] != "build-new" || params["to"] != "build-old" || params["sessions"] != "1" {
		t.Errorf("params = %v, want from build-new, to build-old, sessions 1", params)
	}
	// Nothing outside the frozen set gets through: host.info neither, and the
	// refused open left no session.
	if err := old.Call(ctxT(t), wire.MethodHostInfo, nil, nil); !isCode(err, "remote.version_mismatch") {
		t.Errorf("host.info from a mismatched client = %v", err)
	}
	if err := old.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: id}, nil); !isCode(err, "remote.version_mismatch") {
		t.Errorf("sessions.end from a mismatched client = %v", err)
	}
	for _, m := range []string{wire.MethodFilesTrash, wire.MethodFilesTrashed} {
		if err := old.Call(ctxT(t), m, filesRelParams{Root: f.home, Rel: "x"}, nil); !isCode(err, "remote.version_mismatch") {
			t.Errorf("%s from a mismatched client = %v, want remote.version_mismatch", m, err)
		}
	}
	if n := len(f.d.sessions.List()); n != 1 {
		t.Errorf("%d sessions after the refusals, want 1", n)
	}
	// The matching client still has everything.
	if err := same.Call(ctxT(t), wire.MethodHostInfo, nil, nil); err != nil {
		t.Errorf("host.info from a matching client: %v", err)
	}
}

func isCode(err error, want string) bool {
	code, _ := workspace.CodeOf(err)
	return code == want
}

func TestAMismatchedClientCanShutTheDaemonDown(t *testing.T) {
	f := startDaemon(t, withBuild("build-new"))
	old := dialBuild(t, f.sock, "build-old")
	if err := old.Call(ctxT(t), wire.MethodDaemonShutdown, shutdownParams{EndSessions: true}, nil); err != nil {
		t.Fatalf("daemon.shutdown from a mismatched client: %v", err)
	}
	_ = old.Close()
	if err := f.shutdown(); err != nil {
		t.Errorf("ServeListener: %v", err)
	}
}

func TestDaemonShutdownWithoutEndSessionsIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	var we *wire.Error
	if err := c.Call(ctxT(t), wire.MethodDaemonShutdown, shutdownParams{}, nil); !errors.As(err, &we) || we.Code != wire.CodeInvalidParams {
		t.Errorf("daemon.shutdown {endSessions: false} = %v, want invalid params", err)
	}
	if f.d.shuttingDown() {
		t.Error("a refused shutdown stopped the daemon")
	}
}

// --- daemon.shutdown {expect} (#819) ---
//
// expect is the sessions the client listed and the person agreed to end. A
// session opened since (from another Mac, between the list and the
// shutdown) is not in it: the daemon refuses, ends nothing, and keeps
// serving. The params are written as JSON here, as a client sends them, so
// a missing expect and expect: [] are told apart on the wire.

// shutdownWith calls daemon.shutdown with params as written.
func shutdownWith(t *testing.T, c *wire.Conn, params string) error {
	t.Helper()
	return c.Call(ctxT(t), wire.MethodDaemonShutdown, json.RawMessage(params), nil)
}

// alive checks that the shell on st still answers.
func alive(t *testing.T, st *wire.Stream) {
	t.Helper()
	input(t, st, "echo alive:$((20+22))\n")
	readUntil(t, st, regexp.MustCompile(`alive:42`))
}

// refusedAsChanged checks that err is the remote.sessions_changed refusal,
// that the daemon is not shutting down and still opens sessions.
func refusedAsChanged(t *testing.T, f fixture, c *wire.Conn, err error) {
	t.Helper()
	if !isCode(err, "remote.sessions_changed") {
		t.Fatalf("daemon.shutdown = %v, want remote.sessions_changed", err)
	}
	if f.d.shuttingDown() {
		t.Error("a refused shutdown stopped the daemon")
	}
	// closing was not set: the daemon still opens sessions.
	open(t, c)
}

func TestDaemonShutdownWhoseExpectMissesALiveSessionIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	shown, _ := openShell(t, c)
	opened, st := openShell(t, c) // opened after the list the client asked about

	err := shutdownWith(t, c, `{"endSessions":true,"expect":["`+shown+`"]}`)

	refusedAsChanged(t, f, c, err)
	alive(t, st)
	if got := listSessions(t, c); len(got) != 3 {
		t.Errorf("sessions after the refusal = %+v, want %s, %s and the one opened since", got, shown, opened)
	}
}

func TestDaemonShutdownWithAnEmptyExpectAndALiveSessionIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	_, st := openShell(t, c)

	err := shutdownWith(t, c, `{"endSessions":true,"expect":[]}`)

	refusedAsChanged(t, f, c, err)
	alive(t, st)
}

// A session that ended between the list and the shutdown is named in expect
// and no longer live: expect is a superset of what is live, and it goes.
func TestDaemonShutdownWhoseExpectNamesAnEndedSessionShutsDown(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	ended := open(t, c)
	live, st := openShell(t, c)
	pid := shellPID(t, st)
	if err := c.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: ended}, nil); err != nil {
		t.Fatalf("sessions.end: %v", err)
	}

	if err := shutdownWith(t, c, `{"endSessions":true,"expect":["`+ended+`","`+live+`"]}`); err != nil {
		t.Fatalf("daemon.shutdown: %v", err)
	}
	if !f.d.shuttingDown() {
		t.Error("the daemon is not shutting down")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("shell %d is still there after daemon.shutdown: %v", pid, err)
	}
}

// A client from before expect sends none (or null): every session ends, as
// daemon.shutdown always did.
func TestDaemonShutdownWithoutExpectEndsEverySession(t *testing.T) {
	for _, params := range []string{`{"endSessions":true}`, `{"endSessions":true,"expect":null}`} {
		t.Run(params, func(t *testing.T) {
			f := startDaemon(t)
			c, _ := dial(t, f.sock)
			_, st := openShell(t, c)
			pid := shellPID(t, st)

			if err := shutdownWith(t, c, params); err != nil {
				t.Fatalf("daemon.shutdown %s: %v", params, err)
			}
			if !f.d.shuttingDown() {
				t.Error("the daemon is not shutting down")
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("shell %d is still there after daemon.shutdown: %v", pid, err)
			}
		})
	}
}

// daemon.shutdown ends two open terminals, frees the lock (a new Serve takes
// it) and the daemon exits on its own; a process started with Setsid outside
// the registry (a detached run) survives it.
func TestDaemonShutdownEndsTerminalsFreesTheLockAndExits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	lg := &logs{}
	d, err := New(Options{Socket: sock, Version: "v0.0.0-test", Build: "b1", Logf: lg.logf})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		served <- d.ServeListener(ctx, ln)
	}()
	// Never needed when the test passes (the daemon exits by itself); on a
	// failure it stops the daemon before the next test starts.
	t.Cleanup(func() { cancel(); <-stopped })

	// A detached run: its own session, not the daemon's child, not listed.
	run := exec.Command("cat")
	run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	runIn, err := run.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	runDone := make(chan error, 1)
	go func() { runDone <- run.Wait() }()
	t.Cleanup(func() { _ = run.Process.Kill() })

	c := dialBuild(t, sock, "b1")
	_, st1 := openShell(t, c)
	_, st2 := openShell(t, c)
	pids := []int{shellPID(t, st1), shellPID(t, st2)}

	if err := c.Call(ctxT(t), wire.MethodDaemonShutdown, shutdownParams{EndSessions: true}, nil); err != nil {
		t.Fatalf("daemon.shutdown: %v", err)
	}
	// It answers once both shells were reaped and unlisted.
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("shell %d is still there after daemon.shutdown: %v", pid, err)
		}
	}
	if l := d.sessions.List(); len(l) != 0 {
		t.Errorf("sessions after daemon.shutdown: %+v", l)
	}

	// The client hangs up on the answer; the daemon exits without its
	// context ending.
	_ = c.Close()
	if err := wait(t, served, "ServeListener to return after daemon.shutdown"); err != nil {
		t.Errorf("ServeListener: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("the context ended: the daemon did not exit by itself")
	}
	if _, err := os.Lstat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket after exit: %v", err)
	}

	// The lock is free: a new Serve takes it and serves.
	serving := make(chan string, 4)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	again := make(chan error, 1)
	go func() {
		again <- Serve(ctx2, Options{Socket: sock, Version: "v0.0.0-test", Logf: func(format string, args ...any) {
			if strings.HasPrefix(format, "serving on") || strings.HasPrefix(format, "not serving") {
				serving <- format
			}
		}})
	}()
	if got := wait(t, serving, "the new Serve to start"); !strings.HasPrefix(got, "serving on") {
		t.Fatalf("the new Serve said %q: the lock was not freed", got)
	}
	cancel2()
	if err := wait(t, again, "the new Serve to return"); err != nil {
		t.Errorf("new Serve: %v", err)
	}

	// The detached run is untouched.
	select {
	case err := <-runDone:
		t.Fatalf("the detached run ended with the daemon: %v", err)
	default:
	}
	if err := syscall.Kill(run.Process.Pid, 0); err != nil {
		t.Fatalf("the detached run is gone: %v", err)
	}
	_ = runIn.Close() // cat ends on EOF
	if err := wait(t, runDone, "the detached run to end"); err != nil {
		t.Errorf("the detached run: %v", err)
	}
}

// stubborn makes the shell on st run a foreground job that ignores SIGHUP,
// SIGINT and SIGTERM, as the shell itself then does: hanging the pty up
// ends neither. It returns once the job runs.
func stubborn(t *testing.T, st *wire.Stream) {
	t.Helper()
	input(t, st, "trap '' HUP INT TERM; echo arm\"\"ed; sleep 60\n")
	readUntil(t, st, regexp.MustCompile(`armed`)) // the echo, not the typed line
}

// A session whose command ignores the hang-up (the homelab report: "session
// … was hung up but its command has not exited") does not keep the daemon
// from shutting down: it is killed, and daemon.shutdown answers.
func TestDaemonShutdownEndsASessionThatIgnoresHangups(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	_, st := openShell(t, c)
	pid := shellPID(t, st)
	stubborn(t, st)

	if err := c.Call(ctxT(t), wire.MethodDaemonShutdown, shutdownParams{EndSessions: true}, nil); err != nil {
		t.Fatalf("daemon.shutdown with a session that ignores hangups: %v", err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("shell %d is still there after daemon.shutdown: %v", pid, err)
	}
}

// A daemon.shutdown that fails leaves the daemon serving as it was: it
// still opens sessions, rather than refusing them for a shutdown that never
// happened.
func TestAFailedShutdownLeavesTheDaemonOpeningSessions(t *testing.T) {
	expired := make(chan time.Time)
	close(expired)
	f := startDaemon(t, func(d *Daemon) {
		d.after = func(dur time.Duration) <-chan time.Time {
			if dur == sessionEndTimeout { // the wait for the hung-up sessions gives up at once
				return expired
			}
			return time.After(dur)
		}
	})
	c, _ := dial(t, f.sock)
	_, st := openShell(t, c)
	stubborn(t, st)

	if err := c.Call(ctxT(t), wire.MethodDaemonShutdown, shutdownParams{EndSessions: true}, nil); err == nil {
		t.Fatal("daemon.shutdown succeeded; the test needs it to fail")
	}
	if f.d.shuttingDown() {
		t.Fatal("a failed daemon.shutdown stopped the daemon")
	}
	open(t, c) // fails the test when the daemon refuses it
}

// The telemetry messages are frozen with the control set: a computer's "no"
// reaches a daemon of any build from 0.43.0 on, and the server's own
// processes of another build hear of it. Their names and shapes never change.
func TestFrozenTelemetry(t *testing.T) {
	for got, want := range map[string]string{
		wire.MethodTelemetryConsent:                             "telemetry.consent",
		wire.MethodTelemetryAnswer:                              "telemetry.answer",
		asJSON(t, wire.Consent{Answer: "no", NoticeVersion: 1}): `{"answer":"no","noticeVersion":1}`,
		asJSON(t, wire.Connected{On: true, Off: true}):          `{"on":true,"off":true}`,
	} {
		if got != want {
			t.Errorf("%s, frozen as %s", got, want)
		}
	}

	f := startDaemon(t, withBuild("build-new"))
	old := dialBuild(t, f.sock, "build-old")
	said := func(answer string) wire.Connected {
		t.Helper()
		if err := old.Call(ctxT(t), wire.MethodTelemetryConsent, wire.Consent{Answer: answer, NoticeVersion: 1}, nil); err != nil {
			t.Fatalf("telemetry.consent %s: %v", answer, err)
		}
		var got wire.Connected
		if err := old.Call(ctxT(t), wire.MethodTelemetryAnswer, nil, &got); err != nil {
			t.Fatalf("telemetry.answer: %v", err)
		}
		return got
	}
	// A yes from another build is not taken: it would end with the connection,
	// and take what was waiting with it.
	if got := said("yes"); got.On || got.Off {
		t.Errorf("after a yes: %+v", got)
	}
	if got := said("no"); !got.Off {
		t.Errorf("after a no: %+v", got)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
