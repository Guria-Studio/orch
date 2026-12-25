package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRunLockExcludesASecondRun: #344. Two `orch run` on one project raced
// over the same tasks, each adopting the other's writes and re-dispatching
// work already being retried. The second one now stops, naming the first.
func TestRunLockExcludesASecondRun(t *testing.T) {
	dir := t.TempDir()

	first, err := AcquireRunLock(dir)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}

	second, err := AcquireRunLock(dir)
	if second != nil {
		second.Release()
		t.Fatal("a second run took the lock the first one holds")
	}
	var held *RunLockHeldError
	if !errors.As(err, &held) {
		t.Fatalf("second acquire: err = %v, want a *RunLockHeldError", err)
	}
	if held.PID != os.Getpid() {
		t.Errorf("holder pid = %d, want %d", held.PID, os.Getpid())
	}
	msg := err.Error()
	for _, want := range []string{"pid " + strconv.Itoa(os.Getpid()), "kill " + strconv.Itoa(os.Getpid())} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error does not say %q: %s", want, msg)
		}
	}

	first.Release()
	third, err := AcquireRunLock(dir)
	if err != nil || third == nil {
		t.Fatalf("after the first run released it: lock=%v err=%v", third, err)
	}
	third.Release()
}

// A run that died (SIGKILL, a crash) leaves its lock file behind with its pid
// in it, but the kernel released the flock with the process. The next run
// takes it over and writes its own pid.
func TestRunLockTakesOverAStaleLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, RunLockFile)
	if err := os.WriteFile(path, []byte("pid=999999999\nstarted=2026-10-12T09:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	lock, err := AcquireRunLock(dir)
	if err != nil || lock == nil {
		t.Fatalf("acquire over a stale lock: lock=%v err=%v", lock, err)
	}
	defer lock.Release()

	b, err := os.ReadFile(path) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if want := "pid=" + strconv.Itoa(os.Getpid()) + "\n"; !strings.HasPrefix(string(b), want) {
		t.Errorf("lock file = %q, want it to start with %q", b, want)
	}
	if !strings.Contains(string(b), "started=") {
		t.Errorf("lock file = %q, want the start time", b)
	}
}

// Release is safe on nil and twice, like TaskLock's.
func TestRunLockReleaseIsIdempotent(t *testing.T) {
	var nilLock *RunLock
	nilLock.Release()

	lock, err := AcquireRunLock(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lock.Release()
	lock.Release()
}

// A run that ends cleanly empties the file, so the next run's takeover notice
// only ever names a run that died holding the lock.
func TestRunLockReleaseEmptiesTheFile(t *testing.T) {
	dir := t.TempDir()
	lock, err := AcquireRunLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Release()
	b, err := os.ReadFile(filepath.Join(dir, RunLockFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 0 {
		t.Errorf("lock file after Release = %q, want empty", b)
	}
}

// fakeRunLockCalls replaces the flock call and the wait of AcquireRunLock for
// one test, and counts them.
func fakeRunLockCalls(t *testing.T, flock func(try, fd, how int) error, wait func(time.Duration)) (tries *int, waited *time.Duration) {
	t.Helper()
	prevFlock, prevSleep := runLockFlock, runLockSleep
	t.Cleanup(func() { runLockFlock, runLockSleep = prevFlock, prevSleep })

	tries, waited = new(int), new(time.Duration)
	runLockFlock = func(fd, how int) error {
		*tries++
		if *tries > 1000 {
			t.Fatal("the flock is asked for without end")
		}
		return flock(*tries, fd, how)
	}
	runLockSleep = func(d time.Duration) {
		*waited += d
		if wait != nil {
			wait(d)
		}
	}
	return tries, waited
}

// flockedRunLockFile opens dir's lock file on a handle of its own and locks it
// the way another process would.
func flockedRunLockFile(t *testing.T, dir string, how int) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, RunLockFile), os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		t.Fatalf("flock the file from another handle: %v", err)
	}
	return f
}

// A screen that looks at the lock holds it shared for an instant. A run that
// meets one asks again instead of refusing.
func TestRunLockAsksAgainAfterARefusal(t *testing.T) {
	dir := t.TempDir()
	tries, waited := fakeRunLockCalls(t, func(try, fd, how int) error {
		if try <= 2 {
			return syscall.EWOULDBLOCK
		}
		return syscall.Flock(fd, how)
	}, nil)

	lock, err := AcquireRunLock(dir)
	if err != nil || lock == nil {
		t.Fatalf("acquire after two refusals: lock=%v err=%v", lock, err)
	}
	defer lock.Release()

	if *tries != 3 || *waited != 2*runLockRetry {
		t.Errorf("tries=%d waited=%s, want 3 tries and %s", *tries, *waited, 2*runLockRetry)
	}
	b, err := os.ReadFile(filepath.Join(dir, RunLockFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if want := "pid=" + strconv.Itoa(os.Getpid()) + "\n"; !strings.HasPrefix(string(b), want) {
		t.Errorf("lock file = %q, want it to start with %q", b, want)
	}
}

// A run that really holds the lock keeps it, so the wait ends in the same
// refusal as before, naming what the file says when the wait is over.
func TestRunLockRefusesOnceTheWaitIsOver(t *testing.T) {
	dir := t.TempDir()
	holder := flockedRunLockFile(t, dir, syscall.LOCK_EX)

	var waitedSoFar time.Duration
	tries, waited := fakeRunLockCalls(t,
		func(_, fd, how int) error { return syscall.Flock(fd, how) },
		func(d time.Duration) {
			// The holder writes its pid during the last wait.
			if waitedSoFar += d; waitedSoFar < runLockWait {
				return
			}
			if _, err := holder.WriteAt([]byte("pid=4242\nstarted=2026-10-12T09:00:00Z\n"), 0); err != nil {
				t.Fatal(err)
			}
		})

	lock, err := AcquireRunLock(dir)
	if lock != nil {
		lock.Release()
		t.Fatal("took a lock that another handle holds")
	}
	var held *RunLockHeldError
	if !errors.As(err, &held) {
		t.Fatalf("err = %v, want a *RunLockHeldError", err)
	}
	if held.PID != 4242 || held.Started != "2026-10-12T09:00:00Z" {
		t.Errorf("holder = pid %d started %q, want pid 4242 started 2026-10-12T09:00:00Z", held.PID, held.Started)
	}
	if want := int(runLockWait/runLockRetry) + 1; *tries != want || *waited != runLockWait {
		t.Errorf("tries=%d waited=%s, want %d tries and %s", *tries, *waited, want, runLockWait)
	}
}

// Only a lock held elsewhere is worth waiting for.
func TestRunLockDoesNotRetryOtherErrors(t *testing.T) {
	tries, waited := fakeRunLockCalls(t, func(int, int, int) error { return syscall.ENOLCK }, nil)

	lock, err := AcquireRunLock(t.TempDir())
	if lock != nil {
		lock.Release()
		t.Fatal("got a lock from a failed flock")
	}
	var held *RunLockHeldError
	if !errors.Is(err, syscall.ENOLCK) || errors.As(err, &held) {
		t.Fatalf("err = %v, want the flock's own error", err)
	}
	if *tries != 1 || *waited != 0 {
		t.Errorf("tries=%d waited=%s, want one try and no wait", *tries, *waited)
	}
}

// The real case: a reader's shared flock, gone by the next try.
func TestRunLockOutlastsAReader(t *testing.T) {
	dir := t.TempDir()
	reader := flockedRunLockFile(t, dir, syscall.LOCK_SH)
	tries, _ := fakeRunLockCalls(t,
		func(_, fd, how int) error { return syscall.Flock(fd, how) },
		func(time.Duration) {
			if err := syscall.Flock(int(reader.Fd()), syscall.LOCK_UN); err != nil {
				t.Fatal(err)
			}
		})

	lock, err := AcquireRunLock(dir)
	if err != nil || lock == nil {
		t.Fatalf("acquire while a reader looks: lock=%v err=%v", lock, err)
	}
	defer lock.Release()
	if *tries != 2 {
		t.Errorf("tries = %d, want 2", *tries)
	}
}
