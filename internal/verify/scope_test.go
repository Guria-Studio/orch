package verify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/verify"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// scopeRepo is a repository on a task branch: main holds base, with existing
// tests and manifests.
func scopeRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	for _, f := range []string{"app.go", "other.go", "other_test.go", "pkg/a.go", "go.mod"} {
		write(t, filepath.Join(dir, f), "package x // "+f+"\n// line\n// line\n// line\n")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "orch/T-1")
	return dir
}

// F31.3.T4: what a small route's task may change.
func TestSmallTaskStaysInItsFiles(t *testing.T) {
	list := []string{"app.go", "pkg/"}
	for name, c := range map[string]struct {
		do    func(t *testing.T, dir string)
		named []string // in the failure; none is a pass
	}{
		"its own file and a directory's": {do: edit("app.go", "pkg/a.go", "pkg/new.go")},
		"an outside edit":                {do: edit("app.go", "other.go"), named: []string{"other.go"}},
		"a lockfile and new tests": {do: edit("app.go", "go.sum", "web/pnpm-lock.yaml", "Cargo.lock", "uv.lock",
			"new_test.go", "web/a.test.ts", "web/a.spec.ts", "test_login.py")},
		"an existing test":            {do: edit("other_test.go"), named: []string{"other_test.go"}},
		"a manifest":                  {do: edit("go.mod"), named: []string{"go.mod"}},
		"a removed file":              {do: remove("other.go"), named: []string{"other.go"}},
		"a rename out":                {do: move("app.go", "moved.go"), named: []string{"moved.go"}},
		"a rename in":                 {do: move("other.go", "pkg/other.go"), named: []string{"other.go"}},
		"orch's own files":            {do: edit(".orch-ci-feedback.md", ".orch-package.diff", ".orch/knowledge/a.md", ".orchestrator/x.log")},
		"the review's list":           {do: edit(".orch/review.md"), named: []string{".orch/review.md"}},
		"a name not ascii":            {do: edit("año.go"), named: []string{"año.go"}},
		"new snapshots and test data": {do: edit("web/__snapshots__/a.snap", "pkg2/testdata/in/case.json", "testdata/x.txt")},
	} {
		t.Run(name, func(t *testing.T) {
			dir := scopeRepo(t)
			c.do(t, dir)
			gitIn(t, dir, "add", "-A", "-f")
			gitIn(t, dir, "commit", "-q", "-m", "work")
			v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main"}
			got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir, ScopeFiles: list, StartCommit: "main"}).Failure
			if len(c.named) == 0 && got != "" {
				t.Errorf("failed: %s", got)
			}
			for _, f := range c.named {
				if !strings.Contains(got, "`"+f+"`") {
					t.Errorf("failure %q does not name %s", got, f)
				}
			}
			// A normal route has no list to stay in.
			if got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir}).Failure; got != "" {
				t.Errorf("a normal route failed: %s", got)
			}
		})
	}
}

func edit(files ...string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		for _, f := range files {
			write(t, filepath.Join(dir, f), "package x // changed\n")
		}
	}
}

func remove(file string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		if err := os.Remove(filepath.Join(dir, file)); err != nil {
			t.Fatal(err)
		}
	}
}

func move(from, to string) func(*testing.T, string) {
	return func(t *testing.T, dir string) { gitIn(t, dir, "mv", from, to) }
}

// The list is what a spec or a person wrote: globs, anchors, lines, the whole
// project, or only words.
func TestSmallTaskFileListSpellings(t *testing.T) {
	dir := scopeRepo(t)
	edit("app.go", "pkg/a.go")(t, dir)
	write(t, filepath.Join(dir, "src", "deep", "x.ts"), "x\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "work")
	v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main"}

	for name, c := range map[string]struct {
		list []string
		pass bool
	}{
		"globs":                 {[]string{"src/**/*.ts", "**/*.go"}, true},
		"a tree":                {[]string{"src/**", "app.go", "pkg"}, true},
		"dot":                   {[]string{"."}, true},
		"dot slash":             {[]string{"./"}, true},
		"two stars":             {[]string{"**"}, true},
		"a line and an anchor":  {[]string{"app.go:12", "pkg/a.go#Foo", "src/deep/x.ts:3-9"}, true},
		"ticks and slashes":     {[]string{"`app.go`", "/pkg/a.go", "./src/"}, true},
		"only words":            {[]string{"Clock", "the parser", ""}, true},
		"words and a path":      {[]string{"Clock", "app.go"}, false},
		"a file yet to be made": {[]string{"Dockerfile"}, false},
		"a directory's name":    {[]string{"pkg"}, false},
		"a narrower glob":       {[]string{"src/*.ts", "app.go", "pkg/"}, false},
	} {
		got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir, ScopeFiles: c.list, StartCommit: "main"}).Failure
		if (got == "") != c.pass {
			t.Errorf("%s %v: failure = %q", name, c.list, got)
		}
	}
}

// A snapshot or test data that was there is a test's expectation.
func TestSmallTaskMayNotChangeTestData(t *testing.T) {
	dir := scopeRepo(t)
	gitIn(t, dir, "checkout", "-q", "main")
	edit("testdata/x.txt", "__snapshots__/a.snap")(t, dir)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "expectations")
	start := rev(t, dir, "HEAD")
	gitIn(t, dir, "checkout", "-q", "-B", "orch/T-1")
	write(t, filepath.Join(dir, "testdata", "x.txt"), "other\n")
	write(t, filepath.Join(dir, "__snapshots__", "a.snap"), "other\n")
	gitIn(t, dir, "commit", "-qam", "work")
	got := smallTask(t, verify.Verifier{Base: "main"}, dir, start, "app.go")
	for _, f := range []string{"`testdata/x.txt`", "`__snapshots__/a.snap`"} {
		if !strings.Contains(got, f) {
			t.Errorf("failure %q does not name %s", got, f)
		}
	}
}

// The engine verifies at the top of the worktree, and a project below the
// repository lists its files from its own root.
func TestSmallTaskInAProjectBelowTheRepository(t *testing.T) {
	dir := scopeRepo(t)
	write(t, filepath.Join(dir, "svc", "keep"), "x\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "the project")
	start := rev(t, dir, "HEAD")
	edit("svc/src/x.ts", "svc/.orch/knowledge/a.md", "go.sum", "svc/[id]/page.tsx")(t, dir)
	gitIn(t, dir, "add", "-A", "-f")
	gitIn(t, dir, "commit", "-qm", "work")
	v := verify.Verifier{Base: "main", Root: filepath.Join(dir, "svc")}

	if got := smallTask(t, v, dir, start, "src/x.ts", "[id]/page.tsx"); got != "" {
		t.Errorf("paths from the project's root: %s", got)
	}
	if got := smallTask(t, v, dir, start, "svc/src/x.ts", "svc/[id]/page.tsx"); got != "" {
		t.Errorf("paths from the repository's root: %s", got)
	}
	if got := smallTask(t, v, dir, start, "src/x.ts"); !strings.Contains(got, "`svc/[id]/page.tsx`") {
		t.Errorf("failure %q does not name the file off the list", got)
	}
}

// Only what came after the task's start commit, on its own line of commits,
// is the task's: not what the base or a dependency brought.
func TestSmallTaskCountsOnlyItsOwnCommits(t *testing.T) {
	v := verify.Verifier{Base: "main"}
	commit := func(t *testing.T, dir, file string) {
		t.Helper()
		edit(file)(t, dir)
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-qm", file)
	}

	t.Run("a stale origin", func(t *testing.T) {
		dir := scopeRepo(t)
		gitIn(t, dir, "checkout", "-q", "main")
		gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
		commit(t, dir, "other.go") // another task landed here, not pushed
		start := rev(t, dir, "HEAD")
		gitIn(t, dir, "checkout", "-q", "-B", "orch/T-1")
		commit(t, dir, "app.go")
		if got := smallTask(t, v, dir, start, "app.go"); got != "" {
			t.Errorf("failed: %s", got)
		}
	})

	t.Run("the base merged in later", func(t *testing.T) {
		dir := scopeRepo(t)
		start := rev(t, dir, "HEAD")
		commit(t, dir, "app.go")
		gitIn(t, dir, "checkout", "-q", "main")
		commit(t, dir, "other.go")
		gitIn(t, dir, "checkout", "-q", "orch/T-1")
		gitIn(t, dir, "merge", "-q", "--no-ff", "--no-edit", "main")
		gitIn(t, dir, "update-ref", "refs/heads/main", start) // a base read before it moved
		if got := smallTask(t, v, dir, start, "app.go"); got != "" {
			t.Errorf("failed: %s", got)
		}
		commit(t, dir, "pkg/a.go")
		if got := smallTask(t, v, dir, start, "app.go"); !strings.Contains(got, "`pkg/a.go`") || strings.Contains(got, "other.go") {
			t.Errorf("failure = %q, want pkg/a.go alone", got)
		}
	})

	t.Run("no start commit", func(t *testing.T) {
		dir := scopeRepo(t)
		commit(t, dir, "other.go")
		if got := smallTask(t, v, dir, "", "app.go"); got != "" {
			t.Errorf("failed without knowing where the work starts: %s", got)
		}
	})
}

// A history rewritten under the task no longer says which commits are its own.
func TestSmallTaskWithARewrittenHistory(t *testing.T) {
	v := verify.Verifier{Base: "main"}
	commit := func(t *testing.T, dir, file string) {
		t.Helper()
		edit(file)(t, dir)
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-qm", file)
	}

	t.Run("a dependency squashed into the work", func(t *testing.T) {
		dir := scopeRepo(t)
		gitIn(t, dir, "checkout", "-q", "-b", "orch/T-0", "main")
		commit(t, dir, "other.go")
		gitIn(t, dir, "checkout", "-q", "orch/T-1")
		gitIn(t, dir, "merge", "-q", "--no-ff", "--no-edit", "orch/T-0")
		start := rev(t, dir, "HEAD")
		commit(t, dir, "app.go")
		gitIn(t, dir, "reset", "-q", "--soft", "main")
		gitIn(t, dir, "commit", "-qm", "squashed")
		res := scoped(t, v, dir, contract.VerifyRequest{StartCommit: start, ScopeFiles: []string{"app.go"}})
		if res.Failure != "" {
			t.Errorf("failed: %s", res.Failure)
		}
		if !strings.HasPrefix(res.ScopeUnchecked, "the file list was not checked: ") {
			t.Errorf("unchecked = %q", res.ScopeUnchecked)
		}
	})

	t.Run("rebased on a local base ahead of origin", func(t *testing.T) {
		dir := scopeRepo(t)
		start := rev(t, dir, "HEAD")
		commit(t, dir, "app.go")
		gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "main")
		gitIn(t, dir, "checkout", "-q", "main")
		commit(t, dir, "other.go") // landed here, not pushed
		gitIn(t, dir, "checkout", "-q", "orch/T-1")
		gitIn(t, dir, "rebase", "-q", "main")
		if got := smallTask(t, v, dir, start, "app.go"); got != "" {
			t.Errorf("failed: %s", got)
		}
		commit(t, dir, "pkg/a.go")
		if got := smallTask(t, v, dir, start, "app.go"); !strings.Contains(got, "`pkg/a.go`") || strings.Contains(got, "other.go") {
			t.Errorf("failure = %q, want pkg/a.go alone", got)
		}
	})
}

// The worktree and the commits as orch makes and records them: a dependency
// whose pull request is open, then a retry that goes on over the branch.
func TestSmallTaskDoesNotOwnADependency(t *testing.T) {
	dir := scopeRepo(t)
	gitIn(t, dir, "checkout", "-q", "-b", "orch/T-0", "main")
	edit("other.go")(t, dir)
	gitIn(t, dir, "commit", "-qam", "dependency")
	gitIn(t, dir, "checkout", "-q", "main")

	m := worktree.NewManager(dir, false)
	wt, _, err := m.Create("T-1", "main", "T-0")
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		base, start := m.Commits("T-1")
		got := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main", Root: dir}.
			Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: wt, ScopeFiles: []string{"app.go"},
				BaseCommit: base, StartCommit: start}).Failure
		if got != "" {
			t.Errorf("%s: %s", when, got)
		}
	}
	edit("app.go")(t, wt)
	gitIn(t, wt, "commit", "-qam", "work")
	check("first attempt")

	if _, found, err := m.Continue("T-1", "main", nil); err != nil || !found {
		t.Fatalf("continue: %v %v", found, err)
	}
	check("going on over the branch")
}

func smallTask(t *testing.T, v verify.Verifier, dir, start string, list ...string) string {
	t.Helper()
	v.Cfg = config.Verify{Commands: []string{"true"}, TimeoutS: 10}
	return v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir, ScopeFiles: list, StartCommit: start}).Failure
}

func rev(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", name) // #nosec G204 -- this test's own fixed git subcommand.
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// The agent can point the base's name at its own work, or fake its history
// with a replace ref: neither hides a file.
func TestSmallTaskRefsDoNotHideAFile(t *testing.T) {
	for name, hide := range map[string][]string{
		"the base's branch moved onto the work": {"update-ref", "refs/heads/main", "HEAD"},
		"a replace ref that cuts the history":   {"replace", "--graft", "HEAD"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := scopeRepo(t)
			start := rev(t, dir, "HEAD")
			edit("other.go")(t, dir)
			gitIn(t, dir, "commit", "-qam", "work")
			gitIn(t, dir, hide...)
			res := scoped(t, verify.Verifier{Base: "main"}, dir,
				contract.VerifyRequest{BaseCommit: start, StartCommit: start, ScopeFiles: []string{"app.go"}})
			if !strings.Contains(res.Failure, "`other.go`") {
				t.Errorf("failure = %q, unchecked = %q", res.Failure, res.ScopeUnchecked)
			}
		})
	}
}

func scoped(t *testing.T, v verify.Verifier, dir string, req contract.VerifyRequest) contract.VerifyResult {
	t.Helper()
	v.Cfg = config.Verify{Commands: []string{"true"}, TimeoutS: 10}
	req.TaskID, req.Dir = "T-1", dir
	return v.Verify(context.Background(), req)
}
