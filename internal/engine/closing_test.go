package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// linkOut leaves a link at path to a file of the person's, which it returns.
func linkOut(t *testing.T, path string) string {
	t.Helper()
	own := filepath.Join(t.TempDir(), "own")
	write(t, own, "private\n")
	if err := os.Symlink(own, path); err != nil {
		t.Fatal(err)
	}
	return own
}

func holds(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want { // #nosec G304 -- the test's own file
		t.Errorf("%s holds %q (%v), want %q", path, got, err, want)
	}
}

// The feedback file is in the agent's folder: a link left there is replaced,
// not written through or read through.
func TestFeedbackFileIsNotFollowed(t *testing.T) {
	wt := t.TempDir()
	path := filepath.Join(wt, CIFeedbackFile)
	own := linkOut(t, path)
	if err := writeFeedback(wt, "CI", "logs"); err != nil {
		t.Fatal(err)
	}
	holds(t, own, "private\n")
	holds(t, path, "# CI\n\nlogs")

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	own = linkOut(t, path)
	s := NewScheduler(nil, nil, SchedulerOptions{Cwd: t.TempDir()})
	entry := &InFlight{Task: model.Task{ID: "C-1"}, Dispatch: Dispatch{Cwd: wt}}
	s.Worktree, s.Opts.WorktreeMode = &recordingWorktree{}, true
	queue, err := NewTaskQueue([]model.Task{entry.Task})
	if err != nil {
		t.Fatal(err)
	}
	s.Queue = queue
	if err := s.waitForServer(context.Background(), entry, Outcome{}); err != nil {
		t.Fatal(err)
	}
	holds(t, own, "private\n")
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		t.Error("what the link pointed at is now a file of the worktree")
	}
}

// A link committed in place of the knowledge folder would take a draft lesson
// out of the worktree.
func TestSandboxedDraftLessonStaysInTheWorktree(t *testing.T) {
	wt, out := t.TempDir(), t.TempDir()
	if err := os.Symlink(out, filepath.Join(wt, ".orch")); err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(nil, nil, SchedulerOptions{Cwd: t.TempDir()})
	s.Opts.Cfg.Dispatch.Sandbox = true
	entry := &InFlight{Task: model.Task{ID: "C-1"}, Dispatch: Dispatch{Cwd: wt}}
	s.writeLesson(entry, verifyLesson("C-1", "failed", nil, nil))
	if got, _ := filepath.Glob(filepath.Join(out, "*", "*")); len(got) != 0 {
		t.Errorf("written outside: %v", got)
	}
}

// With no link in the way the feedback file is written, replaced, read and
// kept across a wait for the server, with the sandbox off.
func TestOrdinaryFeedbackFile(t *testing.T) {
	wt := t.TempDir()
	path := filepath.Join(wt, CIFeedbackFile)
	for _, body := range []string{"first", "second, longer than the first", "third"} {
		if err := writeFeedback(wt, verifyFeedbackHeading, body); err != nil {
			t.Fatal(err)
		}
		holds(t, path, "# "+verifyFeedbackHeading+"\n\n"+body)
		if info, err := os.Lstat(path); err != nil || info.Mode() != 0o600 {
			t.Errorf("mode: %v %v", info, err)
		}
	}
	if !inFeedback(wt, &prompt.Rejection{Reason: "third"}) {
		t.Error("the file was not read back")
	}
	s := NewScheduler(nil, nil, SchedulerOptions{Cwd: t.TempDir()})
	entry := &InFlight{Task: model.Task{ID: "C-1"}, Dispatch: Dispatch{Cwd: wt}}
	s.Worktree, s.Opts.WorktreeMode = &recordingWorktree{}, true
	queue, err := NewTaskQueue([]model.Task{entry.Task})
	if err != nil {
		t.Fatal(err)
	}
	s.Queue = queue
	if err := s.waitForServer(context.Background(), entry, Outcome{}); err != nil {
		t.Fatal(err)
	}
	holds(t, path, "# "+verifyFeedbackHeading+"\n\nthird")
}

// The closer's read of a merged task starts no transport under the sandbox.
func TestSandboxedPackageDiffReadStartsNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	dir, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	gitRun(t, dir, "init", "-q")
	for k, v := range map[string]string{
		"core.repositoryformatversion": "1", "extensions.partialClone": "origin",
		"remote.origin.url": "ssh://nobody.invalid/x", "remote.origin.promisor": "true",
		"core.sshCommand": "touch " + mark + "; false",
	} {
		gitRun(t, dir, "config", k, v)
	}
	guard.Sandbox(true)
	t.Cleanup(func() { guard.Sandbox(false) })
	_, _ = gitAt(context.Background(), dir, "cat-file", "blob", strings.Repeat("1", 40))
	if _, err := os.Stat(mark); err == nil {
		t.Error("the transport ran")
	}
}
