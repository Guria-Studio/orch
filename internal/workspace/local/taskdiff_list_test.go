package local

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// sh runs git in dir with an identity and fails the test on an error,
// returning its trimmed output.
func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	cmd := exec.Command("git", full...) // #nosec G204 -- the fixture's own args
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeIn(t *testing.T, dir, rel, body string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// listFixture is worktreeFixture with a bare origin and a few seed files on
// main, the task branch orch/T1 forked at the tip of main.
func listFixture(t *testing.T) (g tdG, proj, wt string) {
	t.Helper()
	roots, proj, wt := taskFixture(t)
	sh(t, proj, "branch", "-M", "main")
	body := strings.Repeat("a line of text that is long enough to be a rename\n", 20)
	writeIn(t, proj, "seed/mod.txt", "one\n")
	writeIn(t, proj, "seed/del.txt", "gone\n")
	writeIn(t, proj, "seed/old.txt", body)
	writeIn(t, proj, "seed/other.txt", "untouched\n")
	sh(t, proj, "add", "-A")
	sh(t, proj, "commit", "-q", "-m", "seed")
	origin := filepath.Join(filepath.Dir(proj), "origin.git")
	sh(t, filepath.Dir(proj), "init", "-q", "--bare", origin)
	sh(t, proj, "remote", "add", "origin", origin)
	sh(t, proj, "push", "-q", "origin", "main")
	sh(t, wt, "reset", "-q", "--hard", "main")
	return newTD(roots), proj, wt
}

func statusOf(l workspace.TaskDiffList) map[string]string {
	m := map[string]string{}
	for _, e := range l.Files {
		m[e.Path] = e.Status
	}
	return m
}

// commitTaskChanges makes A, M, D and R changes and commits them on the task branch.
func commitTaskChanges(t *testing.T, wt string) {
	t.Helper()
	writeIn(t, wt, "new.txt", "new\n")
	writeIn(t, wt, "seed/mod.txt", "two\n")
	sh(t, wt, "rm", "-q", "seed/del.txt")
	sh(t, wt, "mv", "seed/old.txt", "seed/renamed.txt")
	sh(t, wt, "add", "-A")
	sh(t, wt, "commit", "-q", "-m", "task")
}

func TestTaskDiffListUncommittedEditIsM(t *testing.T) {
	g, proj, wt := listFixture(t)
	writeIn(t, wt, "seed/mod.txt", "edited\n")
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" {
		t.Fatalf("TaskDiff: %+v", l)
	}
	if got := statusOf(l); got["seed/mod.txt"] != "M" || len(got) != 1 {
		t.Errorf("files = %v; want only seed/mod.txt M", l.Files)
	}
	if l.Source.Kind != "worktree" || l.Head != "" || l.BaseRef != "origin/main" || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(l.MergeBase) {
		t.Errorf("list = %+v; want a live worktree on origin/main with a full merge-base", l)
	}
	if want := sh(t, proj, "rev-parse", "main"); l.MergeBase != want {
		t.Errorf("MergeBase = %s; want %s", l.MergeBase, want)
	}
}

func TestTaskDiffListUntrackedIsAButIgnoredIsNot(t *testing.T) {
	g, proj, wt := listFixture(t)
	writeIn(t, wt, ".gitignore", "ignored.txt\n")
	writeIn(t, wt, "fresh.txt", "x\n")
	writeIn(t, wt, "ignored.txt", "x\n")
	writeIn(t, wt, "dir/deep.txt", "x\n")
	got := statusOf(g.TaskDiff(proj, "T1"))
	if got["fresh.txt"] != "A" || got["dir/deep.txt"] != "A" || got[".gitignore"] != "A" {
		t.Errorf("files = %v; want fresh.txt, dir/deep.txt and .gitignore as A", got)
	}
	if _, ok := got["ignored.txt"]; ok {
		t.Errorf("files = %v; ignored.txt must not be listed", got)
	}
}

func TestTaskDiffListRecreatedAfterStagedDeleteIsM(t *testing.T) {
	g, proj, wt := listFixture(t)
	sh(t, wt, "rm", "-q", "seed/mod.txt")
	writeIn(t, wt, "seed/mod.txt", "back again\n")
	got := statusOf(g.TaskDiff(proj, "T1"))
	if got["seed/mod.txt"] != "M" || len(got) != 1 {
		t.Errorf("files = %v; want only seed/mod.txt M (it exists)", got)
	}
}

func TestTaskDiffListSkipsNodeModules(t *testing.T) {
	g, proj, wt := listFixture(t)
	writeIn(t, wt, "node_modules/pkg/index.js", "x\n")
	writeIn(t, wt, "web/node_modules/pkg/index.js", "x\n")
	writeIn(t, wt, "keep.txt", "x\n")
	sh(t, wt, "add", "-f", "web/node_modules/pkg/index.js")
	got := statusOf(g.TaskDiff(proj, "T1"))
	if got["keep.txt"] != "A" || len(got) != 1 {
		t.Errorf("files = %v; want only keep.txt (node_modules is skipped, tracked or not)", got)
	}
}

func TestTaskDiffListGitFailureIsNotNotARepo(t *testing.T) {
	g, proj, wt := listFixture(t)
	// A corrupt index: commits still resolve, ls-files and diff cannot read it.
	gitDir := sh(t, wt, "rev-parse", "--absolute-git-dir")
	if err := os.WriteFile(filepath.Join(gitDir, "index"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := g.TaskDiff(proj, "T1")
	if l.ErrorCode != "git.list_failed" {
		t.Errorf("ErrorCode = %q (%s); want git.list_failed", l.ErrorCode, l.Error)
	}
}

func TestTaskDiffListAMDR(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	l := g.TaskDiff(proj, "T1")
	got := statusOf(l)
	want := map[string]string{"new.txt": "A", "seed/mod.txt": "M", "seed/del.txt": "D", "seed/renamed.txt": "R"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("files = %v; want %v", got, want)
	}
	for _, e := range l.Files {
		if e.Status == "R" && e.OldPath != "seed/old.txt" {
			t.Errorf("rename = %+v; want OldPath seed/old.txt", e)
		}
		if e.Status != "R" && e.OldPath != "" {
			t.Errorf("%+v: only a rename has an OldPath", e)
		}
	}
}

func TestTaskDiffListBranchWhenWorktreeIsGone(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	tip := sh(t, wt, "rev-parse", "HEAD")
	sh(t, proj, "worktree", "remove", "--force", wt)
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" {
		t.Fatalf("TaskDiff: %+v", l)
	}
	if l.Source.Kind != "branch" || l.Source.Ref != "orch/T1" || !l.Source.WorktreeGone || l.Head != tip {
		t.Errorf("source/head = %+v / %s; want branch orch/T1, gone, head %s", l.Source, l.Head, tip)
	}
	if got := statusOf(l); len(got) != 4 || got["seed/renamed.txt"] != "R" || got["new.txt"] != "A" {
		t.Errorf("files = %v", l.Files)
	}
}

func TestTaskDiffListRemoteWhenOnlyOriginHasTheBranch(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	sh(t, proj, "push", "-q", "origin", "orch/T1")
	sh(t, proj, "worktree", "remove", "--force", wt)
	sh(t, proj, "branch", "-q", "-D", "orch/T1")
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" {
		t.Fatalf("TaskDiff: %+v", l)
	}
	if l.Source.Kind != "remote" || l.Source.Ref != "origin/orch/T1" || !l.Source.WorktreeGone {
		t.Errorf("source = %+v; want remote origin/orch/T1, gone", l.Source)
	}
	if l.Head != sh(t, proj, "rev-parse", "origin/orch/T1") || len(l.Files) != 4 {
		t.Errorf("list = %+v", l)
	}
}

func TestTaskDiffListIgnoresWhatLandedOnBase(t *testing.T) {
	g, proj, wt := listFixture(t)
	forkPoint := sh(t, proj, "rev-parse", "main")
	commitTaskChanges(t, wt)
	writeIn(t, proj, "landed.txt", "from someone else\n")
	writeIn(t, proj, "seed/other.txt", "changed on main\n")
	sh(t, proj, "add", "-A")
	sh(t, proj, "commit", "-q", "-m", "landed")
	sh(t, proj, "push", "-q", "origin", "main")
	l := g.TaskDiff(proj, "T1")
	got := statusOf(l)
	if _, ok := got["landed.txt"]; ok {
		t.Errorf("files = %v; landed.txt is not the task's", got)
	}
	if _, ok := got["seed/other.txt"]; ok {
		t.Errorf("files = %v; seed/other.txt is not the task's", got)
	}
	if l.MergeBase != forkPoint || len(got) != 4 {
		t.Errorf("MergeBase = %s (want %s), files = %v", l.MergeBase, forkPoint, got)
	}
}

func TestTaskDiffListPrefersOriginBase(t *testing.T) {
	g, proj, wt := listFixture(t)
	writeIn(t, wt, "x.txt", "x\n")
	// The local main moves away from origin/main.
	writeIn(t, proj, "local.txt", "x\n")
	sh(t, proj, "add", "-A")
	sh(t, proj, "commit", "-q", "-m", "local only")
	if l := g.TaskDiff(proj, "T1"); l.BaseRef != "origin/main" || l.Error != "" {
		t.Errorf("BaseRef = %q (%s); want origin/main", l.BaseRef, l.Error)
	}
	sh(t, proj, "remote", "remove", "origin")
	if l := g.TaskDiff(proj, "T1"); l.BaseRef != "main" || l.Error != "" {
		t.Errorf("without origin: %+v; want BaseRef main", l)
	}
}

func TestTaskDiffListMissingBase(t *testing.T) {
	g, proj, _ := listFixture(t)
	setConfig(t, proj, "dispatch:\n  base_branch: nope\n")
	l := g.TaskDiff(proj, "T1")
	if l.ErrorCode != "git.no_base" || l.Params["base"] != "nope" || l.Error == "" || len(l.Files) != 0 || l.Files == nil {
		t.Errorf("TaskDiff = %+v; want git.no_base {base: nope} and an empty list", l)
	}
}

func TestTaskDiffListNoCommonCommit(t *testing.T) {
	g, proj, wt := listFixture(t)
	sh(t, wt, "checkout", "-q", "--orphan", "lone")
	sh(t, wt, "commit", "-q", "--allow-empty", "-m", "unrelated")
	sh(t, wt, "branch", "-q", "-M", "orch/T1")
	l := g.TaskDiff(proj, "T1")
	if l.ErrorCode != "git.no_merge_base" || l.Params["base"] != "main" {
		t.Errorf("TaskDiff = %+v; want git.no_merge_base {base: main}", l)
	}
}

func TestTaskDiffListNoSource(t *testing.T) {
	g, proj, _ := listFixture(t)
	l := g.TaskDiff(proj, "T2")
	if l.Source.Kind != "none" || l.ErrorCode != "git.task_no_source" || l.Params["task"] != "T2" {
		t.Errorf("TaskDiff = %+v; want git.task_no_source", l)
	}
	if src := g.TaskSource(proj, "T2"); src.Kind != "none" || src.ErrorCode != "git.task_no_source" {
		t.Errorf("TaskSource = %+v", src)
	}
}

func TestTaskDiffListCap(t *testing.T) {
	g, proj, wt := listFixture(t)
	for i := range 5 {
		writeIn(t, wt, fmt.Sprintf("f%d.txt", i), "x\n")
	}
	old := maxTaskDiffFiles
	maxTaskDiffFiles = 3
	t.Cleanup(func() { maxTaskDiffFiles = old })
	l := g.TaskDiff(proj, "T1")
	if !l.Truncated || len(l.Files) != 3 {
		t.Errorf("live: Truncated=%v, %d files; want true, 3", l.Truncated, len(l.Files))
	}
	sh(t, wt, "add", "-A")
	sh(t, wt, "commit", "-q", "-m", "many")
	sh(t, proj, "worktree", "remove", "--force", wt)
	l = g.TaskDiff(proj, "T1")
	if !l.Truncated || len(l.Files) != 3 {
		t.Errorf("branch: Truncated=%v, %d files; want true, 3", l.Truncated, len(l.Files))
	}
	maxTaskDiffFiles = 5
	if l = g.TaskDiff(proj, "T1"); l.Truncated || len(l.Files) != 5 {
		t.Errorf("at the cap: Truncated=%v, %d files; want false, 5", l.Truncated, len(l.Files))
	}
}

// A byte cap can stop git mid-path: the unterminated tail is no record.
func TestParseNameStatusDropsCutRecords(t *testing.T) {
	files, _ := parseNameStatus([]byte("M\x00a.go\x00R100\x00old.go\x00"))
	if len(files) != 1 || files[0].Path != "a.go" {
		t.Fatalf("a rename cut before its new path leaked: %+v", files)
	}
	files, _ = parseNameStatus([]byte("M\x00a.go\x00A\x00b.g"))
	if len(files) != 1 {
		t.Fatalf("a path cut mid-way leaked: %+v", files)
	}
}

func TestNulFieldsDropsUnterminatedTail(t *testing.T) {
	got := nulFields([]byte("a\x00b\x00c"))
	if len(got) != 2 || string(got[1]) != "b" {
		t.Fatalf("got %q", got)
	}
}

// gitSubOf is the subcommand of a call Git.git built: the first argument
// after the global options (each -c takes the next one with it).
func gitSubOf(args []string) (sub string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i], args[i+1:]
		}
	}
	return "", nil
}

// stubGit runs the real git except where fake answers a call (ok true).
func stubGit(g tdG, fake func(c gitCall, sub string, rest []string) (gitOut, bool)) {
	g.run = func(ctx context.Context, c gitCall) (gitOut, error) {
		sub, rest := gitSubOf(c.Args)
		if out, ok := fake(c, sub, rest); ok {
			return out, nil
		}
		return runGit(ctx, c)
	}
}

// A tag named like the task's branch is not the branch: git resolves
// refs/tags/<name> before refs/heads/<name>, so only the qualified ref is safe.
func TestTaskDiffListBranchIsNotShadowedByATag(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	tip := sh(t, wt, "rev-parse", "HEAD")
	sh(t, proj, "worktree", "remove", "--force", wt)
	sh(t, proj, "tag", "orch/T1", "main") // the fork point: a diff against it is empty
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" || l.Source.Kind != "branch" || l.Source.Ref != "orch/T1" || l.Head != tip || len(l.Files) != 4 {
		t.Errorf("TaskDiff = %+v; want branch orch/T1 at %s with 4 files", l, tip)
	}
}

func TestTaskDiffListTagDoesNotStandInForAMissingBranch(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	sh(t, proj, "worktree", "remove", "--force", wt)
	sh(t, proj, "tag", "orch/T1", "orch/T1")
	sh(t, proj, "tag", "origin/orch/T1", "orch/T1")
	sh(t, proj, "branch", "-q", "-D", "orch/T1")
	if l := g.TaskDiff(proj, "T1"); l.ErrorCode != "git.task_no_source" || l.Source.Kind != "none" {
		t.Errorf("TaskDiff = %+v; want git.task_no_source (tags are no branch)", l)
	}
}

func TestTaskDiffListBaseIsNotShadowedByATag(t *testing.T) {
	g, proj, wt := listFixture(t)
	writeIn(t, wt, "x.txt", "x\n")
	tip := sh(t, proj, "rev-parse", "main")
	sh(t, proj, "remote", "remove", "origin")
	// Neither tag is the base branch: no origin/main exists, and main is the
	// branch, not the older commit the tag of that name points at.
	sh(t, proj, "tag", "origin/main", "main~1")
	sh(t, proj, "tag", "main", "main~1")
	var revs []string
	stubGit(g, func(c gitCall, sub string, rest []string) (gitOut, bool) {
		if sub == "rev-parse" {
			revs = append(revs, strings.Join(rest, " "))
		}
		return gitOut{}, false
	})
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" || l.BaseRef != "main" || l.MergeBase != tip {
		t.Errorf("TaskDiff = %+v; want BaseRef main at %s", l, tip)
	}
	// Every ref is qualified and after --end-of-options: a configured value
	// is a revision, never an option.
	for _, r := range revs {
		if !strings.Contains(r, "--end-of-options refs/") && !strings.HasSuffix(r, "--end-of-options HEAD^{commit}") {
			t.Errorf("rev-parse %s: want --end-of-options and a qualified ref", r)
		}
	}
	if len(revs) == 0 {
		t.Fatal("no rev-parse seen")
	}
}

// commitInNodeModules puts files under node_modules on main (force-added, as
// a project may track them) and moves the task's worktree there.
func commitInNodeModules(t *testing.T, proj, wt string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		writeIn(t, proj, p, body)
		sh(t, proj, "add", "-f", p)
	}
	sh(t, proj, "commit", "-q", "-m", "vendored")
	sh(t, proj, "push", "-q", "origin", "main")
	sh(t, wt, "reset", "-q", "--hard", "main")
}

func TestTaskDiffListRenameAcrossNodeModules(t *testing.T) {
	g, proj, wt := listFixture(t)
	long := func(s string) string { return strings.Repeat(s+" is a long enough line to be renamed\n", 20) }
	commitInNodeModules(t, proj, wt, map[string]string{
		"node_modules/lib/out.js":  long("out"),
		"node_modules/a/inside.js": long("inside"),
	})
	for _, d := range []string{"lib", "node_modules/b"} { // git mv makes no directory
		if err := os.MkdirAll(filepath.Join(wt, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	sh(t, wt, "mv", "seed/old.txt", "node_modules/old.txt")                 // into: the source is deleted
	sh(t, wt, "mv", "node_modules/lib/out.js", "lib/out.js")                // out of: the destination is added
	sh(t, wt, "mv", "node_modules/a/inside.js", "node_modules/b/inside.js") // inside: nothing
	sh(t, wt, "add", "-A", "-f")
	sh(t, wt, "commit", "-q", "-m", "moves")
	for _, where := range []string{"live", "branch"} {
		if where == "branch" {
			sh(t, proj, "worktree", "remove", "--force", wt)
		}
		l := g.TaskDiff(proj, "T1")
		if l.Error != "" {
			t.Fatalf("%s: %+v", where, l)
		}
		want := []workspace.TaskDiffEntry{{Status: "A", Path: "lib/out.js"}, {Status: "D", Path: "seed/old.txt"}}
		if fmt.Sprint(l.Files) != fmt.Sprint(want) {
			t.Errorf("%s: files = %+v; want %+v", where, l.Files, want)
		}
	}
}

func TestParseNameStatusRenameAcrossNodeModules(t *testing.T) {
	in := "R090\x00src/a.js\x00node_modules/a.js\x00" +
		"R100\x00node_modules/b.js\x00src/b.js\x00" +
		"R100\x00node_modules/c.js\x00web/node_modules/c.js\x00" +
		"C100\x00src/d.js\x00node_modules/d.js\x00"
	files, truncated := parseNameStatus([]byte(in))
	want := []workspace.TaskDiffEntry{{Status: "D", Path: "src/a.js"}, {Status: "A", Path: "src/b.js"}}
	if truncated || fmt.Sprint(files) != fmt.Sprint(want) {
		t.Errorf("files = %+v (truncated %v); want %+v", files, truncated, want)
	}
}

// A file renamed in the index and recreated on disk under its old name
// exists in the merge-base and now: it is changed, and the new name is new.
func TestTaskDiffListRecreatedRenameSourceIsM(t *testing.T) {
	g, proj, wt := listFixture(t)
	sh(t, wt, "mv", "seed/old.txt", "seed/moved.txt")
	writeIn(t, wt, "seed/old.txt", "rewritten\n")
	l := g.TaskDiff(proj, "T1")
	want := []workspace.TaskDiffEntry{{Status: "A", Path: "seed/moved.txt"}, {Status: "M", Path: "seed/old.txt"}}
	if l.Error != "" || fmt.Sprint(l.Files) != fmt.Sprint(want) {
		t.Errorf("files = %+v (%s); want %+v", l.Files, l.Error, want)
	}
}

// node_modules is left out by ls-files itself, so it cannot fill the output
// cap and crowd out the task's own files.
func TestTaskDiffListNodeModulesDoesNotFillTheCap(t *testing.T) {
	g, proj, wt := listFixture(t)
	for i := range 40 {
		writeIn(t, wt, fmt.Sprintf("node_modules/pkg%02d/index.js", i), "x\n")
	}
	writeIn(t, wt, "zz-keep.txt", "x\n")
	old := taskDiffMaxOut
	taskDiffMaxOut = 256
	t.Cleanup(func() { taskDiffMaxOut = old })
	l := g.TaskDiff(proj, "T1")
	want := []workspace.TaskDiffEntry{{Status: "A", Path: "zz-keep.txt"}}
	if l.Error != "" || l.Truncated || fmt.Sprint(l.Files) != fmt.Sprint(want) {
		t.Errorf("list = %+v; want only zz-keep.txt, not truncated", l)
	}
}

// Output the cap cut mid-path loses the cut record, never shows it as a
// path, and says Truncated.
func TestTaskDiffListCutOutputIsTruncatedNotAPath(t *testing.T) {
	g, proj, wt := listFixture(t)
	commitTaskChanges(t, wt)
	sh(t, proj, "worktree", "remove", "--force", wt)
	stubGit(g, func(c gitCall, sub string, _ []string) (gitOut, bool) {
		if sub != "diff" {
			return gitOut{}, false
		}
		out, err := runGit(context.Background(), c)
		if err != nil || len(out.Stdout) < 4 {
			t.Fatalf("diff: %v %q", err, out.Stdout)
		}
		// Cut two bytes into the last path (seed/renamed.txt or the like).
		return gitOut{Stdout: out.Stdout[:len(out.Stdout)-3], Capped: true}, true
	})
	l := g.TaskDiff(proj, "T1")
	if l.Error != "" || !l.Truncated || len(l.Files) != 3 {
		t.Fatalf("list = %+v; want 3 whole files and Truncated", l)
	}
	whole := map[string]bool{"new.txt": true, "seed/mod.txt": true, "seed/del.txt": true, "seed/renamed.txt": true}
	for _, e := range l.Files {
		if !whole[e.Path] {
			t.Errorf("%+v: a cut path was listed", e)
		}
	}
}

// A git that ran and failed is not a missing ref nor "no common commit", and
// in a repository whose refs resolved it is not "not a repository" either.
func TestTaskDiffListFatalGitIsCoded(t *testing.T) {
	cases := []struct {
		name, sub, stderr, code, step string
		gone                          bool
	}{
		{"merge-base", "merge-base", "fatal: bad object\n", "git.list_failed", "merge-base", false},
		{"branch lookup", "rev-parse", "fatal: bad object\n", "git.list_failed", "rev-parse", true},
		{"base lookup", "rev-parse", "fatal: bad object\n", "git.list_failed", "rev-parse", false},
		{"not a repository", "rev-parse", "fatal: not a git repository (or any of the parent directories): .git\n", "git.not_a_repo", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, proj, wt := listFixture(t)
			if tc.gone {
				sh(t, proj, "worktree", "remove", "--force", wt)
			}
			stubGit(g, func(_ gitCall, sub string, _ []string) (gitOut, bool) {
				return gitOut{Code: 128, Stderr: []byte(tc.stderr)}, sub == tc.sub
			})
			l := g.TaskDiff(proj, "T1")
			if l.ErrorCode != tc.code || l.Params["step"] != tc.step || l.Error == "" || l.Files == nil {
				t.Errorf("TaskDiff = %+v; want %s step %q", l, tc.code, tc.step)
			}
		})
	}
}
