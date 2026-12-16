package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// gitT is a GitService called the way the desktop's tests did before the move:
// no context, a root. Everything else (run, now, tokens, gitCtx) is the
// service's own.
type gitT struct{ *GitService }

func (g gitT) Status(root string) workspace.GitStatus {
	return g.GitService.Status(context.Background(), root)
}

func (g gitT) Diff(root, rel string, staged bool, lines int) (workspace.GitDiff, error) {
	return g.GitService.Diff(context.Background(), root, rel, staged, lines)
}

func (g gitT) Stage(root string, paths []string) error {
	return g.GitService.Stage(context.Background(), root, paths)
}

func (g gitT) Unstage(root string, paths []string) error {
	return g.GitService.Unstage(context.Background(), root, paths)
}

func (g gitT) StageAll(root string) error { return g.GitService.StageAll(context.Background(), root) }

func (g gitT) UnstageAll(root string) error {
	return g.GitService.UnstageAll(context.Background(), root)
}

func (g gitT) StageHunk(root, rel string, idx int, hash string, lines int) error {
	return g.GitService.StageHunk(context.Background(), root, rel, idx, hash, lines)
}

func (g gitT) UnstageHunk(root, rel string, idx int, hash string, lines int) error {
	return g.GitService.UnstageHunk(context.Background(), root, rel, idx, hash, lines)
}

func (g gitT) PrepareDiscard(root, rel string) (workspace.DiscardFacts, error) {
	return g.GitService.PrepareDiscard(context.Background(), root, rel)
}

func (g gitT) Discard(root, rel, token string) error {
	return g.GitService.Discard(context.Background(), root, rel, token)
}

func (g gitT) Commit(root, message string) workspace.GitCommitResult {
	return g.GitService.Commit(context.Background(), root, message)
}

// testTrash is where the tests' Trash puts what it is given; useTrash sets it.
var testTrash string

// useTrash points the Trash of every gitT at a fresh folder for the test.
func useTrash(t *testing.T) string {
	t.Helper()
	testTrash = t.TempDir()
	t.Cleanup(func() { testTrash = "" })
	return testTrash
}

// newGitT is a GitService over roots (nil admits nothing), with a Trash that
// moves a file into testTrash, as the desktop's does into the system one.
func newGitT(roots Roots) gitT {
	return gitT{NewGit(GitOptions{
		Admit: func(ctx context.Context, root string) (*os.Root, error) { return Admit(ctx, roots, root) },
		Trash: func(root, rel string) error {
			if testTrash == "" {
				return errors.New("no test Trash")
			}
			return os.Rename(filepath.Join(root, rel), filepath.Join(testTrash, filepath.Base(rel)))
		},
		TrashReady: func() error { return nil },
	})}
}

// ---- pure parsers ----

func z(recs ...string) []byte { return []byte(strings.Join(recs, "\x00") + "\x00") }

const nh = "N... 100644 100644 100644 1111111111111111111111111111111111111111 2222222222222222222222222222222222222222"

func TestParseStatusV2(t *testing.T) {
	t.Run("branch, ahead/behind, both sides of one file", func(t *testing.T) {
		st := parseStatusV2(z(
			"# branch.oid 0123456789abcdef0123456789abcdef01234567", "# branch.head main",
			"# branch.upstream origin/main", "# branch.ab +2 -1",
			"1 MM "+nh+" src/a.go",
			"1 .D "+nh+" gone.txt",
			"1 A. "+nh+" new.txt",
			"1 .T "+nh+" link",
			"? loose.txt", "! ignored.log",
		), false)
		if st.Branch != "main" || st.Detached || st.Head != "0123456" || !st.HasCommits || st.Ahead != 2 || st.Behind != 1 {
			t.Errorf("header = %+v", st)
		}
		want := func(l []workspace.GitChange, i int, p, s string, staged bool) {
			t.Helper()
			if i >= len(l) || l[i].Path != p || l[i].Status != s || l[i].Staged != staged {
				t.Errorf("entry %d = %+v; want %s %s staged=%v", i, l, p, s, staged)
			}
		}
		want(st.Staged, 0, "src/a.go", "modified", true)
		want(st.Staged, 1, "new.txt", "added", true)
		want(st.Changes, 0, "src/a.go", "modified", false)
		want(st.Changes, 1, "gone.txt", "deleted", false)
		want(st.Changes, 2, "link", "typechange", false)
		want(st.Untracked, 0, "loose.txt", "untracked", false)
		if len(st.Staged) != 2 || len(st.Changes) != 3 || len(st.Untracked) != 1 || len(st.Conflicted) != 0 {
			t.Errorf("counts = %d/%d/%d/%d; ignored files must not show", len(st.Staged), len(st.Changes), len(st.Untracked), len(st.Conflicted))
		}
	})
	t.Run("a rename carries its old path from the next record", func(t *testing.T) {
		st := parseStatusV2(z("2 R. "+nh+" R100 new name.txt", "old name.txt", "? after.txt"), false)
		if len(st.Staged) != 1 || st.Staged[0].Path != "new name.txt" || st.Staged[0].OrigPath != "old name.txt" || st.Staged[0].Status != "renamed" {
			t.Errorf("staged = %+v", st.Staged)
		}
		if len(st.Untracked) != 1 || st.Untracked[0].Path != "after.txt" {
			t.Errorf("the old path was read as a record of its own: %+v", st.Untracked)
		}
	})
	t.Run("spaces, unicode and a newline in a name survive -z", func(t *testing.T) {
		st := parseStatusV2(z("1 .M "+nh+" dir with space/ñandú 日本.txt", "? a\nb.txt"), false)
		if st.Changes[0].Path != "dir with space/ñandú 日本.txt" || st.Untracked[0].Path != "a\nb.txt" {
			t.Errorf("paths = %q %q", st.Changes[0].Path, st.Untracked[0].Path)
		}
	})
	t.Run("a submodule with changes is one modified entry", func(t *testing.T) {
		st := parseStatusV2(z("1 .M SC.. 160000 160000 160000 1111111111111111111111111111111111111111 1111111111111111111111111111111111111111 libs/sub"), false)
		if len(st.Changes) != 1 || st.Changes[0].Path != "libs/sub" {
			t.Errorf("changes = %+v", st.Changes)
		}
	})
	t.Run("a conflict is listed as conflicted and nowhere else", func(t *testing.T) {
		st := parseStatusV2(z("u UU N... 100644 100644 100644 100644 1111111111111111111111111111111111111111 2222222222222222222222222222222222222222 3333333333333333333333333333333333333333 both.txt"), false)
		if len(st.Conflicted) != 1 || st.Conflicted[0].Path != "both.txt" || st.Conflicted[0].Status != "conflicted" || len(st.Staged)+len(st.Changes) != 0 {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("no commits yet, and a detached HEAD", func(t *testing.T) {
		st := parseStatusV2(z("# branch.oid (initial)", "# branch.head main", "? a"), false)
		if st.HasCommits || st.Head != "" || st.Branch != "main" {
			t.Errorf("unborn = %+v", st)
		}
		st = parseStatusV2(z("# branch.oid abcdef0123456789abcdef0123456789abcdef01", "# branch.head (detached)"), false)
		if !st.Detached || st.Branch != "" || st.Head != "abcdef0" {
			t.Errorf("detached = %+v", st)
		}
	})
	t.Run("untracked entries are capped, and cut output drops its partial last record", func(t *testing.T) {
		var recs []string
		for i := 0; i < maxUntracked+10; i++ {
			recs = append(recs, "? f"+strings.Repeat("x", i%3)+"/"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676)))
		}
		st := parseStatusV2(z(recs...), false)
		if len(st.Untracked) != maxUntracked || !st.Truncated {
			t.Errorf("untracked = %d truncated=%v", len(st.Untracked), st.Truncated)
		}
		st = parseStatusV2([]byte("? one\x00? tw"), true)
		if len(st.Untracked) != 1 || !st.Truncated {
			t.Errorf("capped output: %+v", st)
		}
	})
}

func TestParseUnifiedDiff(t *testing.T) {
	two := "diff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@ func x\n a\n-b\n+B\n c\n@@ -10,2 +10,3 @@\n j\n+k\n l\n"
	h, hunks, bin, trunc := parseUnifiedDiff(two, 100)
	if bin || trunc || len(hunks) != 2 || !strings.HasSuffix(h, "+++ b/f\n") {
		t.Fatalf("header=%q hunks=%d bin=%v trunc=%v", h, len(hunks), bin, trunc)
	}
	h0 := hunks[0]
	if h0.OldStart != 1 || h0.OldLines != 3 || h0.NewStart != 1 || h0.NewLines != 3 || h0.Header != "@@ -1,3 +1,3 @@ func x" {
		t.Errorf("hunk 0 = %+v", h0)
	}
	got := []workspace.GitLine{{Kind: "context", OldNo: 1, NewNo: 1, Text: "a"}, {Kind: "del", OldNo: 2, NewNo: 0, Text: "b"}, {Kind: "add", OldNo: 0, NewNo: 2, Text: "B"}, {Kind: "context", OldNo: 3, NewNo: 3, Text: "c"}}
	if !slices.Equal(h0.Lines, got) {
		t.Errorf("lines = %+v", h0.Lines)
	}
	if hunks[1].OldStart != 10 || hunks[1].Lines[1] != (workspace.GitLine{Kind: "add", OldNo: 0, NewNo: 11, Text: "k"}) || hunks[1].Lines[2].OldNo != 11 || hunks[1].Lines[2].NewNo != 12 {
		t.Errorf("hunk 1 = %+v", hunks[1])
	}
	if hunks[0].Raw+hunks[1].Raw != two[len(h):] {
		t.Errorf("raw hunks do not add up to the diff body: %q", hunks[0].Raw)
	}

	t.Run("no newline at end of file, and counts omitted mean 1", func(t *testing.T) {
		_, hs, _, _ := parseUnifiedDiff("--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n", 100)
		if hs[0].OldLines != 1 || hs[0].NewLines != 1 || len(hs[0].Lines) != 4 || hs[0].Lines[1].Kind != "meta" || hs[0].Lines[1].Text != "\\ No newline at end of file" || hs[0].Lines[1].OldNo != 0 {
			t.Errorf("hunk = %+v", hs[0])
		}
	})
	t.Run("a mode-only change has a header and no hunks", func(t *testing.T) {
		h, hs, bin, _ := parseUnifiedDiff("diff --git a/x.sh b/x.sh\nold mode 100644\nnew mode 100755\n", 100)
		if len(hs) != 0 || bin || !strings.Contains(h, "new mode 100755") {
			t.Errorf("h=%q hs=%v", h, hs)
		}
	})
	t.Run("a rename with edits", func(t *testing.T) {
		h, hs, _, _ := parseUnifiedDiff("diff --git a/o b/n\nsimilarity index 80%\nrename from o\nrename to n\nindex 1..2 100644\n--- a/o\n+++ b/n\n@@ -1 +1 @@\n-x\n+y\n", 100)
		if !strings.Contains(h, "rename from o") || len(hs) != 1 {
			t.Errorf("h=%q hs=%v", h, hs)
		}
	})
	t.Run("binary", func(t *testing.T) {
		_, hs, bin, _ := parseUnifiedDiff("diff --git a/i.png b/i.png\nindex 1..2 100644\nBinary files a/i.png and b/i.png differ\n", 100)
		if !bin || len(hs) != 0 {
			t.Errorf("bin=%v hs=%v", bin, hs)
		}
	})
	t.Run("unicode and CRLF are kept as they are", func(t *testing.T) {
		_, hs, _, _ := parseUnifiedDiff("@@ -1 +1 @@\n-ñandú\r\n+日本\r\n", 100)
		if hs[0].Lines[0].Text != "ñandú\r" || hs[0].Lines[1].Text != "日本\r" {
			t.Errorf("lines = %+v", hs[0].Lines)
		}
	})
	t.Run("a content line that looks like a header stays content", func(t *testing.T) {
		_, hs, _, _ := parseUnifiedDiff("@@ -1,2 +1,2 @@\n-@@ -1 +1 @@\n+--- a/x\n ok\n", 100)
		if len(hs) != 1 || len(hs[0].Lines) != 3 {
			t.Errorf("hunks = %+v", hs)
		}
	})
	t.Run("a hunk is cut at the line cap", func(t *testing.T) {
		body := "@@ -1,5 +1,5 @@\n a\n b\n c\n d\n e\n"
		_, hs, _, trunc := parseUnifiedDiff(body, 3)
		if !trunc || len(hs[0].Lines) != 3 {
			t.Errorf("trunc=%v lines=%d", trunc, len(hs[0].Lines))
		}
	})
}

func TestCheckGitArgs(t *testing.T) {
	ok := [][]string{
		{"status", "--porcelain=v2"}, {"add", "-A"}, {"add", "--", "-all"}, {"restore", "--staged", "--", "-f"},
		{"restore", "--worktree", "--", "a"}, {"reset", "-q", "--mixed"}, {"rm", "--cached", "-r", "--", "a"},
		{"commit", "--quiet", "--cleanup=verbatim", "-F", "-"}, {"apply", "--cached", "-R", "-"}, {"log", "-1"},
	}
	for _, a := range ok {
		if err := checkGitArgs(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	bad := [][]string{
		{"reset", "--hard"}, {"reset", "-q"}, {"reset", "--soft"}, {"reset", "--mixed", "--hard"}, {"clean", "-fd"}, {"checkout", "--", "."},
		{"push", "--force"}, {"push"}, {"stash"}, {"rebase"}, {"rm", "-r", "a"}, {"restore", "a"}, {"restore", "--source=HEAD", "--worktree", "a"},
		{"commit", "--amend", "-F", "-"}, {"commit", "-a", "-m", "x"}, {"commit", "--no-verify", "-F", "-"}, {"commit", "-n"},
		{"commit", "--allow-empty", "-F", "-"}, {"add", "--force", "a"}, {"add", "-f", "a"}, {"fetch"}, {}, {"config", "user.name", "x"},
	}
	for _, a := range bad {
		if err := checkGitArgs(a); err == nil {
			t.Errorf("%v was allowed", a)
		}
	}
}

func TestGitEnv(t *testing.T) {
	env := gitEnv([]string{"PATH=/bin", "GIT_DIR=/x", "GIT_EXTERNAL_DIFF=/evil", "GIT_PAGER=less", "GIT_INDEX_FILE=/i", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=me", "LC_ALL=fr_FR", "HOME=/h"})
	have := strings.Join(env, "\n")
	for _, bad := range []string{"GIT_DIR", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_INDEX_FILE", "fr_FR"} {
		if strings.Contains(have, bad) {
			t.Errorf("%s kept in %v", bad, env)
		}
	}
	for _, good := range []string{"PATH=/bin", "HOME=/h", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=me", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"} {
		if !slices.Contains(env, good) {
			t.Errorf("%s missing from %v", good, env)
		}
	}
}

func TestGitRelPath(t *testing.T) {
	for _, bad := range []string{"", "--flag", "-x", "../x", "a/../../x", "/abs/path", "a\x00b", ".git/config", ".GIT/hooks/pre-commit", "."} {
		if _, err := gitRelPath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for in, want := range map[string]string{"a/b.go": "a/b.go", "./a//b": "a/b", "dir/-x": "dir/-x", "a b/ñ.txt": "a b/ñ.txt", ".gitignore": ".gitignore"} {
		if got, err := gitRelPath(in); err != nil || got != want {
			t.Errorf("gitRelPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestHookTail(t *testing.T) {
	got := hookTail([]byte("lint failed\nAPI_TOKEN=abcd1234 and Authorization: Bearer xyz\n"))
	if strings.Contains(got, "abcd1234") || strings.Contains(got, "xyz") || !strings.Contains(got, "lint failed") {
		t.Errorf("tail = %q", got)
	}
	long := strings.Repeat("line of output\n", 1000)
	if got := hookTail([]byte(long)); len(got) > 4096 || !strings.HasPrefix(got, "line of output") {
		t.Errorf("tail is %d bytes, starts %q", len(got), got[:20])
	}
}

// ---- real git, in throwaway repositories ----

// repo is a temporary repository whose folder is one the app knows about. The
// whole environment is isolated: no global or system git config, a temporary
// HOME, no prompts, nothing from the network.
type gitRepo struct {
	t    *testing.T
	g    gitT
	root string
	log  *argvLog
}

type argvLog struct {
	mu    sync.Mutex
	calls [][]string
}

func (l *argvLog) add(a []string) {
	l.mu.Lock()
	l.calls = append(l.calls, slices.Clone(a))
	l.mu.Unlock()
}

// isolateGit (worktrees_test.go) gives a test an empty HOME and global git
// config: the pattern of desktop/git_test.go, shared by both files.

func newGitRepo(t *testing.T, commit bool) *gitRepo {
	t.Helper()
	isolateGit(t)
	root := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	g := newGitT(fixedRoots(nil, []string{root}))
	log := &argvLog{}
	inner := g.run
	g.run = func(ctx context.Context, c gitCall) (gitOut, error) {
		log.add(c.Args)
		return inner(ctx, c)
	}
	r := &gitRepo{t: t, g: g, root: root, log: log}
	r.sh("init", "-q", "-b", "main")
	r.sh("config", "user.name", "Test")
	r.sh("config", "user.email", "test@example.com")
	r.sh("config", "commit.gpgsign", "false")
	if commit {
		r.put("README.md", "# hi\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "init")
	}
	return r
}

// run runs git in the repo for the test's setup and returns its output and error.
func (r *gitRepo) run(args ...string) (string, error) {
	cmd := exec.Command("git", args...) // #nosec G204 -- git with this test's own arguments
	cmd.Dir = r.root
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *gitRepo) sh(args ...string) string {
	r.t.Helper()
	out, err := r.run(args...)
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (r *gitRepo) put(rel, body string) {
	r.t.Helper()
	full := filepath.Join(r.root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *gitRepo) read(rel string) string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.root, rel)) // #nosec G304 -- t.TempDir()
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

func (r *gitRepo) status() workspace.GitStatus {
	r.t.Helper()
	r.g.invalidate(r.root)
	st := r.g.Status(r.root)
	if st.Error != "" {
		r.t.Fatalf("Status: %s", st.Error)
	}
	return st
}

func paths(l []workspace.GitChange) []string {
	out := []string{}
	for _, c := range l {
		out = append(out, c.Path)
	}
	return out
}

func TestGitStatusStates(t *testing.T) {
	t.Run("not a repository is calm: no error", func(t *testing.T) {
		isolateGit(t)
		dir := t.TempDir()
		st := newGitT(fixedRoots(nil, []string{dir})).Status(dir)
		if st.IsRepo || st.Error != "" {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("a folder that was not added is refused", func(t *testing.T) {
		r := newGitRepo(t, true)
		if st := r.g.Status(t.TempDir()); st.Error == "" || st.IsRepo {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("no commits yet: files are untracked or added, and the branch is named", func(t *testing.T) {
		r := newGitRepo(t, false)
		r.put("a.txt", "a\n")
		r.put("b.txt", "b\n")
		r.sh("add", "a.txt")
		st := r.status()
		if !st.IsRepo || st.HasCommits || st.Branch != "main" || st.Head != "" {
			t.Errorf("header = %+v", st)
		}
		if !slices.Equal(paths(st.Staged), []string{"a.txt"}) || st.Staged[0].Status != "added" || !slices.Equal(paths(st.Untracked), []string{"b.txt"}) {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("modified, deleted, renamed, untracked, in both lists when both", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("m.txt", "1\n")
		r.put("d.txt", "1\n")
		r.put("old name.txt", "same content here\nmore\nlines\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "more")
		r.put("m.txt", "2\n")
		r.sh("add", "m.txt")
		r.put("m.txt", "3\n")
		if err := os.Remove(filepath.Join(r.root, "d.txt")); err != nil {
			t.Fatal(err)
		}
		r.sh("mv", "old name.txt", "ñew name.txt")
		r.put("untr/ünï.txt", "x\n")
		st := r.status()
		if len(st.Staged) != 2 || st.Staged[0].Path != "m.txt" || st.Staged[1].Path != "ñew name.txt" || st.Staged[1].Status != "renamed" || st.Staged[1].OrigPath != "old name.txt" {
			t.Errorf("staged = %+v", st.Staged)
		}
		if !slices.Equal(paths(st.Changes), []string{"d.txt", "m.txt"}) || st.Changes[0].Status != "deleted" {
			t.Errorf("changes = %+v", st.Changes)
		}
		if !slices.Equal(paths(st.Untracked), []string{"untr/ünï.txt"}) {
			t.Errorf("untracked = %+v", st.Untracked)
		}
		if st.Head == "" || !st.HasCommits {
			t.Errorf("head = %q", st.Head)
		}
	})
	t.Run("ignored files do not show", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put(".gitignore", "*.log\n")
		r.put("x.log", "x")
		st := r.status()
		if !slices.Equal(paths(st.Untracked), []string{".gitignore"}) {
			t.Errorf("untracked = %+v", st.Untracked)
		}
	})
	t.Run("detached HEAD", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.sh("checkout", "-q", "--detach")
		st := r.status()
		if !st.Detached || st.Branch != "" || len(st.Head) != 7 {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("a merge conflict", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("c.txt", "base\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "c")
		r.sh("checkout", "-q", "-b", "other")
		r.put("c.txt", "other\n")
		r.sh("commit", "-qam", "other")
		r.sh("checkout", "-q", "main")
		r.put("c.txt", "main\n")
		r.sh("commit", "-qam", "main")
		_, _ = r.run("merge", "other") // conflicts: exits 1
		st := r.status()
		if !slices.Equal(paths(st.Conflicted), []string{"c.txt"}) || len(st.Changes) != 0 {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("ahead and behind a local upstream", func(t *testing.T) {
		r := newGitRepo(t, true)
		bare := filepath.Join(t.TempDir(), "up.git")
		if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil { // #nosec G204 -- git init on a temp dir this test made
			t.Fatalf("%v %s", err, out)
		}
		r.sh("remote", "add", "origin", bare)
		r.sh("push", "-q", "-u", "origin", "main")
		r.put("x.txt", "x\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "ahead")
		if st := r.status(); st.Ahead != 1 || st.Behind != 0 {
			t.Errorf("ahead/behind = %d/%d", st.Ahead, st.Behind)
		}
	})
}

func TestGitStatusIsDebounced(t *testing.T) {
	r := newGitRepo(t, true)
	now := time.Now()
	r.g.now = func() time.Time { return now }
	r.g.invalidate(r.root)
	count := func() int {
		n := 0
		for _, c := range r.log.calls {
			if slices.Contains(c, "status") {
				n++
			}
		}
		return n
	}
	before := count()
	for i := 0; i < 5; i++ {
		r.g.Status(r.root)
	}
	if n := count() - before; n != 1 {
		t.Errorf("5 quick calls ran git %d times; want 1", n)
	}
	now = now.Add(time.Second)
	r.g.Status(r.root)
	if n := count() - before; n != 2 {
		t.Errorf("after the window: %d runs; want 2", n)
	}
	r.put("n.txt", "n")
	if err := r.g.Stage(r.root, []string{"n.txt"}); err != nil {
		t.Fatal(err)
	}
	if st := r.g.Status(r.root); len(st.Staged) != 1 {
		t.Errorf("a write must drop the cached status: %+v", st)
	}
}

func TestGitDiff(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("f.txt", "one\ntwo\nthree\n")
	r.put("gone.txt", "bye\n")
	r.put("rn.txt", strings.Repeat("some line of text\n", 10))
	r.put("bin.dat", "a\x00b")
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "files")

	r.put("f.txt", "one\nTWO\nthree\nfour")
	d, err := r.g.Diff(r.root, "f.txt", false, 3)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "modified" || d.Staged || len(d.Hunks) != 1 || d.DiffHash == "" || d.Added != 2 || d.Deleted != 1 {
		t.Fatalf("modified diff = %+v", d)
	}
	lines := d.Hunks[0].Lines
	if last := lines[len(lines)-1]; last.Kind != "meta" || !strings.Contains(last.Text, "No newline") {
		t.Errorf("last line = %+v", last)
	}
	if !strings.HasPrefix(d.PatchHeader, "diff --git a/f.txt b/f.txt") {
		t.Errorf("patch header = %q", d.PatchHeader)
	}
	if again, _ := r.g.Diff(r.root, "f.txt", false, 3); again.DiffHash != d.DiffHash {
		t.Error("the same diff must hash the same")
	}
	if other, _ := r.g.Diff(r.root, "f.txt", false, 5); other.DiffHash == d.DiffHash {
		t.Error("a different context is a different diff")
	}
	if staged, err := r.g.Diff(r.root, "f.txt", true, 3); err != nil || len(staged.Hunks) != 0 {
		t.Errorf("nothing is staged: %+v %v", staged, err)
	}

	if err := os.Remove(filepath.Join(r.root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if d, err := r.g.Diff(r.root, "gone.txt", false, 3); err != nil || d.Status != "deleted" || d.Deleted != 1 || d.Added != 0 {
		t.Errorf("deleted diff = %+v %v", d, err)
	}

	r.sh("mv", "rn.txt", "renamed.txt")
	r.put("renamed.txt", strings.Repeat("some line of text\n", 10)+"extra\n")
	r.sh("add", "renamed.txt")
	if d, err := r.g.Diff(r.root, "renamed.txt", true, 3); err != nil || d.Status != "renamed" || d.OrigPath != "rn.txt" || d.Added != 1 || d.Deleted != 0 || !strings.Contains(d.PatchHeader, "rename from rn.txt") {
		t.Errorf("renamed diff = %+v %v", d, err)
	}

	r.put("new.txt", "fresh\nfile")
	if d, err := r.g.Diff(r.root, "new.txt", false, 3); err != nil || d.Status != "untracked" || d.Added != 2 || len(d.Hunks) != 1 || d.Hunks[0].Header != "@@ -0,0 +1,2 @@" || d.Hunks[0].Lines[2].Kind != "meta" {
		t.Errorf("untracked diff = %+v %v", d, err)
	}
	r.put("bin2.dat", "x\x00y")
	if d, err := r.g.Diff(r.root, "bin2.dat", false, 3); err != nil || !d.Binary || len(d.Hunks) != 0 {
		t.Errorf("untracked binary = %+v %v", d, err)
	}
	r.put("bin.dat", "changed\x00bytes")
	if d, err := r.g.Diff(r.root, "bin.dat", false, 3); err != nil || !d.Binary || len(d.Hunks) != 0 {
		t.Errorf("tracked binary = %+v %v", d, err)
	}

	r.put("big.txt", strings.Repeat("x", maxDiffBytes+10))
	if d, err := r.g.Diff(r.root, "big.txt", false, 3); err != nil || !d.TooLarge || len(d.Hunks) != 0 {
		t.Errorf("large untracked = %+v %v", d, err)
	}
	r.put("f.txt", strings.Repeat("a line that makes the diff large\n", 40000))
	if d, err := r.g.Diff(r.root, "f.txt", false, 3); err != nil || !d.TooLarge || len(d.Hunks) != 0 {
		t.Errorf("large tracked = tooLarge %v hunks %d %v", d.TooLarge, len(d.Hunks), err)
	}

	if _, err := r.g.Diff(r.root, "nope/../../x", false, 3); err == nil {
		t.Error("a path leaving the folder was accepted")
	}
	if d, err := r.g.Diff(r.root, "README.md", false, 3); err != nil || d.Status != "" || len(d.Hunks) != 0 {
		t.Errorf("unchanged file = %+v %v", d, err)
	}
}

func TestGitDiffOnUnbornBranch(t *testing.T) {
	r := newGitRepo(t, false)
	r.put("a.txt", "a\n")
	r.sh("add", "a.txt")
	d, err := r.g.Diff(r.root, "a.txt", true, 3)
	if err != nil || d.Status != "added" || d.Added != 1 || len(d.Hunks) != 1 {
		t.Errorf("staged diff on an unborn branch = %+v %v", d, err)
	}
}

func TestGitStageUnstage(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("a.txt", "a\n")
	r.put("b.txt", "b\n")
	r.put("README.md", "# changed\n")
	if err := r.g.Stage(r.root, []string{"a.txt", "README.md"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); !slices.Equal(paths(st.Staged), []string{"README.md", "a.txt"}) || !slices.Equal(paths(st.Untracked), []string{"b.txt"}) {
		t.Errorf("after Stage: %+v", st)
	}
	if err := r.g.Unstage(r.root, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); !slices.Equal(paths(st.Staged), []string{"README.md"}) || !slices.Equal(paths(st.Untracked), []string{"a.txt", "b.txt"}) {
		t.Errorf("after Unstage: %+v", st)
	}
	if r.read("a.txt") != "a\n" {
		t.Error("Unstage touched the working tree")
	}

	// A deletion is staged, and unstaged.
	if err := os.Remove(filepath.Join(r.root, "README.md")); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Stage(r.root, []string{"README.md"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 1 || st.Staged[0].Status != "deleted" || len(st.Changes) != 0 {
		t.Errorf("staged deletion: %+v", st)
	}
	if err := r.g.Unstage(r.root, []string{"README.md"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 0 || len(st.Changes) != 1 || st.Changes[0].Status != "deleted" {
		t.Errorf("unstaged deletion: %+v", st)
	}

	if err := r.g.StageAll(r.root); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 3 || len(st.Changes)+len(st.Untracked) != 0 {
		t.Errorf("after StageAll: %+v", st)
	}
	if err := r.g.UnstageAll(r.root); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 0 || len(st.Changes) != 1 || len(st.Untracked) != 2 {
		t.Errorf("after UnstageAll: %+v", st)
	}
	if r.read("b.txt") != "b\n" {
		t.Error("UnstageAll touched the working tree")
	}
}

func TestGitStageUnborn(t *testing.T) {
	r := newGitRepo(t, false)
	r.put("a.txt", "a\n")
	r.put("d/b.txt", "b\n")
	if err := r.g.Stage(r.root, []string{"a.txt", "d/b.txt"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 2 {
		t.Fatalf("staged = %+v", st.Staged)
	}
	if err := r.g.Unstage(r.root, []string{"a.txt"}); err != nil {
		t.Fatalf("Unstage before the first commit: %v", err)
	}
	if st := r.status(); !slices.Equal(paths(st.Staged), []string{"d/b.txt"}) || !slices.Equal(paths(st.Untracked), []string{"a.txt"}) {
		t.Errorf("after Unstage: %+v", st)
	}
	if err := r.g.UnstageAll(r.root); err != nil {
		t.Fatalf("UnstageAll before the first commit: %v", err)
	}
	if st := r.status(); len(st.Staged) != 0 || len(st.Untracked) != 2 || r.read("d/b.txt") != "b\n" {
		t.Errorf("after UnstageAll: %+v", st)
	}
}

func TestGitUnstageRenameTakesBothSides(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("o.txt", strings.Repeat("content line\n", 8))
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "o")
	r.sh("mv", "o.txt", "n.txt")
	if err := r.g.Unstage(r.root, []string{"n.txt"}); err != nil {
		t.Fatal(err)
	}
	st := r.status()
	if len(st.Staged) != 0 || !slices.Equal(paths(st.Changes), []string{"o.txt"}) || !slices.Equal(paths(st.Untracked), []string{"n.txt"}) {
		t.Errorf("both sides of the rename must come out of the index: %+v", st)
	}
}

func TestGitPathsAreLiteralAndContained(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("a*.txt", "star\n")
	r.put("ab.txt", "ab\n")
	if err := r.g.Stage(r.root, []string{"a*.txt"}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); !slices.Equal(paths(st.Staged), []string{"a*.txt"}) || !slices.Equal(paths(st.Untracked), []string{"ab.txt"}) {
		t.Errorf("a glob in a file name matched other files: %+v", st)
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(r.root, "esc")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := gitRelPath(".git/config"); err == nil || !strings.Contains(err.Error(), ".git") {
		t.Errorf("a path inside .git: %v", err)
	}
	for _, bad := range []string{"--flag", "-A", "../x", "/etc/passwd", "a\x00b", ".git/config", "esc/secret.txt", "esc/new.txt"} {
		if err := r.g.Stage(r.root, []string{bad}); err == nil {
			t.Errorf("Stage(%q) was accepted", bad)
		}
		if err := r.g.Unstage(r.root, []string{bad}); err == nil {
			t.Errorf("Unstage(%q) was accepted", bad)
		}
		if _, err := r.g.Diff(r.root, bad, false, 3); err == nil {
			t.Errorf("Diff(%q) was accepted", bad)
		}
		if _, err := r.g.PrepareDiscard(r.root, bad); err == nil {
			t.Errorf("PrepareDiscard(%q) was accepted", bad)
		}
	}
	// The link itself is an entry git can stage; what it points at is not read.
	if err := r.g.Stage(r.root, []string{"esc"}); err != nil {
		t.Errorf("the symlink itself: %v", err)
	}
	if err := r.g.Stage(r.root, nil); err == nil {
		t.Error("an empty list was accepted")
	}
	if err := r.g.Stage(t.TempDir(), []string{"a"}); err == nil {
		t.Error("a folder that was not added was accepted")
	}
}

func TestGitHostileConfigDoesNotRun(t *testing.T) {
	r := newGitRepo(t, true)
	scripts := t.TempDir()
	marker := filepath.Join(scripts, "ran")
	script := filepath.Join(scripts, "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ran >> '"+marker+"'\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a test executable
		t.Fatal(err)
	}
	r.put("a.txt", "one\n")
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "a")
	r.sh("config", "core.fsmonitor", script)
	r.sh("config", "diff.external", script)
	r.sh("config", "diff.evil.textconv", script)
	r.put(".gitattributes", "*.txt diff=evil\n")
	r.put("a.txt", "two\n")

	// The premise: plain git does run these. Without it the test proves nothing.
	_, _ = r.run("status")
	_, _ = r.run("diff")
	if _, err := os.Stat(marker); err != nil {
		t.Skip("this git does not run the configured programs; nothing to guard against")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	r.g.invalidate(r.root)
	r.g.Status(r.root)
	if _, err := r.g.Diff(r.root, "a.txt", false, 3); err != nil {
		t.Fatal(err)
	}
	r.sh("add", "a.txt") // setup only: a write, run by the test, not by the panel
	_ = os.Remove(marker)
	if _, err := r.g.Diff(r.root, "a.txt", true, 3); err != nil {
		t.Fatal(err)
	}
	r.g.invalidate(r.root)
	r.g.Status(r.root)
	if _, err := os.Stat(marker); err == nil {
		b, _ := os.ReadFile(marker) // #nosec G304 -- t.TempDir()
		t.Fatalf("a program from the repository's config ran during a read: %s", b)
	}
}

func TestGitStageHunk(t *testing.T) {
	r := newGitRepo(t, true)
	var base []string
	for i := 1; i <= 40; i++ {
		base = append(base, "line "+strings.Repeat("x", i%3)+string(rune('a'+i%26)))
	}
	r.put("big.txt", strings.Join(base, "\n")+"\n")
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "big")
	edited := slices.Clone(base)
	edited[1] = "SECOND LINE CHANGED"
	edited[37] = "THIRTY-EIGHTH CHANGED"
	r.put("big.txt", strings.Join(edited, "\n")+"\n")

	d, err := r.g.Diff(r.root, "big.txt", false, 3)
	if err != nil || len(d.Hunks) != 2 {
		t.Fatalf("diff = %+v %v", d, err)
	}
	if err := r.g.StageHunk(r.root, "big.txt", 1, d.DiffHash, 3); err != nil {
		t.Fatal(err)
	}
	cached := r.sh("diff", "--cached", "-U0")
	if !strings.Contains(cached, "THIRTY-EIGHTH CHANGED") || strings.Contains(cached, "SECOND LINE CHANGED") {
		t.Errorf("the index must hold only the second hunk:\n%s", cached)
	}
	if work := r.sh("diff", "-U0"); !strings.Contains(work, "SECOND LINE CHANGED") || strings.Contains(work, "THIRTY-EIGHTH") {
		t.Errorf("the working tree still has the first hunk only:\n%s", work)
	}
	if r.read("big.txt") != strings.Join(edited, "\n")+"\n" {
		t.Error("StageHunk changed the working tree")
	}

	// The staged hunk comes back out.
	sd, err := r.g.Diff(r.root, "big.txt", true, 3)
	if err != nil || len(sd.Hunks) != 1 {
		t.Fatalf("staged diff = %+v %v", sd, err)
	}
	if err := r.g.UnstageHunk(r.root, "big.txt", 0, sd.DiffHash, 3); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); len(st.Staged) != 0 || len(st.Changes) != 1 {
		t.Errorf("after UnstageHunk: %+v", st)
	}

	// A stale hash is refused, and so are a wrong index and a missing hash.
	d, _ = r.g.Diff(r.root, "big.txt", false, 3)
	edited[20] = "A THIRD CHANGE"
	r.put("big.txt", strings.Join(edited, "\n")+"\n")
	if err := r.g.StageHunk(r.root, "big.txt", 0, d.DiffHash, 3); err == nil || !strings.Contains(err.Error(), "diff changed") {
		t.Errorf("a stale hash: %v", err)
	} else if code, _ := workspace.CodeOf(err); code != "git.diff_changed" {
		t.Errorf("a stale hash: code %q", code)
	}
	fresh, _ := r.g.Diff(r.root, "big.txt", false, 3)
	if err := r.g.StageHunk(r.root, "big.txt", 99, fresh.DiffHash, 3); err == nil {
		t.Error("a hunk index out of range was accepted")
	} else if code, params := workspace.CodeOf(err); code != "git.no_hunk" || params["index"] != "99" {
		t.Errorf("a hunk out of range: code %q %v", code, params)
	}
	if err := r.g.StageHunk(r.root, "big.txt", 0, "", 3); err == nil {
		t.Error("a missing hash was accepted")
	}
	if st := r.status(); len(st.Staged) != 0 {
		t.Errorf("a refused call staged something: %+v", st.Staged)
	}
	// An untracked file is staged as a whole.
	r.put("u.txt", "u\n")
	ud, _ := r.g.Diff(r.root, "u.txt", false, 3)
	if err := r.g.StageHunk(r.root, "u.txt", 0, ud.DiffHash, 3); err == nil {
		t.Error("hunk staging of an untracked file was accepted")
	} else if code, params := workspace.CodeOf(err); code != "git.whole_file_only" || params["status"] != "untracked" {
		t.Errorf("an untracked file by hunk: code %q %v", code, params)
	}
}

func TestGitDiscard(t *testing.T) {
	trash := useTrash(t)

	t.Run("a tracked file goes back to its index version, which stays", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("README.md", "# staged\n")
		r.sh("add", "README.md")
		r.put("README.md", "# staged\nplus a worktree edit\n")
		facts, err := r.g.PrepareDiscard(r.root, "README.md")
		if err != nil {
			t.Fatal(err)
		}
		if facts.Added != 1 || facts.Deleted != 0 || !strings.Contains(facts.Summary, "+1 / -0") || facts.Token == "" || facts.Path != "README.md" {
			t.Errorf("facts = %+v", facts)
		}
		if facts.SummaryCode != "git.discard.lines_lost" {
			t.Errorf("summary code = %q", facts.SummaryCode)
		}
		if r.read("README.md") != "# staged\nplus a worktree edit\n" {
			t.Fatal("PrepareDiscard changed the file")
		}
		if err := r.g.Discard(r.root, "README.md", facts.Token); err != nil {
			t.Fatal(err)
		}
		if r.read("README.md") != "# staged\n" {
			t.Errorf("file = %q", r.read("README.md"))
		}
		if st := r.status(); len(st.Staged) != 1 || len(st.Changes) != 0 {
			t.Errorf("the staged change must survive: %+v", st)
		}
	})
	t.Run("a deleted file is restored", func(t *testing.T) {
		r := newGitRepo(t, true)
		if err := os.Remove(filepath.Join(r.root, "README.md")); err != nil {
			t.Fatal(err)
		}
		facts, err := r.g.PrepareDiscard(r.root, "README.md")
		if err != nil || !strings.Contains(facts.Summary, "restored") || facts.SummaryCode != "git.discard.restore_deleted" {
			t.Fatalf("facts = %+v %v", facts, err)
		}
		if err := r.g.Discard(r.root, "README.md", facts.Token); err != nil || r.read("README.md") != "# hi\n" {
			t.Errorf("restore: %v", err)
		}
	})
	t.Run("an untracked file goes to the Trash, not away", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("sub/new.txt", "precious\n")
		facts, err := r.g.PrepareDiscard(r.root, "sub/new.txt")
		if err != nil || !strings.Contains(facts.Summary, "Trash") || facts.SummaryCode != "git.discard.untracked_to_trash" {
			t.Fatalf("facts = %+v %v", facts, err)
		}
		if err := r.g.Discard(r.root, "sub/new.txt", facts.Token); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(r.root, "sub/new.txt")); err == nil {
			t.Error("the file is still there")
		}
		if b, err := os.ReadFile(filepath.Join(trash, "new.txt")); err != nil || string(b) != "precious\n" { // #nosec G304 -- t.TempDir()
			t.Errorf("trash = %q %v", b, err)
		}
	})
	t.Run("the token rules", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("a.txt", "same\n") // same content: only the token's binding can tell the two apart
		r.put("b.txt", "same\n")
		now := time.Now()
		r.g.now = func() time.Time { return now }

		if err := r.g.Discard(r.root, "a.txt", ""); err == nil {
			t.Error("no token was accepted")
		} else if code, _ := workspace.CodeOf(err); code != "git.discard.confirmation_invalid" {
			t.Errorf("no token: code %q", code)
		}
		if err := r.g.Discard(r.root, "a.txt", "deadbeef"); err == nil {
			t.Error("an invented token was accepted")
		}
		f, _ := r.g.PrepareDiscard(r.root, "a.txt")
		if err := r.g.Discard(r.root, "b.txt", f.Token); err == nil {
			t.Error("a token for another path was accepted")
		}
		if err := r.g.Discard(r.root, "a.txt", f.Token); err == nil {
			t.Error("a token survived a failed attempt: it must be spent whatever the outcome")
		}
		f, _ = r.g.PrepareDiscard(r.root, "a.txt")
		now = now.Add(discardTokenTTL + time.Second)
		if err := r.g.Discard(r.root, "a.txt", f.Token); err == nil {
			t.Error("an expired token was accepted")
		}
		f, _ = r.g.PrepareDiscard(r.root, "a.txt")
		if err := r.g.Discard(r.root, "a.txt", f.Token); err != nil {
			t.Fatalf("a good token: %v", err)
		}
		if err := r.g.Discard(r.root, "a.txt", f.Token); err == nil {
			t.Error("a token was used twice")
		}
		// Another folder: same relative path, same token.
		other := newGitRepo(t, true)
		other.put("a.txt", "same\n")
		of, _ := other.g.PrepareDiscard(other.root, "a.txt")
		r.put("a.txt", "same\n")
		if err := r.g.Discard(r.root, "a.txt", of.Token); err == nil {
			t.Error("a token from another repository's service was accepted")
		}
		// Same service, wrong root.
		r.g.tokens["t"] = pendingDiscard{root: other.root, path: "a.txt", expires: now.Add(time.Minute)}
		if err := r.g.Discard(r.root, "a.txt", "t"); err == nil {
			t.Error("a token bound to another root was accepted")
		}
	})
	t.Run("the file changing after the dialog is refused", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("README.md", "# one edit\n")
		f, _ := r.g.PrepareDiscard(r.root, "README.md")
		r.put("README.md", "# one edit\nand a second the dialog never showed\n")
		if err := r.g.Discard(r.root, "README.md", f.Token); err == nil {
			t.Error("the discard went ahead on a file the person had not seen")
		} else if code, _ := workspace.CodeOf(err); code != "git.discard.file_changed" {
			t.Errorf("changed file: code %q", code)
		}
		if !strings.Contains(r.read("README.md"), "never showed") {
			t.Error("the file was changed anyway")
		}
	})
	t.Run("what cannot be discarded", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("staged.txt", "s\n")
		r.sh("add", "staged.txt")
		if _, err := r.g.PrepareDiscard(r.root, "staged.txt"); err == nil || !strings.Contains(err.Error(), "unstage") {
			t.Errorf("a staged-only file: %v", err)
		} else if code, _ := workspace.CodeOf(err); code != "git.discard.staged_only" {
			t.Errorf("a staged-only file: code %q", code)
		}
		if _, err := r.g.PrepareDiscard(r.root, "README.md"); err == nil {
			t.Error("an unchanged file was accepted")
		} else if code, _ := workspace.CodeOf(err); code != "git.discard.no_changes" {
			t.Errorf("an unchanged file: code %q", code)
		}
		r.put("dir/x.txt", "x")
		if _, err := r.g.PrepareDiscard(r.root, "dir"); err == nil {
			t.Error("a folder was accepted")
		}
		if _, err := r.g.PrepareDiscard(r.root, "../x"); err == nil {
			t.Error("a path outside was accepted")
		}
	})
	t.Run("a conflicted file is refused", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("c.txt", "base\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "c")
		r.sh("checkout", "-q", "-b", "other")
		r.put("c.txt", "other\n")
		r.sh("commit", "-qam", "other")
		r.sh("checkout", "-q", "main")
		r.put("c.txt", "main\n")
		r.sh("commit", "-qam", "main")
		_, _ = r.run("merge", "other")
		if _, err := r.g.PrepareDiscard(r.root, "c.txt"); err == nil || !strings.Contains(err.Error(), "conflict") {
			t.Errorf("PrepareDiscard on a conflict: %v", err)
		} else if code, _ := workspace.CodeOf(err); code != "git.file_conflicted" {
			t.Errorf("PrepareDiscard on a conflict: code %q", code)
		}
		r.g.tokens["forged"] = pendingDiscard{root: r.root, path: "c.txt", expires: time.Now().Add(time.Minute)}
		if err := r.g.Discard(r.root, "c.txt", "forged"); err == nil {
			t.Error("Discard on a conflict went ahead")
		}
		if !strings.Contains(r.read("c.txt"), "<<<<<<<") {
			t.Error("the conflicted file was touched")
		}
	})
}

// catCommit is the commit's message as stored: what follows the blank line.
func catCommit(r *gitRepo) string {
	raw := r.sh("cat-file", "commit", "HEAD")
	_, body, _ := strings.Cut(raw, "\n\n")
	return body
}

func TestGitCommit(t *testing.T) {
	t.Run("the message is stored exactly as typed, with no trailer", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("a.txt", "a\n")
		r.sh("add", "a.txt")
		msg := "feat: ünï 日本 ñandú\n\nbody line one  \n# not a comment\n\n\n  indented\nlast"
		res := r.g.Commit(r.root, "\n  \n"+msg+"\n\n  ")
		if !res.OK || res.Error != "" || res.Hash == "" || res.Summary != "feat: ünï 日本 ñandú" {
			t.Fatalf("result = %+v", res)
		}
		if got := catCommit(r); got != msg+"\n" {
			t.Errorf("stored message = %q; want %q", got, msg+"\n")
		}
		if strings.Contains(r.sh("log", "-1", "--format=%B"), "Co-Authored") || strings.Contains(catCommit(r), "Signed-off-by") {
			t.Error("a trailer was added")
		}
		if st := r.status(); len(st.Staged) != 0 {
			t.Errorf("staged after commit: %+v", st.Staged)
		}
	})
	t.Run("the message comes in on stdin, never in argv", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("a.txt", "a\n")
		r.sh("add", "a.txt")
		r.g.Commit(r.root, "SECRET-MESSAGE-TEXT")
		for _, c := range r.log.calls {
			if strings.Contains(strings.Join(c, " "), "SECRET-MESSAGE-TEXT") {
				t.Errorf("the message is in argv: %v", c)
			}
		}
	})
	t.Run("the first commit on an unborn branch", func(t *testing.T) {
		r := newGitRepo(t, false)
		r.put("a.txt", "a\n")
		if err := r.g.StageAll(r.root); err != nil {
			t.Fatal(err)
		}
		res := r.g.Commit(r.root, "first")
		if !res.OK || res.Hash == "" {
			t.Fatalf("result = %+v", res)
		}
		if !r.status().HasCommits {
			t.Error("no commit was made")
		}
	})
	t.Run("refusals: empty, nothing staged, too long, conflicts", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.put("a.txt", "a\n")
		before := r.sh("rev-parse", "HEAD")
		if res := r.g.Commit(r.root, " \n\t "); res.OK || res.Error == "" || res.ErrorCode != "git.commit.empty_message" {
			t.Errorf("empty message: %+v", res)
		}
		if res := r.g.Commit(r.root, "msg"); res.OK || !strings.Contains(res.Error, "Nothing is staged") || res.ErrorCode != "git.commit.nothing_staged" {
			t.Errorf("nothing staged: %+v", res)
		}
		r.sh("add", "a.txt")
		if res := r.g.Commit(r.root, strings.Repeat("x", maxCommitMessage+1)); res.OK || res.Error == "" || res.ErrorCode != "git.commit.too_long" || res.ErrorParams["kb"] == "" {
			t.Errorf("too long: %+v", res)
		}
		if res := r.g.Commit(r.root, "a\x00b"); res.OK || res.ErrorCode != "git.commit.nul" {
			t.Errorf("NUL: %+v", res)
		}
		if res := r.g.Commit(t.TempDir(), "msg"); res.OK {
			t.Errorf("a folder that was not added: %+v", res)
		}
		if after := r.sh("rev-parse", "HEAD"); after != before {
			t.Error("a refused commit committed")
		}
	})
	t.Run("a failing hook is reported with its output, and nothing is committed", func(t *testing.T) {
		r := newGitRepo(t, true)
		hook := filepath.Join(r.root, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'lint: 3 problems' >&2\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a test executable
			t.Fatal(err)
		}
		r.put("a.txt", "a\n")
		r.sh("add", "a.txt")
		before := r.sh("rev-parse", "HEAD")
		res := r.g.Commit(r.root, "try")
		if res.OK || !strings.Contains(res.HookOutput, "lint: 3 problems") || res.Error == "" || res.ErrorCode != "git.commit.refused" {
			t.Errorf("result = %+v", res)
		}
		if r.sh("rev-parse", "HEAD") != before {
			t.Error("the failed commit moved HEAD")
		}
		for _, c := range r.log.calls {
			if slices.Contains(c, "--no-verify") {
				t.Errorf("--no-verify in %v", c)
			}
		}
	})
	t.Run("a missing identity says how to set it and sets nothing", func(t *testing.T) {
		r := newGitRepo(t, true)
		r.sh("config", "--unset", "user.name")
		r.sh("config", "--unset", "user.email")
		t.Setenv("GIT_AUTHOR_NAME", "")
		t.Setenv("GIT_COMMITTER_NAME", "")
		r.put("a.txt", "a\n")
		r.sh("add", "a.txt")
		res := r.g.Commit(r.root, "no ident")
		if res.OK {
			t.Skip("git found an identity on its own in this environment")
		}
		if !strings.Contains(res.Error, "git config --global user.name") || res.ErrorCode != "git.commit.no_identity" {
			t.Errorf("error = %q (%q)", res.Error, res.ErrorCode)
		}
		if out, err := r.run("config", "--get", "user.name"); err == nil {
			t.Errorf("user.name was set: %q", out)
		}
	})
	t.Run("a hook's output on success is returned too", func(t *testing.T) {
		r := newGitRepo(t, true)
		hook := filepath.Join(r.root, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'checked ok'\n"), 0o700); err != nil { // #nosec G306 -- a test executable
			t.Fatal(err)
		}
		r.put("a.txt", "a\n")
		r.sh("add", "a.txt")
		if res := r.g.Commit(r.root, "ok"); !res.OK || !strings.Contains(res.HookOutput, "checked ok") {
			t.Errorf("result = %+v", res)
		}
	})
}

// Nothing a method runs may be destructive, whatever it is asked.
func TestGitNeverRunsDestructiveCommands(t *testing.T) {
	trash := useTrash(t)

	r := newGitRepo(t, false)
	r.put("a.txt", "a\n")
	_ = r.g.Status(r.root)
	_ = r.g.Stage(r.root, []string{"a.txt"})
	_ = r.g.Commit(r.root, "one")
	r.put("a.txt", "a\nb\nc\n")
	r.put("n.txt", "n\n")
	d, _ := r.g.Diff(r.root, "a.txt", false, 3)
	_ = r.g.StageHunk(r.root, "a.txt", 0, d.DiffHash, 3)
	sd, _ := r.g.Diff(r.root, "a.txt", true, 3)
	_ = r.g.UnstageHunk(r.root, "a.txt", 0, sd.DiffHash, 3)
	_ = r.g.StageAll(r.root)
	_ = r.g.UnstageAll(r.root)
	_ = r.g.Unstage(r.root, []string{"a.txt"})
	if f, err := r.g.PrepareDiscard(r.root, "a.txt"); err == nil {
		_ = r.g.Discard(r.root, "a.txt", f.Token)
	}
	if f, err := r.g.PrepareDiscard(r.root, "n.txt"); err == nil {
		_ = r.g.Discard(r.root, "n.txt", f.Token)
	}
	_ = r.g.Commit(r.root, "two")

	banned := []string{"--hard", "--merge", "--keep", "clean", "checkout", "push", "pull", "fetch", "stash", "rebase", "switch", "branch", "--force", "-f", "--no-verify", "--amend", "--allow-empty", "-a", "--all", "-fd", "config"}
	subs := map[string]bool{}
	for _, c := range r.log.calls {
		// The first non-option word after the global options is the subcommand.
		for i := 0; i < len(c); i++ {
			if c[i] == "-c" {
				i++
				continue
			}
			if strings.HasPrefix(c[i], "-") {
				continue
			}
			subs[c[i]] = true
			break
		}
		for _, a := range c {
			if slices.Contains(banned, a) {
				t.Errorf("a banned word %q in git %v", a, c)
			}
		}
		for _, must := range []string{"--no-pager", "--literal-pathspecs", "core.fsmonitor=false"} {
			if !slices.Contains(c, must) {
				t.Errorf("git %v lacks %s", c, must)
			}
		}
		if slices.Contains(c, "status") || slices.Contains(c, "diff") || slices.Contains(c, "log") {
			if !slices.Contains(c, "--no-optional-locks") || !slices.Contains(c, "diff.external=") {
				t.Errorf("a read without the read hardening: %v", c)
			}
		}
		if slices.Contains(c, "diff") && (!slices.Contains(c, "--no-ext-diff") || !slices.Contains(c, "--no-textconv")) {
			t.Errorf("a diff that may run a repository's program: %v", c)
		}
	}
	for s := range subs {
		if !gitSubcommands[s] {
			t.Errorf("unexpected subcommand %q", s)
		}
	}
	// The Trash holds the untracked file the discard moved.
	if _, err := os.Stat(filepath.Join(trash, "n.txt")); err != nil {
		t.Errorf("the untracked file did not go to the Trash: %v", err)
	}
}

func TestGitMissingIsReported(t *testing.T) {
	isolateGit(t)
	root := filepath.Join(t.TempDir(), "p")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	g := newGitT(fixedRoots(nil, []string{root}))
	g.run = func(context.Context, gitCall) (gitOut, error) { return gitOut{}, errGitMissing }
	st := g.Status(root)
	if !st.IsRepo || !st.GitMissing || !strings.Contains(st.Error, "Install") || st.ErrorCode != "git.missing" {
		t.Errorf("status = %+v", st)
	}
}

func TestRunGitCapsOutput(t *testing.T) {
	isolateGit(t)
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte(strings.Repeat("y", 100000)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runGit(context.Background(), gitCall{Dir: dir, Args: []string{"diff", "--no-index", "--", "/dev/null", "f"}, Timeout: 10 * time.Second, MaxOut: 1000})
	if err != nil || !out.Capped || len(out.Stdout) > 1000 {
		t.Errorf("capped=%v len=%d err=%v", out.Capped, len(out.Stdout), err)
	}
}

// Each of git's complaints that commitReason recognizes has its own code.
func TestCommitReasonCodes(t *testing.T) {
	for out, want := range map[string]string{
		"*** Please tell me who you are.":           "git.commit.no_identity",
		"error: gpg failed to sign the data":        "git.commit.signing_failed",
		"fatal: Unable to create '.git/index.lock'": "git.commit.index_locked",
		"lint: 3 problems":                          "git.commit.refused",
	} {
		if code, _ := workspace.CodeOf(commitReason(out)); code != want {
			t.Errorf("commitReason(%q) code = %q, want %q", out, code, want)
		}
	}
}

// ---- hardened reads (C3 of docs/arch/001): grep, ls-files, show, merge-base ----

var newReadSubcommands = []string{"grep", "ls-files", "show", "merge-base"}

// NFR-2: the allow-list is today's plus exactly the four reads.
func TestGitSubcommandsAllowList(t *testing.T) {
	want := []string{
		"status", "diff", "log", "rev-parse",
		"add", "restore", "rm", "reset", "apply", "commit",
		"grep", "ls-files", "show", "merge-base",
	}
	var have []string
	for s, ok := range gitSubcommands {
		if ok {
			have = append(have, s)
		}
	}
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		t.Errorf("gitSubcommands = %v, want %v", have, want)
	}
}

func TestCheckGitArgsReadAllowLists(t *testing.T) {
	ok := [][]string{
		{"ls-files", "--cached", "--others", "--exclude-standard", "-z"},
		{"ls-files", "-z", "--", "-weird-name"},
		{"ls-files", "--others", "--exclude-standard", "--exclude=node_modules/", "-z"},
		{"grep", "--fixed-strings", "--ignore-case", "--untracked", "-I", "--null", "--line-number", "--full-name", "--no-column", "--no-color", "--threads=4", "-f-"},
		{"grep", "-f-", "--", "-p"},
		{"grep", "--fixed-strings", "-f-", "HEAD"},
		{"show", "--no-textconv", "--no-ext-diff", "--no-color", "0123abcd:src/a.go"},
		{"show", "HEAD:-dash.txt"},
		{"merge-base", "0123abcd", "4567ef01"},
		{"merge-base", "HEAD", "main"},
	}
	for _, a := range ok {
		if err := checkGitArgs(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	bad := [][]string{
		{"ls-files", "--stage"}, {"ls-files", "--others", "--directory"},
		{"ls-files", "--others", "--exclude=*"}, {"ls-files", "--others", "--exclude-from=x"}, {"ls-files", "--others", "-x", "node_modules/"},
		{"grep", "-e", "x"}, {"grep", "-n"}, {"grep", "--threads="}, {"grep", "--threads=x"}, {"grep", "-In"}, {"grep", "--perl-regexp"},
		{"show", "--stat"}, {"show", "-s"},
		{"merge-base", "--all", "a", "b"}, {"merge-base", "--is-ancestor", "a", "b"}, {"merge-base", "--fork-point", "a"},
	}
	for _, a := range bad {
		if err := checkGitArgs(a); err == nil {
			t.Errorf("%v was allowed", a)
		}
	}
}

// recordingGit is a Git whose runner only records: a refused call never reaches it.
func recordingGit() (gitT, *argvLog) {
	g := newGitT(nil)
	log := &argvLog{}
	g.run = func(_ context.Context, c gitCall) (gitOut, error) {
		log.add(c.Args)
		return gitOut{}, nil
	}
	return g, log
}

// A subcommand outside gitSubcommands is refused through the host's Git too,
// before anything reaches the runner, whatever flags it carries and whether it
// is asked as a read or as a write (FR-26, NFR-15).
func TestLocalHostRefusesSubcommandsOutsideTheAllowList(t *testing.T) {
	h := New(Options{Roots: fixedRoots(nil, []string{t.TempDir()})})
	g, ok := h.Git().(*GitService)
	if !ok {
		t.Fatalf("the local host's Git is %T, want *GitService", h.Git())
	}
	log := &argvLog{}
	g.run = func(_ context.Context, c gitCall) (gitOut, error) {
		log.add(c.Args)
		return gitOut{}, nil
	}
	refused := [][]string{
		{"push", "origin", "main"}, {"fetch"}, {"pull"}, {"clean", "-fd"}, {"checkout", "--", "."},
		{"stash"}, {"config", "user.name", "x"}, {"branch", "-D", "main"}, {"rebase", "main"},
		{"cherry-pick", "HEAD"}, {"remote", "add", "x", "y"}, {"submodule", "update"}, {"gc"},
		{"--git-dir=/tmp/x", "status"}, {"-c", "core.pager=sh", "status"}, {""},
	}
	for _, args := range refused {
		for _, read := range []bool{true, false} {
			if _, err := g.gitCtx(context.Background(), t.TempDir(), read, gitReadTimeout, 1<<20, nil, nil, args...); err == nil {
				t.Errorf("git %q ran (read=%v)", args, read)
			}
		}
	}
	if len(log.calls) != 0 {
		t.Errorf("refused calls reached the runner: %v", log.calls)
	}
	// And the allow-list itself is what the package says it is: nothing
	// that can talk to a remote or rewrite history is in it.
	for _, sub := range []string{"push", "fetch", "pull", "clone", "checkout", "clean", "stash", "branch", "rebase", "merge", "config"} {
		if gitSubcommands[sub] {
			t.Errorf("%q is in gitSubcommands", sub)
		}
	}
}

func TestGitCtxRefusesForReads(t *testing.T) {
	g, log := recordingGit()
	ctx := context.Background()
	root := t.TempDir()
	call := func(read bool, args ...string) error {
		_, err := g.gitCtx(ctx, root, read, gitReadTimeout, 1<<20, nil, nil, args...)
		return err
	}
	writes := []string{"add", "restore", "rm", "reset", "apply", "commit", "push", "clean", "checkout", "stash", "config"}
	var denied []string
	for f := range deniedGitFlags {
		denied = append(denied, f)
	}
	slices.Sort(denied)
	explicit := [][]string{
		{"--output=x"}, {"--output", "x"}, {"-Oless"}, {"-O"}, {"--open-files-in-pager"}, {"--open-files-in-pager=less"},
		{"--no-index"}, {"--no-exclude-standard"}, {"--textconv"}, {"--ext-diff"},
		{"-f", "/etc/passwd"}, {"-f./q"}, {"-f/etc/passwd"},
	}
	for _, sub := range newReadSubcommands {
		// A write never runs as a read, and a new read never runs without the read hardening.
		for _, w := range writes {
			if err := call(true, w, "--", "a"); err == nil {
				t.Errorf("write %q ran as a read (next to %s)", w, sub)
			}
		}
		if err := call(false, sub); err == nil {
			t.Errorf("%s ran without the read hardening", sub)
		}
		for _, f := range denied {
			if err := call(true, sub, f); err == nil {
				t.Errorf("git %s %s was allowed", sub, f)
			}
		}
		for _, e := range explicit {
			if err := call(true, append([]string{sub}, e...)...); err == nil {
				t.Errorf("git %s %v was allowed", sub, e)
			}
		}
	}
	if len(log.calls) != 0 {
		t.Errorf("refused calls reached the runner: %v", log.calls)
	}
	// The explicit refusals say why, not only "not in the allow-list".
	for _, e := range []string{"--output=x", "-Oless", "--no-index", "--textconv", "--ext-diff", "-f./q"} {
		if err := checkGitArgs([]string{"grep", e}); err == nil || !strings.Contains(err.Error(), "never") {
			t.Errorf("git grep %s: %v", e, err)
		}
	}
}

// The query goes in on stdin with -f-, so "-p" is text, never a flag.
func TestGitGrepPatternOnStdin(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("flags.txt", "use git add -p to stage hunks\n")
	r.put("plain.txt", "nothing here\n")
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "files")
	out, err := r.g.gitCtx(context.Background(), r.root, true, gitReadTimeout, 1<<20, []byte("-p\n"), nil,
		"grep", "--fixed-strings", "-I", "--null", "--line-number", "--no-color", "-f-")
	if err != nil || out.Code != 0 {
		t.Fatalf("grep: code=%d err=%v stderr=%s", out.Code, err, out.Stderr)
	}
	got := string(out.Stdout)
	if !strings.Contains(got, "flags.txt\x001\x00use git add -p") || strings.Contains(got, "plain.txt") {
		t.Errorf("grep output = %q", got)
	}
	last := r.log.calls[len(r.log.calls)-1]
	if !slices.Contains(last, "--no-optional-locks") || !slices.Contains(last, "diff.external=") {
		t.Errorf("grep without the read hardening: %v", last)
	}
}

func TestGitCtxStreamsStdout(t *testing.T) {
	r := newGitRepo(t, true)
	for i := range 200 {
		r.put("dir/file-"+strconv.Itoa(i)+".txt", "x\n")
	}
	r.sh("add", ".")
	r.put("untracked.txt", "u\n")
	want := r.sh("ls-files", "--cached", "--others", "--exclude-standard", "-z")

	var got []byte
	chunks := 0
	out, err := r.g.gitCtx(context.Background(), r.root, true, gitReadTimeout, 1<<20, nil, func(p []byte) {
		chunks++
		got = append(got, p...)
	}, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil || out.Code != 0 || out.Capped {
		t.Fatalf("ls-files: code=%d capped=%v err=%v", out.Code, out.Capped, err)
	}
	if string(got) != want || chunks == 0 {
		t.Errorf("streamed %d bytes in %d chunks, want %d bytes", len(got), chunks, len(want))
	}

	got = nil
	out, err = r.g.gitCtx(context.Background(), r.root, true, gitReadTimeout, 100, nil, func(p []byte) {
		got = append(got, p...)
	}, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil || !out.Capped || len(got) > 100 || string(got) != want[:len(got)] {
		t.Errorf("capped=%v streamed=%d err=%v", out.Capped, len(got), err)
	}
}

// Cancelling the context stops git at once and leaves no process behind.
func TestGitCtxCancelKillsProcess(t *testing.T) {
	isolateGit(t)
	bin := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	script := "#!/bin/sh\necho $$ > \"$ORCH_TEST_PIDFILE\"\nexec sleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test stub
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ORCH_TEST_PIDFILE", pidFile)

	g := newGitT(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() {
		_, err := g.gitCtx(ctx, dir, true, time.Minute, 1<<20, nil, nil, "ls-files", "-z")
		done <- err
	}()
	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(deadline); {
		if b, err := os.ReadFile(pidFile); err == nil { // #nosec G304 -- t.TempDir()
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if pid == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("the stub git never started")
	}
	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("gitCtx did not return within 1s of the cancel")
	}
	t.Logf("returned %v after the cancel", time.Since(start))
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("process %d still exists after the cancel: %v", pid, err)
	}
}
