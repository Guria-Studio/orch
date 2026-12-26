package local

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	orchengine "github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// The draining run: this test binary again (runStopHelperEnv set, argv
// "orch run --project-root <root>"), started by a test itself, outside
// RunStart, as tmux or a service would. It takes the project's run lock,
// says "locked", then says "term N" for each SIGTERM it receives, as `orch
// run` drains on the first and kills on the second, and exits when its
// stdin closes. The test reads its lines from a pipe: nothing sleeps.
const runStopHelperEnv = "ORCH_RUNSTOP_TEST_HELPER"

func init() {
	if os.Getenv(runStopHelperEnv) == "1" && len(os.Args) == 4 && os.Args[1] == "run" && os.Args[2] == "--project-root" {
		os.Exit(runStopHelper(os.Args[3]))
	}
}

func runStopHelper(root string) int {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM)
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		fmt.Println("helper:", err)
		return 2
	}
	lock, err := orchengine.AcquireRunLock(paths.StateDir())
	if err != nil {
		fmt.Println("helper:", err)
		return 3
	}
	defer lock.Release()
	eof := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(eof) }()
	fmt.Println("locked")
	for n := 1; ; n++ {
		select {
		case <-sigs:
			fmt.Printf("term %d\n", n)
		case <-eof:
			fmt.Println("eof")
			return 0
		}
	}
}

// outsideRun is a run a test started itself, not through RunStart.
type outsideRun struct {
	cmd   *exec.Cmd
	lines *bufio.Scanner
	stdin io.WriteCloser
}

// startOutside starts this test binary as an `orch run` on f.root, with env
// selecting which helper plays it, and returns once it holds the lock.
func startOutside(t *testing.T, f *runsFixture, env, ready string) *outsideRun {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "run", "--project-root", f.root) // #nosec G204 -- the test binary
	cmd.Args[0] = "orch"
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, runsHelperEnv+"=") && !strings.HasPrefix(kv, runStopHelperEnv+"=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, env+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	r := &outsideRun{cmd: cmd, lines: bufio.NewScanner(out), stdin: stdin}
	r.expect(t, ready)
	return r
}

// expect reads the helper's next line and fails unless it is want.
func (r *outsideRun) expect(t *testing.T, want string) {
	t.Helper()
	for r.lines.Scan() {
		line := r.lines.Text()
		if strings.HasPrefix(line, "helper PATH=") || strings.HasPrefix(line, "helper args=") {
			continue
		}
		if line != want {
			t.Fatalf("helper said %q, want %q", line, want)
		}
		return
	}
	t.Fatalf("helper ended (%v) before saying %q", r.lines.Err(), want)
}

// waitReleased returns once nothing holds f's run lock: a blocking flock,
// granted when the holder exits.
func (f *runsFixture) waitReleased(t *testing.T) {
	t.Helper()
	lf, err := os.Open(filepath.Join(f.stateDir, orchengine.RunLockFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lf.Close() }()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil { // #nosec G115 -- a file descriptor fits in an int
		t.Fatal(err)
	}
	_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN) // #nosec G115 -- as above
}

func wantNotRunning(t *testing.T, st workspace.RunState, err error) {
	t.Helper()
	if code, _ := workspace.CodeOf(err); code != "run.not_running" {
		t.Fatalf("RunStop = %+v, %v; want run.not_running", st, err)
	}
}

func TestRunStopTermsTheRunAndItsLockIsReleased(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	started := f.start(t, o)

	st, err := o.RunStop(context.Background(), f.root, false)
	if err != nil {
		t.Fatalf("RunStop: %v", err)
	}
	if !st.Running || st.PID != started.PID || st.Started == "" || st.Log != started.Log {
		t.Errorf("RunStop = %+v, want running (draining) pid %d with its log %s", st, started.PID, started.Log)
	}
	f.waitReleased(t) // the helper dies of the SIGTERM, and the kernel drops its flock
	if project.RunLockHeld(f.stateDir) {
		t.Error("the run lock is still held after the run was stopped")
	}
	log, err := os.ReadFile(started.Log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "helper released") {
		t.Errorf("the helper ended by being released, not by the signal:\n%s", log)
	}

	_, err = o.RunStop(context.Background(), f.root, false)
	wantNotRunning(t, workspace.RunState{}, err)
}

func TestRunStopNowSignalsAgain(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	run := startOutside(t, f, runStopHelperEnv, "locked")
	// Two SIGTERMs sent close together can merge into one pending signal, so
	// the helper's lines cannot show a third was never sent: count the sends.
	sent := 0
	prev := signalPID
	signalPID = func(pid int, sig syscall.Signal) error {
		if pid == run.cmd.Process.Pid && sig == syscall.SIGTERM {
			sent++
		}
		return prev(pid, sig)
	}
	t.Cleanup(func() { signalPID = prev })

	if _, err := o.RunStop(context.Background(), f.root, false); err != nil {
		t.Fatalf("RunStop: %v", err)
	}
	run.expect(t, "term 1") // draining: it still holds the lock
	if st, err := o.RunStop(context.Background(), f.root, false); err != nil || !st.Running || st.PID != run.cmd.Process.Pid {
		t.Fatalf("a repeated RunStop = %+v, %v; want running pid %d", st, err, run.cmd.Process.Pid)
	}
	if _, err := o.RunStop(context.Background(), f.root, true); err != nil {
		t.Fatalf("RunStop now: %v", err)
	}
	run.expect(t, "term 2")
	if sent != 2 {
		t.Errorf("sent %d SIGTERMs, want 2: a repeated Stop without now sends nothing", sent)
	}

	_ = run.stdin.Close()
	run.expect(t, "eof")
	if err := run.cmd.Wait(); err != nil {
		t.Fatalf("helper: %v", err)
	}
}

func TestRunStopWithoutAHeldLockIsNotRunning(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	st, err := o.RunStop(context.Background(), f.root, false)
	wantNotRunning(t, st, err)

	// A lock file left by a run that ended names a pid; nothing holds it.
	if err := os.MkdirAll(f.stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	body := "pid=" + strconv.Itoa(os.Getppid()) + "\nstarted=" + time.Now().UTC().Format(time.RFC3339) + "\n"
	if err := os.WriteFile(filepath.Join(f.stateDir, orchengine.RunLockFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = o.RunStop(context.Background(), f.root, true)
	wantNotRunning(t, st, err)
}

func TestRunStopLeavesAPidWhoseStartTimeDoesNotMatch(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	run := startOutside(t, f, runsHelperEnv, "helper locked")
	pid := run.cmd.Process.Pid

	// The lock says its holder took it long before this process started:
	// the pid in it was reused.
	lockPath := filepath.Join(f.stateDir, orchengine.RunLockFile)
	if err := os.WriteFile(lockPath, []byte("pid="+strconv.Itoa(pid)+"\nstarted=2001-01-01T00:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := o.RunStop(context.Background(), f.root, true)
	wantNotRunning(t, st, err)

	// Not signalled: it ends only when released, and says so.
	f.releaseOutside(t)
	run.expect(t, "helper released")
	if err := run.cmd.Wait(); err != nil {
		t.Fatalf("helper: %v (it was signalled)", err)
	}
}

func TestRunStopLeavesAPidWhoseRecordedProcStartDoesNotMatch(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	started := f.start(t, o)

	rec, err := ReadRunJSON(f.runsDir())
	if err != nil {
		t.Fatal(err)
	}
	if rec.PID != started.PID || rec.ProcStart == "" {
		t.Fatalf("run.json = %+v, want pid %d with its start time", rec, started.PID)
	}
	rec.ProcStart = "not " + rec.ProcStart
	if err := writeRunJSON(f.runsDir(), rec); err != nil {
		t.Fatal(err)
	}
	st, err := o.RunStop(context.Background(), f.root, true)
	wantNotRunning(t, st, err)

	f.release(t)
	log, err := os.ReadFile(started.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "helper released") {
		t.Errorf("the helper did not end by being released (it was signalled):\n%s", log)
	}
}

func TestRunStopStopsARunStartedOutsideRunStart(t *testing.T) {
	f := newRunsFixture(t)
	o := NewWithStart(f.opts, nil).Orch()
	run := startOutside(t, f, runsHelperEnv, "helper locked")

	st, err := o.RunStop(context.Background(), f.root, false)
	if err != nil {
		t.Fatalf("RunStop: %v", err)
	}
	if !st.Running || st.PID != run.cmd.Process.Pid || st.Log != "" {
		t.Errorf("RunStop = %+v, want running pid %d and no log (run.start did not start it)", st, run.cmd.Process.Pid)
	}
	err = run.cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("helper exited %v, want killed by SIGTERM", err)
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("helper exited %v, want killed by SIGTERM", err)
	}
	if project.RunLockHeld(f.stateDir) {
		t.Error("the run lock is still held after the run was stopped")
	}
}

// releaseOutside lets a runsHelper started outside RunStart end: it opens
// the release FIFO the helper is blocked reading.
func (f *runsFixture) releaseOutside(t *testing.T) {
	t.Helper()
	writeRelease(t, f.root)
}

// RunLockPID is the pid of the run holding a project's lock (what the desktop
// keeps the Mac awake for), and 0 when no run holds it.
func TestRunLockPID(t *testing.T) {
	f := newRunsFixture(t)
	if got := RunLockPID(f.stateDir); got != 0 {
		t.Errorf("no run: RunLockPID = %d, want 0", got)
	}
	run := startOutside(t, f, runStopHelperEnv, "locked")
	if got := RunLockPID(f.stateDir); got != run.cmd.Process.Pid {
		t.Errorf("RunLockPID = %d, want the run's %d", got, run.cmd.Process.Pid)
	}
}
