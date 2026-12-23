package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/testenv"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// attachChildEnv, set to 1, makes the test binary run AttachOrStart on its
// stdio for $HOME instead of the tests: the attach process a test kills.
const attachChildEnv = "ORCH_DAEMON_TEST_ATTACH"

// idleChildEnv, set to 1, makes the test binary wait a minute and exit: a
// process that runs from a given file for as long as a test needs.
const idleChildEnv = "ORCH_DAEMON_TEST_IDLE"

// TestMain is the test binary re-exec pattern: StartServe runs the running
// binary (this test binary here) as `orch workspace serve`, so with those
// args it serves a daemon for $HOME as orch would, and with attachChildEnv
// it is an `orch workspace attach --stdio`.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "workspace" && os.Args[2] == "serve" {
		os.Exit(childServe())
	}
	if os.Getenv(attachChildEnv) == "1" {
		os.Exit(childAttach())
	}
	if os.Getenv(idleChildEnv) == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(testenv.Run(m)) // no terminal or chat finds a CLI installed here (#826)
}

func childServe() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	lg := log.New(os.Stderr, "orch workspace: ", log.LstdFlags)
	if err := Serve(ctx, Options{Version: "v0.0.0-test", Logf: lg.Printf}); err != nil {
		lg.Print(err)
		return 1
	}
	return 0
}

func childAttach() int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := AttachOrStart(context.Background(), SocketPath(home), TokenPath(home), StartServe(home), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// stopDaemonAt ends, at cleanup, the detached daemon pid (from its HELLO) and
// waits until it is gone, so the test's home is not removed under it. A
// daemon this process started is its child and is reaped; one an attach
// child started belongs to init once that child is gone, and is watched
// until it no longer exists.
func stopDaemonAt(t *testing.T, pid int) {
	t.Helper()
	t.Cleanup(func() {
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			if !errors.Is(err, syscall.ESRCH) {
				t.Errorf("stop the daemon %d: %v", pid, err)
			}
			return
		}
		var ws syscall.WaitStatus
		if _, err := syscall.Wait4(pid, &ws, 0, nil); err == nil || !errors.Is(err, syscall.ECHILD) {
			return
		}
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		deadline := ctxT(t)
		for syscall.Kill(pid, 0) == nil {
			select {
			case <-tick.C:
			case <-deadline.Done():
				t.Errorf("the daemon %d did not exit after SIGTERM", pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
				return
			}
		}
	})
}

func TestAttachWithNoDaemonStartsOneAndBridgesAHello(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home) // the daemon started inherits it
	sock := SocketPath(home)
	if sock != filepath.Join(home, ".orch", "run", "ws.sock") {
		t.Fatalf("SocketPath(%q) = %q: the home should be short enough", home, sock)
	}
	if _, err := os.Lstat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a socket before the attach: %v", err)
	}

	client, bridged := net.Pipe()
	attached := make(chan error, 1)
	go func() { attached <- AttachOrStart(ctxT(t), sock, TokenPath(home), StartServe(home), bridged, bridged) }()

	c, hello := handshake(t, client)
	stopDaemonAt(t, hello.PID)
	if hello.Home != home {
		t.Errorf("HELLO home %q, want %q", hello.Home, home)
	}
	if hello.PID == os.Getpid() || hello.PID <= 0 {
		t.Errorf("HELLO pid %d: not a daemon of its own (this test is %d)", hello.PID, os.Getpid())
	}
	var info workspace.HostInfo
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, &info); err != nil || info.Home != home {
		t.Fatalf("host.info through the attach = %+v, %v", info, err)
	}

	// Detached: stdout and stderr went to the log, which says it served.
	b, err := os.ReadFile(LogPath(home))
	if err != nil {
		t.Fatalf("the daemon's log: %v", err)
	}
	if !bytes.Contains(b, []byte("serving on "+sock)) {
		t.Errorf("the log does not say the daemon served on %s:\n%s", sock, b)
	}

	_ = c.Close()
	if err := wait(t, attached, "the attach to return after the client closed"); err != nil {
		t.Errorf("AttachOrStart = %v, want nil once the client closed", err)
	}
}

func TestKillingTheAttachLeavesTheDaemonServing(t *testing.T) {
	home := shortDir(t)
	sock := SocketPath(home)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The attach runs as a process of its own in its own process group, as
	// ssh runs it; killing the whole group is the session dropping.
	cmd := exec.Command(exe, "-test.run=^$") // #nosec G204 -- this test binary, fixed args
	cmd.Env = append(os.Environ(), "HOME="+home, attachChildEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr syncBuf
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // a test that failed early
		_ = stdin.Close()
	})

	type helloOrErr struct {
		h   wire.ServerHello
		err error
	}
	got := make(chan helloOrErr, 1)
	go func() {
		h, err := wire.ReadServerHello(stdout)
		got <- helloOrErr{h, err}
	}()
	r := wait(t, got, "the daemon's HELLO through the attach process")
	if r.err != nil {
		t.Fatalf("HELLO through the attach: %v; its stderr:\n%s", r.err, stderr.String())
	}
	stopDaemonAt(t, r.h.PID)
	if r.h.PID == cmd.Process.Pid {
		t.Fatalf("the daemon is the attach process itself (%d)", r.h.PID)
	}

	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the attach's process group: %v", err)
	}
	go func() { waited <- cmd.Wait() }()
	if err := wait(t, waited, "the killed attach to exit"); err == nil {
		t.Fatal("the attach exited 0 after SIGKILL")
	}

	// The daemon, in a session of its own, still serves: a new connection
	// gets a HELLO from the same process.
	_, again := dialWith(t, sock, TokenPath(home))
	if again.PID != r.h.PID {
		t.Errorf("after the attach was killed the HELLO says pid %d, want the same daemon %d", again.PID, r.h.PID)
	}
}

// deadlineCtx is a context whose deadline passes when the test says so.
type deadlineCtx struct {
	context.Context
	done chan struct{}
	once sync.Once
}

func newDeadlineCtx() *deadlineCtx {
	return &deadlineCtx{Context: context.Background(), done: make(chan struct{})}
}

func (c *deadlineCtx) Done() <-chan struct{} { return c.done }

func (c *deadlineCtx) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (c *deadlineCtx) expire() { c.once.Do(func() { close(c.done) }) }

func TestADaemonThatNeverComesUpFailsAtTheDeadlineWithTimeout(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock") // nothing will listen
	ctx := newDeadlineCtx()
	starts := 0
	start := func() error { starts++; return nil }
	ticks := make(chan time.Time)
	asked := make(chan struct{}, 16)
	tick := func() <-chan time.Time { asked <- struct{}{}; return ticks }

	res := make(chan error, 1)
	go func() {
		c, err := connectStarting(ctx, sock, start, tick)
		if c != nil {
			_ = c.Close()
		}
		res <- err
	}()
	// Three retries, each refused, each waiting on the injected clock.
	for i := 0; i < 3; i++ {
		wait(t, asked, "a retry to wait on the clock")
		ticks <- time.Time{}
	}
	wait(t, asked, "the fourth wait on the clock")
	ctx.expire()

	err := wait(t, res, "connectStarting to give up at the deadline")
	if code, _ := workspace.CodeOf(err); code != "remote.timeout" {
		t.Fatalf("err = %v (code %q), want remote.timeout", err, code)
	}
	if !strings.Contains(err.Error(), sock) {
		t.Errorf("the timeout does not name the socket: %v", err)
	}
	if starts != 1 {
		t.Errorf("start ran %d times, want once", starts)
	}
}

func TestACancelledWaitIsNotATimeout(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	ctx, cancel := context.WithCancel(context.Background())
	asked := make(chan struct{}, 1)
	res := make(chan error, 1)
	go func() {
		_, err := connectStarting(ctx, sock, func() error { return nil },
			func() <-chan time.Time { asked <- struct{}{}; return nil })
		res <- err
	}()
	wait(t, asked, "the wait on the clock")
	cancel()
	err := wait(t, res, "connectStarting to stop")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if code, _ := workspace.CodeOf(err); code != "" {
		t.Errorf("a cancelled wait carries code %q", code)
	}
}

func TestAStartThatFailsIsNotRetried(t *testing.T) {
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	boom := errors.New("no such binary")
	_, err := connectStarting(ctxT(t), sock, func() error { return boom },
		func() <-chan time.Time { t.Error("waited after a failed start"); return nil })
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), sock) {
		t.Errorf("err = %v, want the start's error naming the socket", err)
	}
}

// syncBuf is a bytes.Buffer a child's stderr copy and the test may share.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
