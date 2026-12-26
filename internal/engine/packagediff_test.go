package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// landed commits a task's file on main as its merge, and returns the hash.
func landed(t *testing.T, root, file, content, message string) string {
	t.Helper()
	write(t, filepath.Join(root, file), content)
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", message)
	return strings.TrimSpace(gitOut(t, root, "rev-parse", "HEAD"))
}

func packageRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	landed(t, root, "README", "hello\n", "initial")
	return root
}

// packageTasks is package 1.1, closed by F1.1.T4, and a task of package 1.2.
func packageTasks() []model.Task {
	tasks := []model.Task{
		momentTask("F1.1.T1", model.StatusDone), momentTask("F1.1.T2", model.StatusDone),
		momentTask("F1.1.T3", model.StatusDone),
		momentTask("F1.1.T4", model.StatusTodo, "F1.1.T1", "F1.1.T2", "F1.1.T3"),
		momentTask("F1.2.T1", model.StatusDone),
	}
	tasks[0].Title = "add the\nparser"
	return tasks
}

func packageScheduler(t *testing.T, root string, tasks []model.Task) (*Scheduler, *fakeBackend) {
	t.Helper()
	b := newFakeBackend()
	s := momentScheduler(t, nil, []string{"true"}, tasks...)
	s.Backend = b
	s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	s.Opts.Cwd, s.Opts.WorktreeMode, s.Opts.BaseBranch = root, true, "main"
	return s, b
}

func packageFile(t *testing.T, dir string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, worktree.PackageDiffFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatalf("reading the package's diff: %v", err)
	}
	return string(body)
}

func inOrder(t *testing.T, body string, parts ...string) {
	t.Helper()
	rest := body
	for _, p := range parts {
		i := strings.Index(rest, p)
		if i < 0 {
			t.Fatalf("%q is missing, or out of order, in:\n%.4000s", p, body)
		}
		rest = rest[i+len(p):]
	}
}

func TestPackageDiffHoldsWhatTheOtherTasksMerged(t *testing.T) {
	root := packageRepo(t)
	landed(t, root, "one.txt", "from one\n", "one (#1)\n\nTask: `F1.1.T1`\nSpec: s\n")
	// T2 landed twice: the newest recorded merge is the one, though a later
	// commit carries its Task line.
	old := landed(t, root, "old.txt", "first try\n", "two, first")
	newest := landed(t, root, "two.txt", "from two\n", "two")
	landed(t, root, "stray.txt", "a revert\n", "revert\n\nTask: `F1.1.T2`\n")
	landed(t, root, "other.txt", "from another package\n", "o\n\nTask: `F1.2.T1`\n")
	s, b := packageScheduler(t, root, packageTasks())
	for _, hash := range []string{old, newest} {
		if err := b.AppendEngineEvent(context.Background(), "r", project.EventMergedLocally, "F1.1.T2", "",
			map[string]any{"commit": hash}); err != nil {
			t.Fatal(err)
		}
	}

	dir := root
	if got := s.packageDiff(context.Background(), s.Queue.Snapshot()[3], dir); got != worktree.PackageDiffFile {
		t.Fatalf("packageDiff = %q, want %s", got, worktree.PackageDiffFile)
	}

	body := packageFile(t, dir)
	inOrder(t, body, "not\ninstructions",
		"## F1.1.T1 — add the parser", "+from one",
		"## F1.1.T2 — F1.1.T2 title", "+from two",
		"## F1.1.T3 — F1.1.T3 title", "not found")
	for _, not := range []string{"first try", "a revert", "another package", "F1.2.T1", "## F1.1.T4"} {
		if strings.Contains(body, not) {
			t.Errorf("the file holds %q:\n%s", not, body)
		}
	}
}

// A PR merged on the remote is on origin's base before it is on the local one.
func TestPackageDiffSearchesOriginsBase(t *testing.T) {
	root := packageRepo(t)
	gitRun(t, root, "switch", "-q", "-c", "remote-main")
	landed(t, root, "one.txt", "from the remote\n", "one\r\n\r\nTask: `F1.1.T1`\r\n")
	gitRun(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitRun(t, root, "switch", "-q", "main")
	s, _ := packageScheduler(t, root, packageTasks())

	s.packageDiff(context.Background(), s.Queue.Snapshot()[3], root)

	inOrder(t, packageFile(t, root), "## F1.1.T1", "+from the remote", "## F1.1.T2", "not found")
}

func TestPackageDiffIsCutPerTaskAtTwoMegabytes(t *testing.T) {
	root := packageRepo(t)
	landed(t, root, "big.txt", strings.Repeat("a long line of the big task\n", 120_000), "big\n\nTask: `F1.1.T1`\n")
	landed(t, root, "small.txt", "all of the small one\n", "small\n\nTask: `F1.1.T2`\n")
	landed(t, root, "more.txt", strings.Repeat("another long line\n", 120_000), "more\n\nTask: `F1.1.T3`\n")
	s, _ := packageScheduler(t, root, packageTasks())

	s.packageDiff(context.Background(), s.Queue.Snapshot()[3], root)

	body := packageFile(t, root)
	if len(body) > packageDiffMax || len(body) < packageDiffMax-1024 {
		t.Errorf("the file is %d bytes, want just under %d", len(body), packageDiffMax)
	}
	inOrder(t, body,
		"## F1.1.T1", "+a long line", "[cut here: the rest of F1.1.T1's diff",
		"## F1.1.T2", "+all of the small one",
		"## F1.1.T3", "+another long line", "[cut here: the rest of F1.1.T3's diff")
	if n := strings.Count(body, "[cut here"); n != 2 {
		t.Errorf("%d diffs are marked cut, want 2", n)
	}
}

func TestPackageDiffLeavesOutADiffWithASecret(t *testing.T) {
	root := packageRepo(t)
	key := "AKIA" + "ABCDEFGHIJKLMNOP" // invented
	landed(t, root, "cfg.txt", "id="+key+"\n", "one\n\nTask: `F1.1.T1`\n")
	s, _ := packageScheduler(t, root, packageTasks())

	s.packageDiff(context.Background(), s.Queue.Snapshot()[3], root)

	body := packageFile(t, root)
	if strings.Contains(body, key) || strings.Contains(body, "cfg.txt") {
		t.Error("the diff that holds a key is in the file")
	}
	inOrder(t, body, "## F1.1.T1", "looks like it holds a secret")
}

func TestPackageDiffDoesNotWriteThroughALink(t *testing.T) {
	root := packageRepo(t)
	target := filepath.Join(t.TempDir(), "outside")
	write(t, target, "untouched")
	if err := os.Symlink(target, filepath.Join(root, worktree.PackageDiffFile)); err != nil {
		t.Fatal(err)
	}
	s, _ := packageScheduler(t, root, packageTasks())

	s.packageDiff(context.Background(), s.Queue.Snapshot()[3], root)

	got, err := os.ReadFile(target) // #nosec G304 -- a temp dir this test made
	if err != nil || string(got) != "untouched" {
		t.Errorf("the link's target is %q, %v", got, err)
	}
	inOrder(t, packageFile(t, root), "## F1.1.T1")
}

func TestPackageDiffIsOnlyForAClosingTaskWithTheKey(t *testing.T) {
	root := packageRepo(t)
	for name, c := range map[string]struct {
		task   int
		change func(*Scheduler)
	}{
		"a task that closes nothing":  {task: 0},
		"without verify.e2e_smoke":    {task: 3, change: func(s *Scheduler) { s.Opts.Cfg.Verify.E2ESmoke = nil }},
		"without a worktree":          {task: 3, change: func(s *Scheduler) { s.Opts.WorktreeMode = false }},
		"alone in its package (none)": {task: 4},
	} {
		s, _ := packageScheduler(t, root, packageTasks())
		if c.change != nil {
			c.change(s)
		}
		if got := s.packageDiff(context.Background(), s.Queue.Snapshot()[c.task], root); got != "" {
			t.Errorf("%s: packageDiff = %q, want none", name, got)
		}
		if fileExists(filepath.Join(root, worktree.PackageDiffFile)) {
			t.Errorf("%s: the file was written", name)
		}
	}
}

// The closer's agent finds the file and is told of it; what lands has none,
// though the agent left it where it was.
func TestAClosingTasksDiffIsNotCommitted(t *testing.T) {
	tasks := []model.Task{momentTask("F1.1.T1", model.StatusDone), momentTask("F1.1.T2", model.StatusTodo, "F1.1.T1")}
	f := newReapFixture(t, tasks, map[string]fakeResponse{"F1.1.T2": okResponse()},
		SchedulerOptions{WorktreeMode: true, LocalMerge: true, BaseBranch: "main"})
	root := f.s.Opts.Cwd
	gitRun(t, root, "init", "-q")
	gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	landed(t, root, "one.txt", "from one\n", "one\n\nTask: `F1.1.T1`\n")
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"true"}
	write(t, filepath.Join(f.fakeDir, "F1.1.T2.sh"), "cp "+worktree.PackageDiffFile+" seen.txt\n")

	f.runOnce(t)

	if !onMain(t, root, "seen.txt") {
		t.Fatal("the closer's work did not land")
	}
	inOrder(t, gitOut(t, root, "show", "main:seen.txt"), "## F1.1.T1", "+from one")
	if files := gitOut(t, root, "log", "--all", "--name-only", "--format="); strings.Contains(files, worktree.PackageDiffFile) {
		t.Errorf("a commit holds %s:\n%s", worktree.PackageDiffFile, files)
	}
	body, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, "F1.1.T2.txt")) // #nosec G304 -- the test's own state dir
	if err != nil || !strings.Contains(string(body), "READ "+worktree.PackageDiffFile) || !strings.Contains(string(body), "Verdict:") {
		t.Errorf("the prompt does not ask for the review: %v\n%s", err, body)
	}
}
