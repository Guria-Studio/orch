package hooks

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// No test here waits with a clock: a script says where it is through a named
// pipe, which blocks both ends until they meet, and the tests end a hook's
// time themselves.

type logs struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type bench struct {
	dir, status string
	log         logs
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	return &bench{dir: dir, status: filepath.Join(dir, "hooks-status.json")}
}

// hook is a script that runs body under /bin/sh.
func (b *bench) hook(t *testing.T, name, body string) Hook {
	t.Helper()
	path := filepath.Join(b.dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return Hook{Events: []string{NeedsAttention}, Command: []string{path}, TimeoutS: 30}
}

func (b *bench) pipe(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(b.dir, name)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// approving approves exactly the hooks as they are now.
func approving(t *testing.T, hooks ...Hook) func(string) bool {
	t.Helper()
	var ok []string
	for _, h := range hooks {
		hash, err := h.Hash()
		if err != nil {
			t.Fatal(err)
		}
		ok = append(ok, hash)
	}
	return func(hash string) bool { return slices.Contains(ok, hash) }
}

func (b *bench) runner(approved func(string) bool, hooks ...Hook) *Runner {
	r := NewRunner(hooks, approved, b.status, slog.New(slog.NewTextHandler(&b.log, nil)))
	r.grace = 50 * time.Millisecond
	return r
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (b *bench) result(t *testing.T, h Hook) Result {
	t.Helper()
	all, err := LoadStatus(b.status)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := h.Hash()
	if err != nil {
		t.Fatal(err)
	}
	return all[hash]
}

func TestAHookGetsTheEventOnStdinAndInOneVariable(t *testing.T) {
	b := newBench(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MINE", "kept")
	t.Setenv("ORCH_TASK_ID", "F1.T1")
	t.Setenv("ORCH_PROJECT_ID", "proj")
	t.Setenv("ORCH_PROJECT_ROOT", "/work/proj")
	out := filepath.Join(b.dir, "out")
	h := b.hook(t, "x", `cat > `+out+`.json; { pwd -P; echo "$# $MINE $ORCH_HOOK_EVENT [${ORCH_TASK_ID-}${ORCH_PROJECT_ID-}${ORCH_PROJECT_ROOT-}]"; } > `+out)
	r := b.runner(approving(t, h), h)
	r.Fire(NeedsAttention, Payload{
		Project: "proj", ProjectRoot: "/work/proj", RunID: "r-1", TaskID: "F1.T1", Reason: "question",
		From: "claude/sonnet", To: "codex/gpt", Server: "http://[::1]:8080", Status: "failed",
	})
	r.Wait()

	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, out), real+"\n0 kept needs_attention []\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(read(t, out+".json")), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"version": 1.0, "event": "needs_attention", "project": "proj", "project_root": "/work/proj",
		"run_id": "r-1", "task_id": "F1.T1", "reason": "question", "from": "claude/sonnet",
		"to": "codex/gpt", "server": "http://[::1]:8080", "status": "failed",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("stdin = %v, want %v", got, want)
	}
	if res := b.result(t, h); res.Event != NeedsAttention || res.Result != "ok" || res.At == "" {
		t.Errorf("status = %+v", res)
	}
	info, err := os.Stat(b.status)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("status file = %v, %v", info, err)
	}
}

// What comes from the repository's files is data: a value outside its set is
// left out, not escaped.
func TestValuesOutsideTheirSetAreLeftOut(t *testing.T) {
	b := newBench(t)
	out := filepath.Join(b.dir, "out")
	h := b.hook(t, "x", `cat > `+out)
	r := b.runner(approving(t, h), h)
	const bad = "$(x)"
	r.Fire(NeedsAttention, Payload{
		Project: bad, ProjectRoot: "/work/" + bad, RunID: bad, TaskID: bad, Reason: "because " + bad,
		From: bad, To: strings.Repeat("a", 129), Server: "http://u:pw@host", Status: bad,
	})
	r.Wait()
	if got, want := read(t, out), `{"version":1,"event":"needs_attention"}`; strings.TrimSpace(got) != want {
		t.Errorf("stdin = %s, want %s", got, want)
	}
}

func TestOnlyTheEventsAHookNamesRunIt(t *testing.T) {
	b := newBench(t)
	out := filepath.Join(b.dir, "out")
	h := b.hook(t, "x", `echo "$ORCH_HOOK_EVENT" >> `+out)
	r := b.runner(approving(t, h), h)
	r.Fire(RunEnded, Payload{})
	r.Fire("made_up", Payload{})
	r.Wait()
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("ran for an event it does not name (%v)", err)
	}
}

func TestAHookNeverApprovedOrChangedSinceDoesNotRun(t *testing.T) {
	b := newBench(t)
	out := filepath.Join(b.dir, "out")
	never := b.hook(t, "never", `echo never >> `+out)
	changed := b.hook(t, "changed", `echo before >> `+out)
	approved := approving(t, changed)
	r := b.runner(approved, never, changed)
	b.hook(t, "changed", `echo after >> `+out)
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("ran: %s", read(t, out))
	}
	if !strings.Contains(b.log.String(), "orch approve hooks") {
		t.Errorf("log = %s", &b.log)
	}
	if _, err := os.Stat(b.status); !os.IsNotExist(err) {
		t.Errorf("a hook that did not run has a result (%v)", err)
	}
}

func TestFireReturnsWhileTheHookRunsAndTheFifthIsDropped(t *testing.T) {
	b := newBench(t)
	up := b.pipe(t, "up")
	var hooks []Hook
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		hooks = append(hooks, b.hook(t, n, `echo up > `+up))
	}
	r := b.runner(approving(t, hooks...), hooks...)
	dropped := make(chan struct{})
	r.onDrop = func() { close(dropped) }
	r.Fire(NeedsAttention, Payload{}) // nobody reads the pipe yet: it returns all the same
	// Each script blocks on the pipe until it is read, so four hold their
	// slots and the fifth finds none.
	<-dropped
	// Open for writing too, so that one script leaving is not the end.
	f, err := os.OpenFile(up, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	lines := bufio.NewScanner(f)
	n := 0
	for n < 4 && lines.Scan() {
		n++
	}
	r.Wait()
	if n != 4 || !strings.Contains(b.log.String(), "dropped") {
		t.Errorf("ran %d, log = %s", n, &b.log)
	}
}

// A hook out of time is stopped with everything it started, whether or not
// they listen to SIGTERM.
func TestAHangIsKilledWithItsChildren(t *testing.T) {
	for name, body := range map[string]string{
		"ignores SIGTERM":        "trap '' TERM\nexec 3>%s\necho up >&3\nwhile :; do sleep 100; done",
		"only the child ignores": "exec 3>%s\n(trap '' TERM; while :; do sleep 100; done) &\necho up >&3\nwait",
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			alive := b.pipe(t, "alive")
			h := b.hook(t, "x", strings.Replace(body, "%s", alive, 1))
			r := b.runner(approving(t, h), h)
			ctx, timeOut := context.WithCancel(context.Background())
			defer timeOut()
			r.deadline = func(Hook) (context.Context, context.CancelFunc) { return ctx, func() {} }
			r.Fire(NeedsAttention, Payload{})
			f, err := os.Open(alive)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			in := bufio.NewReader(f)
			if _, err := in.ReadString('\n'); err != nil {
				t.Fatal(err)
			}
			timeOut()
			// The pipe ends when the last process holding it is dead.
			if _, err := io.ReadAll(in); err != nil {
				t.Fatal(err)
			}
			r.Wait()
			if res := b.result(t, h); res.Result != "timeout" {
				t.Errorf("status = %+v", res)
			}
		})
	}
}

func TestAFailureOnlyLogsAndIsKept(t *testing.T) {
	b := newBench(t)
	// Writes much and to both streams: none of it is kept.
	exit1 := b.hook(t, "x", "i=0; while [ $i -lt 2000 ]; do echo secret-output; echo secret-output >&2; i=$((i+1)); done; exit 3")
	missing := Hook{Events: []string{NeedsAttention}, Command: []string{filepath.Join(b.dir, "no-such")}, TimeoutS: 30}
	killed := b.hook(t, "k", "kill -KILL $$")
	r := b.runner(approving(t, exit1, missing, killed), exit1, missing, killed)
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	if res := b.result(t, exit1); res.Result != "exit 3" {
		t.Errorf("status = %+v", res)
	}
	if res := b.result(t, killed); res.Result != "exit 137" {
		t.Errorf("status = %+v", res)
	}
	if res := b.result(t, missing); res.Result != "not started" {
		t.Errorf("status = %+v", res)
	}
	if kept := read(t, b.status) + b.log.String(); strings.Contains(kept, "secret-output") {
		t.Errorf("the output was kept:\n%s", kept)
	}
}

// A hook that waits for its approval takes no slot from the approved ones.
func TestHooksNotApprovedTakeNoSlot(t *testing.T) {
	b := newBench(t)
	out := filepath.Join(b.dir, "out")
	var hooks []Hook
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		hooks = append(hooks, b.hook(t, n, "exit 0"))
	}
	ok := b.hook(t, "ok", "echo ran > "+out)
	hooks = append(hooks, ok)
	r := b.runner(approving(t, ok), hooks...)
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	if got := read(t, out); got != "ran\n" || strings.Contains(b.log.String(), "dropped") {
		t.Errorf("out = %q, log = %s", got, &b.log)
	}
}

// The file does not grow with every edit of a hook.
func TestOnlyTheNewestResultsAreKept(t *testing.T) {
	b := newBench(t)
	r := b.runner(func(string) bool { return false })
	for i := range maxResults + 5 {
		at := time.Unix(int64(i), 0).UTC().Format(time.RFC3339)
		if err := r.keep(fmt.Sprintf("h%03d", i), Result{At: at, Result: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := LoadStatus(b.status)
	if err != nil {
		t.Fatal(err)
	}
	if _, old := all["h004"]; old || len(all) != maxResults || all["h104"].Result != "ok" {
		t.Errorf("%d results, h004 kept: %v", len(all), old)
	}
}

// Wait does not hang on a hook that cannot be ended.
func TestWaitHasABound(t *testing.T) {
	b := newBench(t)
	h := b.hook(t, "x", "exit 0")
	release := make(chan struct{})
	r := b.runner(func(string) bool { <-release; return false }, h)
	r.bound = 10 * time.Millisecond
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	close(release)
	r.running.Wait()
}

// What the hook writes goes nowhere: not to orch's own output either.
func TestAHooksOutputIsDiscarded(t *testing.T) {
	b := newBench(t)
	h := b.hook(t, "x", "echo out; echo err >&2")
	r := b.runner(approving(t, h), h)
	own, err := os.Create(filepath.Join(b.dir, "own"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = own.Close() }()
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = own, own
	defer func() { os.Stdout, os.Stderr = stdout, stderr }()
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	if got := read(t, own.Name()); got != "" {
		t.Errorf("orch's output got %q", got)
	}
	if res := b.result(t, h); res.Result != "ok" {
		t.Errorf("status = %+v", res)
	}
}

// Something the hook leaves running that holds its stdin, unread, does not
// hold orch.
func TestWhatKeepsStdinDoesNotHoldTheRun(t *testing.T) {
	b := newBench(t)
	release := b.pipe(t, "release")
	h := b.hook(t, "x", "exec 3<&0\n(read x < "+release+") &\nexit 0")
	r := b.runner(approving(t, h), h)
	r.deadline = func(Hook) (context.Context, context.CancelFunc) { return context.Background(), func() {} }
	r.bound = 20 * time.Second
	// More than a pipe holds, so that writing it waits for a reader.
	r.Fire(NeedsAttention, Payload{ProjectRoot: "/" + strings.Repeat("a", 1<<20)})
	r.Wait()
	res := b.result(t, h)
	f, err := os.OpenFile(release, os.O_WRONLY, 0) // lets the child go
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	r.running.Wait()
	if res.Result != "ok" {
		t.Errorf("status = %+v", res)
	}
}

// One SIGKILL can miss a child that is being forked: it is sent until nobody
// is left.
func TestTheGroupIsKilledUntilNobodyIsLeft(t *testing.T) {
	b := newBench(t)
	alive := b.pipe(t, "alive")
	h := b.hook(t, "x", "trap '' TERM\nexec 3>"+alive+"\necho up >&3\nwhile :; do sleep 100; done")
	r := b.runner(approving(t, h), h)
	r.bound = 20 * time.Second
	ctx, timeOut := context.WithCancel(context.Background())
	defer timeOut()
	r.deadline = func(Hook) (context.Context, context.CancelFunc) { return ctx, func() {} }
	var missed, group atomic.Int64
	r.kill = func(pid int, sig syscall.Signal) error {
		group.Store(int64(pid))
		if sig == syscall.SIGKILL && missed.Add(1) == 1 {
			return nil
		}
		return syscall.Kill(pid, sig)
	}
	r.Fire(NeedsAttention, Payload{})
	f, err := os.Open(alive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := bufio.NewReader(f).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	timeOut()
	r.Wait()
	res := b.result(t, h)
	_ = syscall.Kill(int(group.Load()), syscall.SIGKILL) // only if the test fails
	r.running.Wait()
	if res.Result != "timeout" {
		t.Errorf("status = %+v", res)
	}
}

// A program that was removed is said to be gone, not changed.
func TestAProgramThatWasRemovedIsSaidToBeGone(t *testing.T) {
	b := newBench(t)
	h := b.hook(t, "x", "exit 0")
	approved := approving(t, h)
	if err := os.Remove(h.Command[0]); err != nil {
		t.Fatal(err)
	}
	r := b.runner(approved, h)
	r.Fire(NeedsAttention, Payload{})
	r.Wait()
	if log := b.log.String(); !strings.Contains(log, "the program is not there") || strings.Contains(log, "new or changed") {
		t.Errorf("log = %s", log)
	}
}
