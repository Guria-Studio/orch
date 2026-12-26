package cli

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// waitProject is a project with one task to do and a run that this test
// process holds, so it reads as live.
func waitProject(t *testing.T) (root string, db state.Backend) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root = t.TempDir()
	for name, body := range map[string]string{
		"tasks.json":            `{"meta":{},"phases":[],"tasks":[{"id":"T1","phase":0,"title":"One","model":"m","status":"todo","dependencies":[]}]}`,
		"scripts/task-start.sh": "#!/bin/sh\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := resolveAndValidate(&projectFlags{root: root, id: "p"})
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := state.Open(context.Background(), filepath.Join(paths.StateDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	db = state.NewSQLite(conn, "p", root)
	if err := db.StartRun(context.Background(), "r1", "auto"); err != nil {
		t.Fatal(err)
	}
	return root, db
}

// fakeWaitClock makes `orch wait` sleep no real time: each sleep moves the
// clock on and calls onSleep, and reports what ctx says.
func fakeWaitClock(t *testing.T, onSleep func(ctx context.Context, n int) bool) *[]time.Duration {
	t.Helper()
	wasNow, wasSleep := waitNow, waitSleep
	t.Cleanup(func() { waitNow, waitSleep = wasNow, wasSleep })
	now := time.Now().Add(time.Minute)
	var slept []time.Duration
	waitNow = func() time.Time { return now }
	waitSleep = func(ctx context.Context, d time.Duration) bool {
		slept = append(slept, d)
		if len(slept) > 100 {
			t.Fatal("orch wait does not end")
		}
		now = now.Add(d)
		return onSleep(ctx, len(slept))
	}
	return &slept
}

// waitCommand runs `orch wait` and returns its stdout and exit code.
func waitCommand(t *testing.T, root string, args ...string) (string, int) {
	t.Helper()
	cmd, _ := newRootCmd("test")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"wait", "--project-root", root, "--project-id", "p"}, args...))
	err := cmd.Execute()
	var exit *exitError
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &exit):
		return out.String(), exit.code
	}
	return out.String() + err.Error(), 1
}

func TestWaitReadsUntilTheRunEnds(t *testing.T) {
	root, db := waitProject(t)
	slept := fakeWaitClock(t, func(_ context.Context, n int) bool {
		if n == 3 {
			err := db.AppendEvent(context.Background(), "r1", state.Event{
				EventType: "run_ended", TS: state.FormatTS(time.Now()),
				Extra: map[string]any{"reason": "stopped"},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		return true
	})
	out, code := waitCommand(t, root)
	if code != 4 || out != "run ended stopped\n" {
		t.Errorf("exit %d, stdout %q; want 4 and the run's end alone", code, out)
	}
	if len(*slept) != 3 || (*slept)[0] != 10*time.Second {
		t.Errorf("slept %v, want three intervals of 10s", *slept)
	}
}

func TestWaitTimesOut(t *testing.T) {
	root, _ := waitProject(t)
	fakeWaitClock(t, func(context.Context, int) bool { return true })
	out, code := waitCommand(t, root, "--timeout", "4s")
	if code != 5 || out != "timeout\n" {
		t.Errorf("exit %d, stdout %q; want 5, timeout", code, out)
	}
}

// setTask moves T1 through statuses with `orch task set`.
func setTask(t *testing.T, root string, statuses ...string) {
	t.Helper()
	for _, to := range statuses {
		if code := Run("test", []string{"task", "set", "--id", "T1", "--status", to,
			"--project-root", root, "--project-id", "p"}); code != 0 {
			t.Fatalf("task set %s: exit %d", to, code)
		}
	}
}

func appendRunEnded(t *testing.T, db state.Backend, reason string) {
	t.Helper()
	err := db.AppendEvent(context.Background(), "r1", state.Event{
		EventType: "run_ended", TS: state.FormatTS(time.Now()), Extra: map[string]any{"reason": reason},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The task is blocked while the command waits: the database is read again, and
// the next call with --since that result's "at" does not report it again.
func TestWaitWakesOnABlockAndSinceSkipsIt(t *testing.T) {
	root, _ := waitProject(t)
	fakeWaitClock(t, func(_ context.Context, n int) bool {
		if n == 1 {
			setTask(t, root, "in-progress", "blocked")
		}
		return true
	})
	out, code := waitCommand(t, root, "--json")
	if code != 3 || !strings.Contains(out, `"reason":"attention"`) || !strings.Contains(out, `"task_id":"T1"`) {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	_, after, _ := strings.Cut(out, `"at":"`)
	at, _, _ := strings.Cut(after, `"`)
	out, code = waitCommand(t, root, "--since", at, "--timeout", "1m")
	if code != 5 || out != "timeout\n" {
		t.Errorf("with --since %s: exit %d, stdout %q; want the block not reported again", at, code, out)
	}
}

// A task blocked and already reported is still blocked when the run finishes:
// the end says so.
func TestWaitEndListsWhatSinceSkips(t *testing.T) {
	root, db := waitProject(t)
	setTask(t, root, "in-progress", "blocked")
	appendRunEnded(t, db, "finished")
	fakeWaitClock(t, func(context.Context, int) bool { return true })
	since := state.FormatTS(time.Now().Add(time.Hour))
	out, code := waitCommand(t, root, "--since", since, "--grace", "0")
	if code != 4 || !strings.HasPrefix(out, "run ended finished\nT1  blocked") {
		t.Errorf("exit %d, stdout %q; want 4, the run's line and then T1", code, out)
	}
}

func TestWaitSurvivesFailedReadings(t *testing.T) {
	root, _ := waitProject(t)
	path := filepath.Join(root, "tasks.json")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	broken := []byte(`{"tasks":[`)

	// Broken for four readings, then whole again.
	write(broken)
	fakeWaitClock(t, func(_ context.Context, n int) bool {
		if n == 4 {
			write(good)
		}
		return true
	})
	if out, code := waitCommand(t, root, "--timeout", "1m"); code != 5 || out != "timeout\n" {
		t.Errorf("four bad readings: exit %d, output %q; want 5", code, out)
	}

	write(broken)
	slept := fakeWaitClock(t, func(context.Context, int) bool { return true })
	if out, code := waitCommand(t, root); code != 1 || !strings.Contains(out, "tasks.json") || len(*slept) != 4 {
		t.Errorf("always bad: exit %d after %d sleeps, output %q; want 1 after the fifth reading", code, len(*slept), out)
	}

	slept = fakeWaitClock(t, func(context.Context, int) bool { return true })
	out, code := waitCommand(t, root, "--timeout", "15s")
	if code != 1 || !strings.Contains(out, "tasks.json") || !slices.Equal(*slept, []time.Duration{10 * time.Second, 5 * time.Second}) {
		t.Errorf("bad at the timeout: exit %d, slept %v, output %q; want the reading's error", code, *slept, out)
	}
}

// tasks.json is read at each turn, not once.
func TestWaitReadsTheTasksFileEachTurn(t *testing.T) {
	root, _ := waitProject(t)
	fakeWaitClock(t, func(_ context.Context, n int) bool {
		if n == 1 {
			body := `{"meta":{},"phases":[],"tasks":[{"id":"T9","phase":0,"title":"New","model":"m","status":"blocked","dependencies":[]}]}`
			if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return true
	})
	if out, code := waitCommand(t, root, "--timeout", "1m"); code != 3 || !strings.HasPrefix(out, "T9  blocked") {
		t.Errorf("exit %d, stdout %q; want the task added while waiting", code, out)
	}
}

func TestWaitOnADatabaseOfAnotherVersion(t *testing.T) {
	root, _ := waitProject(t)
	paths, err := resolveAndValidate(&projectFlags{root: root, id: "p"})
	if err != nil {
		t.Fatal(err)
	}
	version := func(v string) {
		conn, err := sql.Open("sqlite", "file:"+filepath.Join(paths.StateDir(), "orch.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.Exec("PRAGMA user_version = " + v); err != nil {
			t.Fatal(err)
		}
	}

	version("17")
	fakeWaitClock(t, func(context.Context, int) bool { return true })
	out, code := waitCommand(t, root, "--timeout", "5s")
	command := "`orch status --project-root " + root + " --project-id p`"
	if code != 1 || !strings.Contains(out, command) || !strings.Contains(out, "live run of an older orch") {
		t.Errorf("older, timeout under the grace: exit %d, output %q; want the error, with %s", code, out, command)
	}

	version("999")
	slept := fakeWaitClock(t, func(context.Context, int) bool { return true })
	if out, code := waitCommand(t, root); code != 1 || !strings.Contains(out, "orch upgrade") || len(*slept) != 0 {
		t.Errorf("newer: exit %d after %d sleeps, output %q; want to fail at once", code, len(*slept), out)
	}
}

func TestWaitInterrupted(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			root, _ := waitProject(t)
			fakeWaitClock(t, func(ctx context.Context, _ int) bool {
				if err := syscall.Kill(os.Getpid(), sig); err != nil {
					t.Fatal(err)
				}
				<-ctx.Done() // the signal reached the command
				return false
			})
			out, code := waitCommand(t, root)
			if code != 130 || out != "" {
				t.Errorf("exit %d, stdout %q; want 130 and nothing", code, out)
			}
		})
	}
}

func TestWaitRefusesBadFlags(t *testing.T) {
	root, _ := waitProject(t)
	for name, args := range map[string][]string{
		"interval 0":         {"--interval", "0"},
		"interval too short": {"--interval", "1ms"},
		"negative timeout":   {"--timeout", "-1s"},
		"negative grace":     {"--grace", "-1s"},
		"since not a time":   {"--since", "yesterday"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeWaitClock(t, func(context.Context, int) bool { return true })
			if out, code := waitCommand(t, root, args...); code != 1 {
				t.Errorf("exit %d, output %q; want 1", code, out)
			}
		})
	}
}

func TestWaitExitsZeroOnAFinishedRunAndTwoOutsideAProject(t *testing.T) {
	root, db := waitProject(t)
	fakeWaitClock(t, func(context.Context, int) bool { return true })
	err := db.AppendEvent(context.Background(), "r1", state.Event{
		EventType: "run_ended", TS: state.FormatTS(time.Now()), Extra: map[string]any{"reason": "finished"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out, code := waitCommand(t, root, "--grace", "0"); code != 0 || out != "run ended finished\n" {
		t.Errorf("exit %d, stdout %q; want 0 and the run's end", code, out)
	}
	if out, code := waitCommand(t, t.TempDir()); code != 2 {
		t.Errorf("exit %d, output %q; want 2 for a folder with no project", code, out)
	}
}
