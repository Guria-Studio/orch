package engine

// F29.5: a loop is the same call with nothing changed in the worktree.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/worktree"
)

// loopRun is one attempt watched a tick at a time: its log grows by what each
// tick is given.
type loopRun struct {
	t        *testing.T
	f        *reapFixture
	log, cwd string
	lines    string
	now      time.Time
}

func newLoopRun(t *testing.T) *loopRun {
	f, log := watchFixture(t)
	return &loopRun{t: t, f: f, log: log, cwd: attemptOf(f).Dispatch.Cwd, now: time.Now()}
}

func (r *loopRun) tick(more string) {
	r.t.Helper()
	r.lines += more
	write(r.t, r.log, r.lines)
	r.look()
}

func (r *loopRun) look() {
	r.f.s.WatchAgents(context.Background(), r.now)
	r.now = r.now.Add(watchInterval)
}

func (r *loopRun) file(name, content string) {
	r.t.Helper()
	write(r.t, filepath.Join(r.cwd, name), content)
}

func (r *loopRun) want(when string, events ...string) {
	r.t.Helper()
	if got := r.f.backend.eventTypes("C-1"); !slices.Equal(got, events) {
		r.t.Fatalf("%s: events = %v, want %v", when, got, events)
	}
}

func piLine(tool, args string) string {
	return `{"type":"tool_execution_start","toolCallId":"c","toolName":"` + tool + `","args":` + args + "}\n"
}

func testCalls(n int) string { return strings.Repeat(toolLine("a", "go test ./..."), n) }

func TestFiveEqualCallsOfPiAreALoop(t *testing.T) {
	r := newLoopRun(t)
	r.tick(strings.Repeat(piLine("bash", `{"command":"go test ./..."}`), loopRepeats))
	r.want("five equal calls", EventAgentLooping)
}

func TestPagesAndSearchesAreNotALoop(t *testing.T) {
	for name, line := range map[string]func(int) string{
		"pages of pi": func(i int) string { return piLine("read", fmt.Sprintf(`{"path":"a.go","offset":%d}`, 1+200*i)) },
		"searches":    func(i int) string { return piLine("grep", fmt.Sprintf(`{"pattern":"p%d","path":"src"}`, i)) },
		"claude pages": func(i int) string {
			return claudeCall("Read", fmt.Sprintf(`{"file_path":"a.go","offset":%d}`, 1+200*i))
		},
		"claude greps": func(i int) string { return claudeCall("Grep", fmt.Sprintf(`{"pattern":"p%d","path":"src"}`, i)) },
		// Alike for the 600 characters an event keeps, and no further.
		"long commands": func(i int) string { return toolLine("a", strings.Repeat("x", 700)+fmt.Sprint(i)) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoopRun(t)
			var b strings.Builder
			for i := range loopRepeats + 1 {
				b.WriteString(line(i))
			}
			r.tick(b.String())
			r.want(name)
		})
	}
}

func claudeCall(tool, input string) string {
	return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + tool + `","input":` + input + `}]}}` + "\n"
}

// Running the tests, changing a file and running them again is work, whether
// a tool changes the file or a shell command does.
func TestTestAndEditIsNotALoop(t *testing.T) {
	for name, edit := range map[string]string{
		"by a tool": claudeCall("Edit", `{"file_path":"a.go"}`),
		"by sed":    toolLine("s", "sed -i s/a/b/ a.go"),
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoopRun(t)
			r.file("a.go", "v0")
			for i := range 2 * loopRepeats {
				r.file("a.go", fmt.Sprintf("v%d", i+1))
				r.tick(testCalls(1) + edit)
			}
			for _, ev := range r.f.backend.eventTypes("C-1") {
				// The repeated edit itself is on record as vague.
				if ev == EventAgentLooping && r.f.backend.eventExtra("C-1", ev)["vague"] != true {
					t.Fatalf("events = %v, want no loop", r.f.backend.eventTypes("C-1"))
				}
			}
		})
	}
}

// The first look at an attempt has no sample to compare with: files changed
// since it started may have changed between any two of its calls.
func TestAChangeBeforeTheFirstLookIsNoLoop(t *testing.T) {
	r := newLoopRun(t)
	r.file("a.go", "changed")
	r.tick(testCalls(loopRepeats + 1))
	r.want("first look")
	r.look()
	r.want("the same calls again")
	r.tick(testCalls(loopRepeats))
	r.want("five more with nothing changed", EventAgentLooping)
}

func TestAChangeEndsALoopAndOldCallsAreNotCounted(t *testing.T) {
	r := newLoopRun(t)
	r.tick(testCalls(loopRepeats))
	r.want("the loop", EventAgentLooping)
	r.file("a.go", "x")
	r.look()
	r.want("a change", EventAgentLooping, EventAgentResumed)
	r.tick(testCalls(loopRepeats - 1))
	r.want("four calls since the change", EventAgentLooping, EventAgentResumed)
	r.tick(testCalls(1))
	r.want("the fifth", EventAgentLooping, EventAgentResumed, EventAgentLooping)
}

// What changes a worktree, and what does not, after four calls and before
// the fifth.
func TestWhatCountsAsAChange(t *testing.T) {
	at := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	old := func(t *testing.T, path string, when time.Time) {
		t.Helper()
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	for name, c := range map[string]struct {
		change func(*testing.T, *loopRun)
		loop   bool
	}{
		"nothing": {func(*testing.T, *loopRun) {}, true},
		// Same size and count, and not the newest file.
		"an edit of an older file": {func(t *testing.T, r *loopRun) {
			r.file("a.go", "zz")
			old(t, filepath.Join(r.cwd, "a.go"), at.Add(time.Second))
		}, false},
		"a rename": {func(t *testing.T, r *loopRun) {
			if err := os.Rename(filepath.Join(r.cwd, "a.go"), filepath.Join(r.cwd, "c.go")); err != nil {
				t.Fatal(err)
			}
		}, false},
		"a new directory": {func(t *testing.T, r *loopRun) {
			if err := os.Mkdir(filepath.Join(r.cwd, "dir"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, false},
		"orch's feedback file": {func(_ *testing.T, r *loopRun) { r.file(CIFeedbackFile, "failed") }, true},
		"orch's package diff":  {func(_ *testing.T, r *loopRun) { r.file(worktree.PackageDiffFile, "diff") }, true},
		"node_modules":         {func(_ *testing.T, r *loopRun) { r.file("node_modules/x/i.js", "1") }, true},
		".git":                 {func(_ *testing.T, r *loopRun) { r.file(".git/index", "1") }, true},
		"behind a link":        {func(t *testing.T, _ *loopRun) { write(t, filepath.Join(outside, "n"), "1") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoopRun(t)
			for file, when := range map[string]time.Time{"a.go": at, "b.go": at.Add(time.Hour)} {
				r.file(file, "aa")
				old(t, filepath.Join(r.cwd, file), when)
			}
			if err := os.Symlink(outside, filepath.Join(r.cwd, "link")); err != nil {
				t.Fatal(err)
			}
			attemptOf(r.f).StartedAt = time.Now()
			r.tick(testCalls(loopRepeats - 1))
			c.change(t, r)
			r.tick(testCalls(1))
			if c.loop {
				r.want(name, EventAgentLooping)
			} else {
				r.want(name)
			}
		})
	}
}

// A log emptied or replaced holds calls from who knows when.
func TestACutOrRotatedLogIsNoLoop(t *testing.T) {
	t.Run("cut", func(t *testing.T) {
		r := newLoopRun(t)
		r.tick(strings.Repeat(toolLine("b", "ls"), 1) + strings.Repeat("x", 4096) + "\n")
		r.lines = ""
		r.tick(testCalls(loopRepeats))
		r.want("a shorter log")
		r.tick(testCalls(loopRepeats))
		r.want("five new calls", EventAgentLooping)
	})
	t.Run("rotated", func(t *testing.T) {
		r := newLoopRun(t)
		r.tick(toolLine("b", "ls"))
		next := r.log + ".new"
		write(t, next, testCalls(loopRepeats+1))
		if err := os.Rename(next, r.log); err != nil {
			t.Fatal(err)
		}
		r.look()
		r.want("another file")
	})
}

// A worktree orch cannot see whole may have changed where it did not look.
func TestAWorktreeNotSeenWholeIsNoLoop(t *testing.T) {
	t.Run("no directory", func(t *testing.T) {
		r := newLoopRun(t)
		attemptOf(r.f).Dispatch.Cwd = filepath.Join(r.cwd, "gone")
		r.tick(testCalls(loopRepeats))
		r.tick(testCalls(loopRepeats))
		r.want("no directory")
	})
	t.Run("too many entries", func(t *testing.T) {
		was := walkMaxEntries
		walkMaxEntries = 3
		t.Cleanup(func() { walkMaxEntries = was })
		r := newLoopRun(t)
		for i := range 5 {
			r.file(fmt.Sprintf("f%d", i), "")
		}
		attemptOf(r.f).StartedAt = time.Now()
		r.tick(testCalls(loopRepeats))
		r.tick(testCalls(loopRepeats))
		r.want("a cut walk")
	})
}
