package daemon

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// F7.3.T3: a real git project synced on a loopback daemon, with a task
// worktree <P>.worktrees/T1 on branch orch/T1, seen through the remote client
// (FR-39, FR-40; arch 002 C2, worktrees and task diff on the server).

// projectWithWorktree is a git project P (one commit on main) in its own
// temp parent, and the task worktree <P>.worktrees/T1 on orch/T1 with one
// commit of its own: a.txt changed, b.txt added, c.txt deleted.
func projectWithWorktree(t *testing.T) (proj, wt string) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj = filepath.Join(parent, "app")
	if err := os.Mkdir(proj, 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, proj, "init", "-q")
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(proj, "a.txt", numbered(10, nil))
	write(proj, "c.txt", "going away\n")
	gitIn(t, proj, "add", ".")
	gitIn(t, proj, "commit", "-q", "-m", "first")

	wt = proj + ".worktrees/T1"
	gitIn(t, proj, "worktree", "add", "-q", "-b", "orch/T1", wt)
	write(wt, "a.txt", numbered(10, map[int]string{3: "three"}))
	write(wt, "b.txt", "brand new\n")
	if err := os.Remove(filepath.Join(wt, "c.txt")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "-A")
	gitIn(t, wt, "commit", "-q", "-m", "task work")
	return proj, wt
}

// remoteProject is a daemon whose user has a git identity, project P with its
// worktree, P synced, and the client on it.
func remoteProject(t *testing.T) (c *remote.Client, f fixture, proj, wt string) {
	t.Helper()
	f = startDaemon(t)
	cfg := "[user]\n\tname = " + serverUser + "\n\temail = server@example.test\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(f.home, ".gitconfig"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	proj, wt = projectWithWorktree(t)
	c, _ = client(t, f)
	admitted, refused, err := c.SyncFolders(ctxT(t), "test-mac", []string{proj})
	if err != nil || len(admitted) != 1 || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
	return c, f, proj, wt
}

func TestRemoteProjectWorktreeIsListedOpenedReadAndItsStatusShown(t *testing.T) {
	c, _, proj, wt := remoteProject(t)
	files, git := c.Files(), c.Git()

	list, err := files.Worktrees(ctxT(t), proj)
	if err != nil || len(list.Worktrees) != 1 {
		t.Fatalf("Worktrees = %+v, %v; want T1", list, err)
	}
	got := list.Worktrees[0]
	if got.TaskID != "T1" || got.Branch != "orch/T1" || got.Legacy || got.Root != workspace.QualifyRoot(c.Server(), wt) {
		t.Errorf("worktree = %+v; want T1 on orch/T1 at %s", got, workspace.QualifyRoot(c.Server(), wt))
	}

	entries, err := files.List(ctxT(t), wt, "")
	if err != nil {
		t.Fatalf("List of the worktree: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if joined := strings.Join(names, ","); !strings.Contains(joined, "a.txt") || !strings.Contains(joined, "b.txt") || strings.Contains(joined, "c.txt") {
		t.Errorf("List = %v; want the task's files (a.txt, b.txt), not c.txt", names)
	}
	read, err := files.Read(ctxT(t), wt, "b.txt")
	if err != nil || read.Text != "brand new\n" {
		t.Fatalf("Read = %+v, %v", read, err)
	}

	// Source Control: one edit in the worktree. (Status answers calls within
	// 300 ms from one cache, so it is asked once, after the edit.)
	if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := git.Status(ctxT(t), wt)
	if st.Error != "" || len(st.Changes) != 1 || st.Changes[0].Path != "b.txt" || st.Changes[0].Status != "modified" {
		t.Fatalf("Status = %+v, want b.txt modified", st)
	}
	sameAsGit(t, git, wt, "worktree edit")
}

func TestRemoteProjectTerminalInTheWorktreePrintsItsPwdAndReattachesAfterTheLinkIsCut(t *testing.T) {
	c, f, _, wt := remoteProject(t)
	ctx := ctxT(t)
	hold := fifo(t, "hold")
	terms := c.Terminals()

	id, err := terms.Open(ctx, wt, []string{"/bin/sh", "-c", `pwd; read l < "$1"; echo after`, "sh", hold}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Open in the worktree: %v", err)
	}
	first := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, first.sink); err != nil {
		t.Fatal(err)
	}
	first.waitFor(t, regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(wt)+`\r?$`))
	off, ok := terms.(offsets).Offset(id)
	if !ok {
		t.Fatal("no offset kept for the open session")
	}

	// The link is cut: the first connection is gone, the shell is not.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c2, terms2 := client(t, f)
	_ = c2
	second := newSinkRec()
	if _, err := terms2.Attach(ctx, id, off, second.sink); err != nil {
		t.Fatalf("Attach after the cut: %v", err)
	}
	release(t, openFIFO(t, hold))
	second.waitFor(t, regexp.MustCompile(`(?m)^after\r?$`))
	if e := wait(t, second.exit, "the exit"); e.Code != 0 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", e)
	}
	if n := strings.Count(first.text()+second.text(), wt); n != 1 {
		t.Errorf("pwd shown %d times across both attaches, want once", n)
	}
}

func TestRemoteProjectTaskDiffListsTheChangedFilesAndServesBothSides(t *testing.T) {
	c, _, proj, wt := remoteProject(t)
	git := c.Git()

	src := git.TaskSource(ctxT(t), proj, "T1")
	if src.Error != "" || src.Kind != "worktree" || src.Ref != "orch/T1" || src.Root != workspace.QualifyRoot(c.Server(), wt) {
		t.Fatalf("TaskSource = %+v, want the qualified worktree on orch/T1", src)
	}

	list := git.TaskDiff(ctxT(t), proj, "T1")
	if list.Error != "" || list.MergeBase == "" {
		t.Fatalf("TaskDiff = %+v", list)
	}
	status := map[string]string{}
	for _, e := range list.Files {
		status[e.Path] = e.Status
	}
	if want := map[string]string{"a.txt": "M", "b.txt": "A", "c.txt": "D"}; len(status) != len(want) || status["a.txt"] != "M" || status["b.txt"] != "A" || status["c.txt"] != "D" {
		t.Fatalf("changed files = %v, want %v", status, want)
	}

	for _, e := range list.Files {
		sides, err := git.TaskDiffFile(ctxT(t), proj, "T1", e, list.MergeBase, list.Head)
		if err != nil {
			t.Fatalf("TaskDiffFile %s: %v", e.Path, err)
		}
		switch e.Path {
		case "a.txt":
			if sides.Base.Text != numbered(10, nil) || sides.Head.Text != numbered(10, map[int]string{3: "three"}) {
				t.Errorf("a.txt sides = %q | %q", sides.Base.Text, sides.Head.Text)
			}
		case "b.txt":
			if !sides.Base.Missing || sides.Head.Text != "brand new\n" {
				t.Errorf("b.txt sides = %+v, want no base and the new text", sides)
			}
		case "c.txt":
			if sides.Base.Text != "going away\n" || !sides.Head.Missing {
				t.Errorf("c.txt sides = %+v, want the old text and no head", sides)
			}
		}
	}
}

func TestRemoteProjectWorktreeOfAProjectNotInTheRegistryIsRefused(t *testing.T) {
	c, _, _, _ := remoteProject(t)
	stranger, strangerWT := projectWithWorktree(t) // never synced
	files, git := c.Files(), c.Git()
	const notAdded = "files.not_added"

	if _, err := files.Worktrees(ctxT(t), stranger); !isCode(err, notAdded) {
		t.Errorf("Worktrees of an unsynced project = %v, want %s", err, notAdded)
	}
	if _, err := files.List(ctxT(t), strangerWT, ""); !isCode(err, notAdded) {
		t.Errorf("List of its worktree = %v, want %s", err, notAdded)
	}
	if _, err := files.Read(ctxT(t), strangerWT, "b.txt"); !isCode(err, notAdded) {
		t.Errorf("Read in its worktree = %v, want %s", err, notAdded)
	}
	if st := git.Status(ctxT(t), strangerWT); st.IsRepo || st.ErrorCode != notAdded {
		t.Errorf("Status of its worktree = %+v, want %s", st, notAdded)
	}
	if src := git.TaskSource(ctxT(t), stranger, "T1"); src.Kind == "worktree" || src.ErrorCode == "" {
		t.Errorf("TaskSource of an unsynced project = %+v, want a refusal", src)
	}
	if l := git.TaskDiff(ctxT(t), stranger, "T1"); len(l.Files) != 0 || l.ErrorCode == "" {
		t.Errorf("TaskDiff of an unsynced project = %+v, want a refusal", l)
	}
	if _, err := c.Terminals().Open(ctxT(t), strangerWT, []string{"/bin/sh", "-c", "pwd"}, workspace.Size{Cols: 80, Rows: 24}); !isCode(err, notAdded) {
		t.Errorf("Open in its worktree = %v, want %s", err, notAdded)
	}
}
