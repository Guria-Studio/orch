package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// F6.4.T3: Git through the daemon. A loopback daemon on an isolated HOME whose
// .gitconfig says who the server's user is, a real repository in a folder the
// client synced, and the remote client's Git. What the daemon's git says is
// checked against what git itself says, in the same folder.

const serverUser = "Server Dev"

// gitIn runs the real git in dir, for the test's own setup and checks.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func numbered(n int, changed map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := changed[i]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "line %d", i)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// gitRemote is a daemon (with setup applied), a repository with one commit
// (a.txt, 30 lines) in a synced folder, and the Git of a client on it.
func gitRemote(t *testing.T, setup ...func(*Daemon)) (workspace.Git, string, *remote.Client) {
	t.Helper()
	f := startDaemon(t, setup...)
	cfg := "[user]\n\tname = " + serverUser + "\n\temail = server@example.test\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(f.home, ".gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(numbered(30, nil)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-q", "-m", "first")

	rc, _ := client(t, f)
	admitted, refused, err := rc.SyncFolders(ctxT(t), "test-mac", []string{dir})
	if err != nil || len(admitted) != 1 || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
	return rc.Git(), dir, rc
}

// porcelain is git's own status of dir as "XY path" lines, sorted.
func porcelain(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(gitIn(t, dir, "status", "--porcelain"), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

// seen is the daemon's status in the same "XY path" shape; it only knows
// modified and untracked files, which is all these tests make.
func seen(st workspace.GitStatus) []string {
	var out []string
	for _, c := range st.Staged {
		out = append(out, "M  "+c.Path)
	}
	for _, c := range st.Changes {
		out = append(out, " M "+c.Path)
	}
	for _, c := range st.Untracked {
		out = append(out, "?? "+c.Path)
	}
	// A file both staged and modified is "MM", as git prints it.
	byPath := map[string]string{}
	for _, l := range out {
		p := l[3:]
		xy := byPath[p]
		if xy == "" {
			xy = "  "
		}
		x, y := xy[0], xy[1]
		if l[0] == 'M' {
			x = 'M'
		}
		if l[1] == 'M' {
			y = 'M'
		}
		if l[0] == '?' {
			x, y = '?', '?'
		}
		byPath[p] = string([]byte{x, y})
	}
	var res []string
	for p, xy := range byPath {
		res = append(res, xy+" "+p)
	}
	sort.Strings(res)
	return res
}

func sameAsGit(t *testing.T, g workspace.Git, dir, when string) {
	t.Helper()
	st := g.Status(ctxT(t), dir)
	if st.Error != "" {
		t.Fatalf("%s: Status error %q (%s)", when, st.Error, st.ErrorCode)
	}
	got, want := strings.Join(seen(st), "|"), strings.Join(porcelain(t, dir), "|")
	if got != want {
		t.Errorf("%s: the daemon sees %q, the server's git says %q", when, got, want)
	}
}

func TestGitStatusShowsAModifiedFile(t *testing.T) {
	g, dir, _ := gitRemote(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(numbered(30, map[int]string{2: "two"})), 0o644); err != nil {
		t.Fatal(err)
	}
	st := g.Status(ctxT(t), dir)
	if !st.IsRepo || st.Branch != "main" || len(st.Changes) != 1 || st.Changes[0].Path != "a.txt" || st.Changes[0].Status != "modified" {
		t.Fatalf("Status = %+v, want a.txt modified on main", st)
	}
	sameAsGit(t, g, dir, "modified")
}

func TestGitStageOneHunkAndCommitWithTheServersIdentity(t *testing.T) {
	g, dir, _ := gitRemote(t)
	// Two edits far apart: two hunks.
	edited := numbered(30, map[int]string{2: "two", 28: "twenty-eight"})
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := g.Diff(ctxT(t), dir, "a.txt", false, 3)
	if err != nil || len(d.Hunks) != 2 {
		t.Fatalf("Diff = %d hunks, %v; want 2", len(d.Hunks), err)
	}
	if err := g.StageHunk(ctxT(t), dir, "a.txt", 0, d.DiffHash, 3); err != nil {
		t.Fatalf("StageHunk: %v", err)
	}
	if got := porcelain(t, dir); len(got) != 1 || got[0] != "MM a.txt" {
		t.Fatalf("git status after staging one hunk = %q, want MM a.txt", got)
	}
	sameAsGit(t, g, dir, "one hunk staged")
	if staged := gitIn(t, dir, "diff", "--cached"); !strings.Contains(staged, "+two") || strings.Contains(staged, "twenty-eight") {
		t.Errorf("staged diff = %q, want only the first hunk", staged)
	}

	res := g.Commit(ctxT(t), dir, "edit line two")
	if !res.OK || res.Hash == "" || res.Error != "" {
		t.Fatalf("Commit = %+v", res)
	}
	if author := strings.TrimSpace(gitIn(t, dir, "log", "-1", "--format=%an")); author != serverUser {
		t.Errorf("commit author = %q, want the server's user.name %q", author, serverUser)
	}
	if got := porcelain(t, dir); len(got) != 1 || got[0] != " M a.txt" {
		t.Errorf("git status after the commit = %q, want the second hunk still modified", got)
	}
	sameAsGit(t, g, dir, "committed")

	// Stage everything, take it back, stage it by path: each lands as git says.
	if err := g.StageAll(ctxT(t), dir); err != nil {
		t.Fatal(err)
	}
	sameAsGit(t, g, dir, "StageAll")
	if err := g.UnstageAll(ctxT(t), dir); err != nil {
		t.Fatal(err)
	}
	sameAsGit(t, g, dir, "UnstageAll")
	if err := g.Stage(ctxT(t), dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	sameAsGit(t, g, dir, "Stage")
	if err := g.Unstage(ctxT(t), dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	sameAsGit(t, g, dir, "Unstage")
}

func TestGitRefusesWhatIsOutsideTheFolder(t *testing.T) {
	g, dir, _ := gitRemote(t)

	other := t.TempDir() // a repository nobody synced
	gitIn(t, other, "init", "-q")
	if st := g.Status(ctxT(t), other); st.IsRepo || !strings.Contains(st.Error, "not one of the folders added") {
		t.Errorf("Status of an unsynced folder = %+v, want the not-added refusal", st)
	}
	if err := g.Stage(ctxT(t), dir, []string{"../" + filepath.Base(other) + "/x"}); err == nil {
		t.Error("Stage of a path leaving the folder succeeded, want a refusal")
	}
	if err := g.Stage(ctxT(t), dir, []string{"/etc/hosts"}); err == nil {
		t.Error("Stage of an absolute path succeeded, want a refusal")
	}
	if res := g.Commit(ctxT(t), other, "x"); res.OK || res.ErrorCode != "files.not_added" {
		t.Errorf("Commit in an unsynced folder = %+v, want files.not_added", res)
	}
}

// holdGit is a Git whose Commit blocks until its context ends.
type holdGit struct {
	workspace.Git
	started   chan struct{}
	cancelled chan error
}

func (h holdGit) Commit(ctx context.Context, _, _ string) workspace.GitCommitResult {
	close(h.started)
	<-ctx.Done()
	h.cancelled <- ctx.Err()
	return workspace.GitCommitResult{Error: "held"}
}

type holdHost struct {
	workspace.Host
	git workspace.Git
}

func (h holdHost) Git() workspace.Git { return h.git }

func TestGitCommitHeldPastTheDeadlineTimesOutAndCancelsTheHandler(t *testing.T) {
	hold := holdGit{started: make(chan struct{}), cancelled: make(chan error, 1)}
	g, dir, rc := gitRemote(t, func(d *Daemon) {
		hold.Git = d.host.Git()
		d.host = holdHost{Host: d.host, git: hold}
	})
	// The deadline is injected, never waited out: 50 ms is all the commit gets.
	rc.SetGitDeadlines(remote.GitDeadlines{Commit: 50 * time.Millisecond})

	res := g.Commit(ctxT(t), dir, "never lands")
	if res.OK || res.ErrorCode != "remote.timeout" {
		t.Fatalf("Commit = %+v, want remote.timeout", res)
	}
	wait(t, hold.started, "the handler to start")
	if got := wait(t, hold.cancelled, "the handler's context to be cancelled"); got != context.Canceled {
		t.Errorf("handler ctx error = %v, want context.Canceled", got)
	}
	if n := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); n != "1" {
		t.Errorf("commits on the server = %s, want 1", n)
	}
}

// #818: discarding an untracked file from Source Control moves it to the
// server's trash.
func TestGitDiscardOfAnUntrackedFileGoesToTheServersTrash(t *testing.T) {
	g, dir, rc := gitRemote(t)
	mustWrite(t, filepath.Join(dir, "new.txt"), []byte("precious\n"))
	facts, err := g.PrepareDiscard(ctxT(t), dir, "new.txt")
	if err != nil || facts.SummaryCode != "git.discard.untracked_to_trash" {
		t.Fatalf("PrepareDiscard = %+v, %v", facts, err)
	}
	if err := g.Discard(ctxT(t), dir, "new.txt", facts.Token); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	sameAsGit(t, g, dir, "discarded")
	items, err := rc.Files().Trashed(ctxT(t))
	if err != nil || len(items) != 1 {
		t.Fatalf("Trashed = %+v, %v; want the discarded file", items, err)
	}
	if b, err := os.ReadFile(items[0].To); err != nil || string(b) != "precious\n" {
		t.Errorf("the trashed file = %q, %v", b, err)
	}
}
