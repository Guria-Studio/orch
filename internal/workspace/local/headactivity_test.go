package local

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Fixed instants, whole seconds, so no test sleeps and RFC 3339 is exact.
var (
	tOld = time.Unix(1_700_000_000, 0) // 2023-11-14T22:13:20Z
	tMid = time.Unix(1_700_100_000, 0)
	tNew = time.Unix(1_700_200_000, 0)
)

func setTime(t *testing.T, path string, tm time.Time) {
	t.Helper()
	if err := os.Chtimes(path, tm, tm); err != nil {
		t.Fatal(err)
	}
}

func mtimeOf(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime()
}

// setHeadTime sets the times headActivity reads on gitDir: HEAD, and logs/HEAD
// where git has written one.
func setHeadTime(t *testing.T, gitDir string, tm time.Time) {
	t.Helper()
	setTime(t, filepath.Join(gitDir, "HEAD"), tm)
	if _, err := os.Lstat(filepath.Join(gitDir, "logs", "HEAD")); err == nil {
		setTime(t, filepath.Join(gitDir, "logs", "HEAD"), tm)
	}
}

// repoAt is a fresh repository with one commit under an isolated HOME.
func repoAt(t *testing.T) (dir, gitDir string) {
	t.Helper()
	isolateGit(t)
	dir = filepath.Join(t.TempDir(), "repo")
	newRepo(t, dir)
	return dir, filepath.Join(dir, ".git")
}

func TestHeadActivityIsLogsHeadAfterACommit(t *testing.T) {
	dir, gitDir := repoAt(t)
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "second")
	setTime(t, filepath.Join(gitDir, "HEAD"), tOld)
	want := mtimeOf(t, filepath.Join(gitDir, "logs", "HEAD"))
	if got := headActivity(gitDir); !got.Equal(want) {
		t.Errorf("headActivity = %v; want logs/HEAD's mtime %v", got, want)
	}
}

func TestHeadActivityIsLogsHeadNotHEADWhenBothExist(t *testing.T) {
	_, gitDir := repoAt(t)
	setTime(t, filepath.Join(gitDir, "HEAD"), tOld)
	setTime(t, filepath.Join(gitDir, "logs", "HEAD"), tMid)
	if got := headActivity(gitDir); !got.Equal(tMid) {
		t.Errorf("headActivity = %v; want logs/HEAD %v, not HEAD %v", got, tMid, tOld)
	}
}

func TestHeadActivityFallsBackToHEADWithoutLogsHead(t *testing.T) {
	_, gitDir := repoAt(t)
	if err := os.Remove(filepath.Join(gitDir, "logs", "HEAD")); err != nil {
		t.Fatal(err)
	}
	setTime(t, filepath.Join(gitDir, "HEAD"), tMid)
	if got := headActivity(gitDir); !got.Equal(tMid) {
		t.Errorf("headActivity = %v; want HEAD's %v", got, tMid)
	}
}

func TestHeadActivityIsZeroWithNeitherFile(t *testing.T) {
	_, gitDir := repoAt(t)
	for _, name := range []string{filepath.Join("logs", "HEAD"), "HEAD"} {
		if err := os.Remove(filepath.Join(gitDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := headActivity(gitDir); !got.IsZero() {
		t.Errorf("headActivity = %v; want zero", got)
	}
	if got := headActivity(""); !got.IsZero() {
		t.Errorf("headActivity(\"\") = %v; want zero", got)
	}
	if got := headActivity(filepath.Join(t.TempDir(), "missing")); !got.IsZero() {
		t.Errorf("headActivity(missing) = %v; want zero", got)
	}
}

func TestHeadActivityMovesOnBranchSwitch(t *testing.T) {
	dir, gitDir := repoAt(t)
	setTime(t, filepath.Join(gitDir, "logs", "HEAD"), tMid)
	gitIn(t, dir, "checkout", "-q", "-b", "feature/x")
	got := headActivity(gitDir)
	if !got.After(tMid) {
		t.Errorf("headActivity after checkout -b = %v; want later than %v", got, tMid)
	}
	if want := mtimeOf(t, filepath.Join(gitDir, "logs", "HEAD")); !got.Equal(want) {
		t.Errorf("headActivity = %v; want logs/HEAD's %v", got, want)
	}
}

func TestFolderHeadAtOfACheckoutIsItsGitDirsTime(t *testing.T) {
	dir, gitDir := repoAt(t)
	setHeadTime(t, gitDir, tOld)
	if got := folderHeadAt(dir); got != "2023-11-14T22:13:20Z" {
		t.Errorf("folderHeadAt = %q; want 2023-11-14T22:13:20Z", got)
	}
}

func TestFolderHeadAtLinkedWorktreeUsesItsOwnGitDir(t *testing.T) {
	_, proj, wt := worktreeFixture(t)
	projGit := filepath.Join(proj, ".git")
	wtGit := filepath.Join(projGit, "worktrees", "T1")
	if fi, err := os.Lstat(filepath.Join(wt, ".git")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("a linked worktree's .git must be a file: %v", err)
	}
	if got := gitDirOf(wt); got != wtGit {
		t.Fatalf("gitDirOf(worktree) = %q; want %q", got, wtGit)
	}
	setHeadTime(t, projGit, tOld)
	setHeadTime(t, wtGit, tNew)
	if got := folderHeadAt(wt); got != tNew.UTC().Format(time.RFC3339) {
		t.Errorf("folderHeadAt(worktree) = %q; want its own %v", got, tNew.UTC())
	}
	if got := folderHeadAt(proj); got != tOld.UTC().Format(time.RFC3339) {
		t.Errorf("folderHeadAt(checkout) = %q; want %v", got, tOld.UTC())
	}
}

func TestFolderHeadAtResolvesARelativeGitdir(t *testing.T) {
	_, proj, wt := worktreeFixture(t)
	wtGit := filepath.Join(proj, ".git", "worktrees", "T1")
	setHeadTime(t, wtGit, tNew)
	rel, err := filepath.Rel(wt, wtGit)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+rel+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := gitDirOf(wt); got != wtGit {
		t.Errorf("gitDirOf(relative) = %q; want %q", got, wtGit)
	}
	if got := folderHeadAt(wt); got != tNew.UTC().Format(time.RFC3339) {
		t.Errorf("folderHeadAt(relative gitdir) = %q; want %v", got, tNew.UTC())
	}
}

func TestFolderHeadAtWithoutGitIsEmpty(t *testing.T) {
	dir := t.TempDir()
	if got := folderHeadAt(dir); got != "" {
		t.Errorf("folderHeadAt(no .git) = %q; want empty", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("not a pointer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := folderHeadAt(dir); got != "" {
		t.Errorf("folderHeadAt(.git without gitdir:) = %q; want empty", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+filepath.Join(dir, "nowhere")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := folderHeadAt(dir); got != "" {
		t.Errorf("folderHeadAt(gitdir to nothing) = %q; want empty", got)
	}
}

func TestOverviewCarriesBothHeadTimesAsRFC3339UTC(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	setHeadTime(t, filepath.Join(proj, ".git"), tOld)
	setHeadTime(t, filepath.Join(proj, ".git", "worktrees", "T1"), tNew)
	o := overviewOf(t, roots, proj)[0]
	if o.HeadAt != "2023-11-14T22:13:20Z" {
		t.Errorf("checkout headAt = %q; want 2023-11-14T22:13:20Z", o.HeadAt)
	}
	if len(o.Worktrees) != 1 || o.Worktrees[0].Root != wt {
		t.Fatalf("worktrees = %+v; want the one task worktree", o.Worktrees)
	}
	if want := tNew.UTC().Format(time.RFC3339); o.Worktrees[0].HeadAt != want {
		t.Errorf("worktree headAt = %q; want %q", o.Worktrees[0].HeadAt, want)
	}
}
