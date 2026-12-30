package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- Create -----------------------------------------------------------

func TestCreateReturnsWorktreePathAndRegistersBranch(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)

	path, _, err := m.Create("F2.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if path != m.WorktreePath("F2.1.T1") {
		t.Errorf("path = %q, want %q", path, m.WorktreePath("F2.1.T1"))
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("worktree dir not created: %v", err)
	}
	if !branchExists(t, root, "orch/F2.1.T1") {
		t.Errorf("branch orch/F2.1.T1 was not created")
	}
	if got := m.active["F2.1.T1"]; got != path {
		t.Errorf("active[%q] = %q, want %q", "F2.1.T1", got, path)
	}
}

// #236: a task dispatched right after its dependency's PR merged branched
// from the LOCAL base, which had never fetched that merge. Its PR conflicted,
// GitHub ran no CI on it, and the poller waited forever. With a remote, the
// worktree starts from the remote's base.
func TestCreateBranchesFromTheFreshRemoteBase(t *testing.T) {
	root := newTestRepo(t)
	remote := newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")

	// The dependency merges on the remote; the project never pulls.
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, "", "clone", "-q", "-b", "main", remote, other)
	runGit(t, other, "config", "user.email", "test@example.com")
	runGit(t, other, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(other, "dep.txt"), []byte("merged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", "-A")
	runGit(t, other, "commit", "-q", "-m", "the dependency")
	runGit(t, other, "push", "-q", "origin", "main")

	m := NewManager(root, true)
	wt, _, err := m.Create("F2.1.T9", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wt, "dep.txt")); err != nil {
		t.Errorf("the worktree lacks the dependency merged on origin: %v", err)
	}
}

// With push disabled (--no-push, or no remote to speak of) nothing is
// fetched: the local base is all there is.
func TestCreateUsesTheLocalBaseWhenPushIsDisabled(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root) // configured but empty: a fetch would fail
	m := NewManager(root, false)
	if _, _, err := m.Create("F2.1.T9", "main"); err != nil {
		t.Fatalf("Create with push disabled: %v", err)
	}
}

func TestCreateRecreatesOverAPriorRealWorktree(t *testing.T) {
	// Mirrors Python's test_create_cleans_stale_path_first, but against a
	// real prior worktree (a plain leftover directory isn't something git
	// worktree remove can clean up, so a genuine stale worktree is the only
	// faithful way to exercise this without mocking subprocess).
	root := newTestRepo(t)
	m := NewManager(root, true)

	first, _, err := m.Create("F2.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(first, "scratch.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	second, _, err := m.Create("F2.1.T1", "main")
	if err != nil {
		t.Fatalf("second Create failed: %v", err)
	}
	if second != first {
		t.Errorf("path changed across recreation: %q vs %q", first, second)
	}
	if _, err := os.Stat(filepath.Join(second, "scratch.txt")); err == nil {
		t.Errorf("stale file survived recreation — old worktree wasn't actually replaced")
	}
	if !branchExists(t, root, "orch/F2.1.T1") {
		t.Errorf("branch missing after recreation")
	}
}

func TestCreatePurgesOrphanBranchLeftByAPartialFailure(t *testing.T) {
	// The exact scenario G4.1's brief calls out: a prior `git worktree add
	// -b` created the branch ref and then failed before registering the
	// worktree directory (rate limit, disk full, ...). Simulated here by
	// creating the branch by hand with no worktree directory present.
	root := newTestRepo(t)
	m := NewManager(root, true)
	runGit(t, root, "branch", m.BranchName("F7.T1"), "main")

	path, _, err := m.Create("F7.T1", "main")
	if err != nil {
		t.Fatalf("Create should purge the orphan branch and succeed, got: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("worktree not created: %v", err)
	}
}

func TestCreateFailsOnUnknownBaseBranch(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)

	_, _, err := m.Create("F2.1.T1", "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for an unknown base branch")
	}
	var wtErr *Error
	if !errors.As(err, &wtErr) {
		t.Fatalf("error = %v (%T), want *worktree.Error", err, err)
	}
	if wtErr.TaskID != "F2.1.T1" {
		t.Errorf("TaskID = %q", wtErr.TaskID)
	}
}

// ---- CommitPending (Sprint F-6, fix #60) -------------------------------

func TestCommitPendingReturnsFalseOnCleanTree(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	if _, _, err := m.Create("F6.1.T1", "main"); err != nil {
		t.Fatal(err)
	}

	committed, err := m.CommitPending("F6.1.T1", "auto-commit")
	if err != nil {
		t.Fatal(err)
	}
	if committed {
		t.Errorf("committed = true on a clean tree, want false")
	}
}

func TestCommitPendingCommitsAndReturnsTrueOnDirtyTree(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	wt, _, err := m.Create("F6.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "agent-output.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	committed, err := m.CommitPending("F6.1.T1", "F6.1.T1: orch auto-commit")
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		t.Fatalf("committed = false on a dirty tree, want true")
	}

	log := runGit(t, wt, "log", "-1", "--pretty=%s")
	if log != "F6.1.T1: orch auto-commit\n" {
		t.Errorf("log = %q", log)
	}

	// A second call must now see a clean tree again.
	committed, err = m.CommitPending("F6.1.T1", "second")
	if err != nil {
		t.Fatal(err)
	}
	if committed {
		t.Errorf("committed = true on an already-committed tree")
	}
}

func TestCommitPendingWorksWithoutAnyGlobalGitIdentity(t *testing.T) {
	// The whole point of the inline -c user.email/-c user.name is that
	// commit_pending must work even when the ambient git config has no
	// identity configured. newTestRepo sets a repo-local identity for the
	// *outer* repo's own commits; verify the worktree commit doesn't
	// depend on it by unsetting it before calling CommitPending.
	root := newTestRepo(t)
	m := NewManager(root, true)
	wt, _, err := m.Create("F6.1.T2", "main")
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "config", "--unset", "user.email")
	runGit(t, root, "config", "--unset", "user.name")
	if err := os.WriteFile(filepath.Join(wt, "x.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	committed, err := m.CommitPending("F6.1.T2", "no ambient identity")
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		t.Fatalf("commit_pending failed without an ambient git identity")
	}
}

// #253: an agent still writing into a task's worktree path after orch has
// already removed it (see #248's re-dispatch race) recreates the directory
// as a plain one, with no `.git` file anchoring it back to the worktree.
// `git -C <wt>` then walks up and finds the main checkout's `.git` instead,
// so CommitPending must refuse to commit rather than silently landing the
// agent's file — and whatever the operator has lying around — on the main
// checkout's current branch.
func TestCommitPendingRefusesWhenTheWorktreeIsGone(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	wt, _, err := m.Create("F3.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("F3.1.T1"); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(wt, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "agent-output.txt"), []byte("late write\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "operator-scratch.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	committed, err := m.CommitPending("F3.1.T1", "F3.1.T1: orch auto-commit")
	if err == nil {
		t.Fatalf("expected an error, got committed=%v", committed)
	}
	if committed {
		t.Errorf("committed = true, want false")
	}

	log := runGit(t, root, "log", "-1", "--pretty=%s")
	if strings.Contains(log, "orch auto-commit") {
		t.Errorf("main checkout got the auto-commit: %q", log)
	}
	status := runGit(t, root, "status", "--porcelain")
	if !strings.Contains(status, "operator-scratch.txt") {
		t.Errorf("operator's scratch file got swept up:\n%s", status)
	}
}

// ---- Push ----------------------------------------------------------------

func TestPushIsNoopWhenDisabled(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	if _, _, err := m.Create("F2.1.T3", "main"); err != nil {
		t.Fatal(err)
	}
	// No `origin` remote exists at all — if Push tried to run git push
	// anyway, it would fail. Getting nil back proves it short-circuited.
	if err := m.Push("F2.1.T3"); err != nil {
		t.Errorf("Push with pushEnabled=false returned an error: %v", err)
	}
}

func TestPushSendsBranchToOrigin(t *testing.T) {
	root := newTestRepo(t)
	remote := newBareRemote(t, root)
	m := NewManager(root, true)
	wt, _, err := m.Create("F2.1.T3", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "x.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F2.1.T3", "work"); err != nil {
		t.Fatal(err)
	}

	if err := m.Push("F2.1.T3"); err != nil {
		t.Fatal(err)
	}
	if !remoteHasBranch(t, remote, m.BranchName("F2.1.T3")) {
		t.Errorf("origin does not have %s after Push", m.BranchName("F2.1.T3"))
	}
}

func TestPushFailsWithoutARemote(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	if _, _, err := m.Create("F2.1.T3", "main"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F2.1.T3"); err == nil {
		t.Fatal("expected an error pushing with no origin remote configured")
	}
}

// ---- Remove / RemoveAll ---------------------------------------------------

func TestRemoveIsNoopWhenDirectoryAbsent(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	if err := m.Remove("nonexistent-task"); err != nil {
		t.Errorf("Remove on an absent worktree returned an error: %v", err)
	}
}

func TestRemoveDeletesWorktreeAndClearsActive(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	path, _, err := m.Create("F2.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}

	if err := m.Remove("F2.1.T1"); err != nil {
		t.Errorf("Remove returned an error for a clean removal: %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("worktree dir still present after Remove: err=%v", err)
	}
	if _, ok := m.active["F2.1.T1"]; ok {
		t.Errorf("active still tracks F2.1.T1 after Remove")
	}
}

func TestRemoveAllRemovesEveryActiveWorktree(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	ids := []string{"F2.1.T1", "F2.1.T2", "F2.1.T3"}
	for _, id := range ids {
		if _, _, err := m.Create(id, "main"); err != nil {
			t.Fatal(err)
		}
	}

	withWarnings := m.RemoveAll()

	if len(withWarnings) != 0 {
		t.Errorf("RemoveAll reported warnings for a clean removal: %v", withWarnings)
	}
	for _, id := range ids {
		if m.Exists(id) {
			t.Errorf("%s still exists after RemoveAll", id)
		}
	}
	if len(m.active) != 0 {
		t.Errorf("active = %v, want empty", m.active)
	}
}

func TestRemoveAllIsNoopWithNoActiveWorktrees(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	if got := m.RemoveAll(); len(got) != 0 {
		t.Errorf("RemoveAll = %v, want none", got)
	}
}

// ---- Recreate --------------------------------------------------------------

func TestRecreateChecksOutThePushedBranch(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	m := NewManager(root, true)

	wt, _, err := m.Create("F9.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "output.txt"), []byte("agent output\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F9.T1", "work"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F9.T1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("F9.T1"); err != nil { // simulate cleanup between runs
		t.Fatal(err)
	}

	recreated, err := m.Recreate("F9.T1")
	if err != nil {
		t.Fatal(err)
	}
	if recreated != m.WorktreePath("F9.T1") {
		t.Errorf("path = %q, want %q", recreated, m.WorktreePath("F9.T1"))
	}
	// #nosec G304 -- recreated is a path this test just computed under t.TempDir().
	data, err := os.ReadFile(filepath.Join(recreated, "output.txt"))
	if err != nil {
		t.Fatalf("recreated worktree missing the pushed commit's file: %v", err)
	}
	if string(data) != "agent output\n" {
		t.Errorf("output.txt = %q", data)
	}
}

// #254: an operator (or a second orch instance) pushes a fix straight to
// origin/orch/<taskID> after a rejected auto-push. Recreate must pick up
// that pushed commit even though the local branch ref never moved — it
// fetches origin/orch/<taskID> right before checking the branch out.
func TestRecreatePicksUpCommitsPushedByAnotherClone(t *testing.T) {
	root := newTestRepo(t)
	remote := newBareRemote(t, root)
	m := NewManager(root, true)

	wt, _, err := m.Create("F9.T2", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "output.txt"), []byte("first attempt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F9.T2", "first attempt"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F9.T2"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("F9.T2"); err != nil {
		t.Fatal(err)
	}

	// Another clone (an operator's manual fix, or a second orch instance)
	// pushes a newer commit straight to origin/orch/F9.T2. The project's
	// own local orch/F9.T2 ref never sees it.
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, "", "clone", "-q", "-b", "orch/F9.T2", remote, other)
	runGit(t, other, "config", "user.email", "test@example.com")
	runGit(t, other, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(other, "output.txt"), []byte("pushed fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", "-A")
	runGit(t, other, "commit", "-q", "-m", "pushed fix")
	runGit(t, other, "push", "-q", "origin", "orch/F9.T2")

	recreated, err := m.Recreate("F9.T2")
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- recreated is a path this test just computed under t.TempDir().
	data, err := os.ReadFile(filepath.Join(recreated, "output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pushed fix\n" {
		t.Errorf("output.txt = %q, want %q (Recreate checked out the stale local branch instead of origin/orch/F9.T2)", data, "pushed fix\n")
	}
}

// ---- Exists / BranchName / WorktreePath ------------------------------------

func TestExistsReflectsDirectoryPresence(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	if m.Exists("F1") {
		t.Errorf("Exists true before Create")
	}
	if _, _, err := m.Create("F1", "main"); err != nil {
		t.Fatal(err)
	}
	if !m.Exists("F1") {
		t.Errorf("Exists false after Create")
	}
}

func TestBranchNameAndWorktreePathFormat(t *testing.T) {
	m := NewManager("/repo", true)
	if got, want := m.BranchName("F2.1.T3"), "orch/F2.1.T3"; got != want {
		t.Errorf("BranchName = %q, want %q", got, want)
	}
	if got, want := m.WorktreePath("F2.1.T3"), filepath.Join("/repo.worktrees", "F2.1.T3"); got != want {
		t.Errorf("WorktreePath = %q, want %q", got, want)
	}
}

// ---- Where worktrees live (#249) -------------------------------------------

// #249: a worktree inside the checkout sits below the project's own
// node_modules and pnpm-workspace.yaml, and Node, TypeScript and pnpm all
// walk up the ancestors looking for them. No ancestor of a worktree may be
// the project, or hold what the project holds.
func TestWorktreeHasNoProjectAncestor(t *testing.T) {
	root := newTestRepo(t)
	if err := os.MkdirAll(filepath.Join(root, "node_modules", "left-pad"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-workspace.yaml"), []byte("packages: [\".\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewManager(root, false)

	wt, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.Dir(wt), root+".worktrees"; got != want {
		t.Errorf("worktree parent = %q, want the sibling %q", got, want)
	}
	// Walk up to the directory holding the project; above it is the
	// machine's, not the test's.
	for dir := filepath.Dir(wt); dir != filepath.Dir(root); dir = filepath.Dir(dir) {
		if dir == root {
			t.Fatalf("the project %s is an ancestor of the worktree %s", root, wt)
		}
		for _, name := range []string{"node_modules", "pnpm-workspace.yaml"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				t.Errorf("%s holds %s, which module resolution from %s would find", dir, name, wt)
			}
		}
	}
}

// A project whose sibling cannot be created fails with the path in the
// error, not with whatever git says about a missing parent.
func TestCreateNamesTheSiblingItCannotCreate(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	root := newTestRepo(t)
	parent := filepath.Dir(root)
	if err := os.Chmod(parent, 0o500); err != nil { // #nosec G302 -- a test making its own temp dir read-only
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) }) // #nosec G302 -- restores the temp dir so it can be cleaned up

	_, _, err := NewManager(root, false).Create("F1.T1", "main")
	if err == nil {
		t.Fatal("Create succeeded in a read-only parent")
	}
	if !strings.Contains(err.Error(), root+".worktrees") || !errors.Is(err, os.ErrPermission) {
		t.Errorf("err = %v, want a permission error naming %s.worktrees", err, root)
	}
}

// Two layouts have no sibling to put worktrees in: a project at the
// filesystem root, whose "sibling" would sit inside it again, and a project
// whose own name ends in .worktrees, which would read as another project's
// worktree directory. Both are refused before git runs.
func TestCreateRefusesAProjectWithNoUsableSibling(t *testing.T) {
	for name, root := range map[string]string{
		"filesystem root":     string(filepath.Separator),
		"name ends in suffix": filepath.Join(t.TempDir(), "app.worktrees"),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := NewManager(root, false).Create("F1.T1", "main")
			if err == nil || !strings.Contains(err.Error(), "dispatch.worktree_mode") {
				t.Errorf("err = %v, want a refusal that says how to get out of it", err)
			}
		})
	}
}

// A worktree an older orch left inside the checkout still holds orch/<id>
// checked out, which would make `git worktree add -b` fail for that task
// forever. Create clears it, and the new one lands outside.
func TestCreateClearsAWorktreeLeftInsideTheCheckout(t *testing.T) {
	root := newTestRepo(t)
	legacy := filepath.Join(root, ".worktrees", "F1.T1")
	runGit(t, root, "worktree", "add", legacy, "-b", "orch/F1.T1", "main")
	m := NewManager(root, false)

	wt, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatalf("Create over a leftover in the old layout: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("the old worktree %s is still there: %v", legacy, err)
	}
	if wt == legacy {
		t.Errorf("Create reused the old layout %s", wt)
	}
}

// #322: a dependency reported done while its PR was still open. The
// dependent's worktree branched from main, which had none of the dependency's
// code, and the agent could neither fetch nor merge it. Create now merges each
// dependency's branch into the new worktree: the pushed one when there is a
// remote, the local one otherwise, and neither when the base already has it.
func TestCreateMergesTheUnmergedDependencyBranch(t *testing.T) {
	root := newTestRepo(t)
	remote := newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)

	// The dependency's task ran to done and pushed, but nobody merged its PR.
	depWT, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "dep.txt"), []byte("from the dependency\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F1.T1", "F1.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F1.T1"); err != nil {
		t.Fatal(err)
	}
	if !remoteHasBranch(t, remote, "orch/F1.T1") {
		t.Fatal("the dependency branch was not pushed")
	}

	wt, _, err := m.Create("F1.T2", "main", "F1.T1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wt, "dep.txt")); err != nil {
		t.Errorf("the worktree lacks the dependency's unmerged work: %v", err)
	}
}

// Without a remote the dependency's branch only exists locally, and that is
// what gets merged.
func TestCreateMergesTheLocalDependencyBranchWhenPushIsDisabled(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)

	depWT, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "dep.txt"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F1.T1", "F1.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}

	wt, _, err := m.Create("F1.T2", "main", "F1.T1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wt, "dep.txt")); err != nil {
		t.Errorf("the worktree lacks the local dependency branch: %v", err)
	}
}

// A dependency whose branch is gone — merged and deleted on the forge, or a
// task that never ran in a worktree — is not an error: its work is either in
// the base already or was never in a branch to begin with.
func TestCreateSkipsADependencyWithNoBranch(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	if _, _, err := m.Create("F1.T2", "main", "F0.T9"); err != nil {
		t.Fatalf("Create with a branchless dependency: %v", err)
	}
}

// A dependency branch that conflicts with the base cannot be merged for the
// agent; Create fails, naming the dependency, so the task blocks with the
// reason instead of running against a tree missing its dependency.
func TestCreateFailsWhenTheDependencyBranchConflicts(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)

	depWT, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "README.md"), []byte("dependency's version\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F1.T1", "F1.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}
	// main moves on the same line in the meantime.
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("main's version\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "commit", "-q", "-am", "main moves")

	_, _, err = m.Create("F1.T2", "main", "F1.T1")
	if err == nil {
		t.Fatal("Create merged a conflicting dependency branch without complaint")
	}
	if !strings.Contains(err.Error(), "F1.T1") {
		t.Errorf("the error does not name the dependency: %v", err)
	}
	if m.Exists("F1.T2") {
		t.Error("the half-merged worktree was left behind")
	}
}

// ---- Setup (#324) -----------------------------------------------------

// A worktree is a fresh checkout: no node_modules, no .venv. Setup runs in it,
// so the agent's first test run is not the one that discovers that.
func TestCreateRunsSetupInsideTheWorktree(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	m.Setup = "pwd > setup-ran"

	path, _, err := m.Create("F2.1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(path, "setup-ran")) // #nosec G304 -- the test's own worktree
	if err != nil {
		t.Fatalf("setup did not run in the worktree: %v", err)
	}
	// pwd prints $PWD, the path as Create spelled it, or the resolved one: the
	// same directory either way (macOS's temp dir is behind a symlink).
	ran, err := filepath.EvalSymlinks(strings.TrimSpace(string(got)))
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(path); ran != want {
		t.Errorf("setup ran in %q, want %q", ran, want)
	}
}

// A failed setup is a failed Create: the task blocks with the command's own
// output, and no half-prepared worktree is left behind for the next dispatch.
func TestCreateFailsAndCleansUpWhenSetupFails(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	m.Setup = "echo 'ERR_PNPM_OUTDATED_LOCKFILE' && exit 3"

	_, _, err := m.Create("F2.1.T1", "main")
	if err == nil || !strings.Contains(err.Error(), "ERR_PNPM_OUTDATED_LOCKFILE") {
		t.Fatalf("err = %v, want the setup's output", err)
	}
	if _, statErr := os.Stat(m.WorktreePath("F2.1.T1")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("worktree left behind after a failed setup: %v", statErr)
	}
	if _, ok := m.active["F2.1.T1"]; ok {
		t.Error("a worktree whose setup failed is still tracked as active")
	}
}

// The setup runs with the task's own compose project and slot (#343), so a
// setup that starts containers starts the task's, and a value the operator's
// shell exported is replaced rather than left next to it.
func TestCreateWithEnvHandsTheSetupItsEnvironment(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, true)
	t.Setenv("COMPOSE_PROJECT_NAME", "shared")
	t.Setenv("ORCH_SETUP_INHERITED", "kept")
	m.Setup = `printf '%s|%s|%s' "$COMPOSE_PROJECT_NAME" "$ORCH_TASK_SLOT" "$ORCH_SETUP_INHERITED" > setup-env`

	path, _, err := m.CreateWithEnv("F2.1.T1", "main", []string{"COMPOSE_PROJECT_NAME=usebot-f2-1-t1", "ORCH_TASK_SLOT=2"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(path, "setup-env")) // #nosec G304 -- the test's own worktree
	if err != nil {
		t.Fatalf("setup did not run: %v", err)
	}
	if want := "usebot-f2-1-t1|2|kept"; string(got) != want {
		t.Errorf("setup saw %q, want %q", got, want)
	}
}

// ChangedFiles is the task's own work: a dependency's files merged in by
// Create are not the task's edits, and naming them in its PR as out of scope
// would bury the real deviations.
func TestChangedFilesLeavesOutTheDependencyMerge(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)

	depWT, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "dep.txt"), []byte("dep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F1.T1", "F1.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}

	wt, _, err := m.Create("F1.T2", "main", "F1.T1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"own.txt", "with space.txt"} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte("mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.CommitPending("F1.T2", "F1.T2: orch auto-commit"); err != nil {
		t.Fatal(err)
	}

	got, err := m.ChangedFiles("F1.T2")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "own.txt|with space.txt" {
		t.Errorf("ChangedFiles = %q, want only the task's own two files", got)
	}

	// Another process takes the worktree over and sees the same work (#1006):
	// the pre-PR guard reads this diff, so an empty one would let it all by.
	next := NewManager(root, false)
	if _, _, err := next.Adopt("F1.T2", "asked", nil); err == nil {
		t.Error("Adopt took work whose definition nobody noted")
	}
	if err := m.Define("F1.T2", "asked"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := next.Adopt("F1.T2", "asked something else", nil); err == nil {
		t.Error("Adopt took work done for another definition")
	}
	for times := 1; times <= 2; times++ {
		if at, n, err := next.Adopt("F1.T2", "asked", nil); err != nil || at != wt || n != times {
			t.Fatalf("Adopt = %q, %d, %v; want %q, %d", at, n, err, wt, times)
		}
	}
	if got, err := next.ChangedFiles("F1.T2"); err != nil || strings.Join(got, "|") != "own.txt|with space.txt" {
		t.Errorf("ChangedFiles after Adopt = %q, %v; want the same two files", got, err)
	}
	if diff, err := next.Diff("F1.T2"); err != nil || !strings.Contains(diff, "own.txt") || strings.Contains(diff, "dep.txt") {
		t.Errorf("Diff after Adopt = %q, %v; want the task's own work", diff, err)
	}

	// Somebody pointed the branch somewhere the work did not start from.
	runGit(t, wt, "reset", "-q", "--hard", "main")
	if _, _, err := NewManager(root, false).Adopt("F1.T2", "asked", nil); err == nil {
		t.Error("Adopt took a branch that no longer holds the commit its work started from")
	}
}

// ---- Leftovers from an earlier attempt (#345) --------------------------

// #345 (1): an earlier attempt's worktree directory went away without `git
// worktree remove` (a killed run, a cleaned-up disk), so git still listed it
// and refused to delete its branch: `branch -D` failed, and `worktree add -b`
// then failed with "a branch named 'orch/<id>' already exists".
func TestCreateClearsALeftoverBranchWhoseWorktreeIsGone(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	stale := filepath.Join(t.TempDir(), "gone")
	runGit(t, root, "worktree", "add", "-q", stale, "-b", m.BranchName("F0.5.T1"), "main")
	if err := os.RemoveAll(stale); err != nil {
		t.Fatal(err)
	}

	path, _, err := m.Create("F0.5.T1", "main")
	if err != nil {
		t.Fatalf("Create over a leftover branch with no live worktree: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("worktree not created: %v", err)
	}
}

// A branch some live worktree still has checked out is somebody's work in
// progress — most likely another orch run's (#344). Create refuses, names
// where it is checked out, and leaves the branch alone.
func TestCreateRefusesABranchALiveWorktreeStillUses(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	live := filepath.Join(t.TempDir(), "live")
	runGit(t, root, "worktree", "add", "-q", live, "-b", m.BranchName("F0.5.T1"), "main")

	_, _, err := m.Create("F0.5.T1", "main")
	if err == nil {
		t.Fatal("Create took a branch a live worktree has checked out")
	}
	if !strings.Contains(err.Error(), live) {
		t.Errorf("the error does not say where the branch is checked out (%s): %v", live, err)
	}
	if _, statErr := os.Stat(live); statErr != nil {
		t.Errorf("the live worktree was touched: %v", statErr)
	}
	if !branchExists(t, root, m.BranchName("F0.5.T1")) {
		t.Error("the live worktree's branch was deleted")
	}
}

// #345 (2): the dependency's PR was squash-merged and the base moved on over
// the same lines; its branch, deleted on the remote, survived locally. Merging
// that local branch conflicts with the squashed commit that already holds its
// work. With a remote, a branch gone from it is a merged one: not merged again.
func TestCreateSkipsADependencyBranchDeletedFromTheRemote(t *testing.T) {
	root := newTestRepo(t)
	remote := newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)

	depWT, _, err := m.Create("F0.2.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "README.md"), []byte("dependency\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F0.2.T1", "F0.2.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F0.2.T1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("F0.2.T1"); err != nil {
		t.Fatal(err)
	}

	// The forge squash-merges the PR, deletes the branch, and main moves on.
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, "", "clone", "-q", "-b", "main", remote, other)
	runGit(t, other, "config", "user.email", "test@example.com")
	runGit(t, other, "config", "user.name", "Test")
	for _, content := range []string{"dependency\n", "later\n"} {
		if err := os.WriteFile(filepath.Join(other, "README.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, other, "commit", "-q", "-am", "on main: "+content)
	}
	runGit(t, other, "push", "-q", "origin", "main")
	runGit(t, other, "push", "-q", "origin", "--delete", "orch/F0.2.T1")
	if !branchExists(t, root, "orch/F0.2.T1") {
		t.Fatal("setup: the local copy of the dependency branch should survive")
	}

	wt, _, err := m.Create("F0.3.T1", "main", "F0.2.T1")
	if err != nil {
		t.Fatalf("Create merged a dependency branch the remote no longer has: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(wt, "README.md")) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "later\n" {
		t.Errorf("README.md = %q, want main's %q", got, "later\n")
	}
}

// The same squash-merge with the branch still on the remote cannot be told
// apart by git alone; that is the engine's PR check. But a dependency branch
// whose tip the base already contains (a merge commit, a fast-forward) is
// skipped by git alone.
func TestCreateSkipsADependencyTheBaseAlreadyContains(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	depWT, _, err := m.Create("F0.2.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depWT, "dep.txt"), []byte("dep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F0.2.T1", "F0.2.T1: orch auto-commit"); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "merge", "-q", "--ff-only", "orch/F0.2.T1")
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "main moves on")

	wt, _, err := m.Create("F0.3.T1", "main", "F0.2.T1")
	if err != nil {
		t.Fatal(err)
	}
	if out := runGit(t, wt, "log", "--merges", "--oneline"); strings.TrimSpace(out) != "" {
		t.Errorf("a merge commit was made for a dependency the base contains:\n%s", out)
	}
}

// TestCreateKeepsAnEarlierAttemptsUnpushedWork is #391: an attempt that
// committed its work but never pushed it (its task ended blocked: a close that
// failed, a verify send-back used up) left the only copy on orch/<id>, and the
// next Create deleted that branch with `git branch -D`. Create now keeps it
// under orch/<id>-salvage-<time>, where `orch task salvage` finds it.
func TestCreateKeepsAnEarlierAttemptsUnpushedWork(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	wt, _, err := m.Create("F0.1.T5", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "deliverable.md"), []byte("the work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F0.1.T5", "work"); err != nil {
		t.Fatal(err)
	}
	work := strings.TrimSpace(runGit(t, root, "rev-parse", m.BranchName("F0.1.T5")))
	if err := m.Remove("F0.1.T5"); err != nil {
		t.Fatal(err)
	}

	_, salvage, err := m.Create("F0.1.T5", "main")
	if err != nil {
		t.Fatalf("Create over a branch with unpushed work: %v", err)
	}

	kept := strings.Fields(runGit(t, root, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads/orch/F0.1.T5"+SalvageMarker+"*"))
	if len(kept) != 2 || kept[1] != work {
		t.Fatalf("salvage branches = %v, want one at the earlier attempt's commit %s", kept, work)
	}
	if id, ok := SalvageTaskID(kept[0]); !ok || id != "F0.1.T5" {
		t.Errorf("SalvageTaskID(%q) = %q, %v", kept[0], id, ok)
	}
	// #620: Create must hand the salvage branch name back to its caller —
	// a slog.Warn alone never reached the scheduler, so a restarted task's
	// prompt never named the branch holding its previous attempt's work.
	if salvage != kept[0] {
		t.Errorf("Create's salvage branch = %q, want %q", salvage, kept[0])
	}
}

// Work the earlier attempt pushed is safe on the remote: its branch is
// cleared as before, with no salvage copy.
func TestCreateClearsAnEarlierAttemptsPushedWork(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)
	wt, _, err := m.Create("F0.1.T6", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "deliverable.md"), []byte("the work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("F0.1.T6", "work"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F0.1.T6"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("F0.1.T6"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := m.Create("F0.1.T6", "main"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(runGit(t, root, "for-each-ref", "refs/heads/orch/F0.1.T6"+SalvageMarker+"*")); got != "" {
		t.Errorf("pushed work got a salvage copy: %s", got)
	}
}

// TestMergeBase (#438): a base that touches other files merges and is
// committed; one that edits the task's lines stops with the files and the
// base commits behind them, the merge left in progress for the agent.
func TestMergeBase(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("from T1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("T1", "T1 work"); err != nil {
		t.Fatal(err)
	}

	commitOnMain := func(file, body, subject string) {
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-q", "-m", subject)
		runGit(t, root, "push", "-q", "origin", "main")
	}

	commitOnMain("other.txt", "x\n", "T0: other (#1)")
	got, err := m.MergeBase("T1", "main")
	if err != nil || !got.Moved || len(got.Conflicts) != 0 {
		t.Fatalf("clean merge = %+v, %v; want moved, no conflicts", got, err)
	}
	if again, err := m.MergeBase("T1", "main"); err != nil || again.Moved {
		t.Errorf("merging an up-to-date base = %+v, %v; want not moved", again, err)
	}

	commitOnMain("README.md", "from T0\n", "T0: readme (#2)")
	got, err = m.MergeBase("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Conflicts) != 1 || got.Conflicts[0] != "README.md" {
		t.Errorf("conflicts = %v, want [README.md]", got.Conflicts)
	}
	if len(got.Commits) != 1 || !strings.HasSuffix(got.Commits[0], " T0: readme (#2)") {
		t.Errorf("commits = %v, want the one base commit that touched README.md", got.Commits)
	}
	if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "rev-parse", "-q", "--verify", "MERGE_HEAD")
}

// A base whose lockfile changed brings dependencies the worktree's install
// does not have: MergeBase runs the setup again, with the task's own
// environment, so the verify after it does not fail on a missing module.
// A base that leaves every lockfile alone does not pay for an install.
func TestUndoMergeDropsOnlyOrchsOwnMerge(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	commit := func(dir, file string) string {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-q", "-m", file)
		return runGit(t, dir, "rev-parse", "HEAD")
	}
	work := commit(wt, "work.txt")
	commit(root, "base.txt")
	runGit(t, root, "push", "-q", "origin", "main")

	if got, err := m.MergeBase("T1", "main"); err != nil || !got.Moved {
		t.Fatalf("merge = %+v, %v", got, err)
	}
	if err := m.UndoMerge("T1"); err != nil {
		t.Fatal(err)
	}
	if head := runGit(t, wt, "rev-parse", "HEAD"); head != work {
		t.Errorf("head = %s, want the work %s", head, work)
	}

	// Work committed on top of the merge keeps the merge with it.
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatal(err)
	}
	more := commit(wt, "more.txt")
	if err := m.UndoMerge("T1"); err != nil {
		t.Fatal(err)
	}
	if head := runGit(t, wt, "rev-parse", "HEAD"); head != more {
		t.Errorf("head = %s, want %s left alone", head, more)
	}
}

func TestMergeBaseRerunsSetupWhenALockfileChanged(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	runs := filepath.Join(t.TempDir(), "runs")
	m := NewManager(root, true)
	m.Setup = `echo "$ORCH_TASK_SLOT" >> ` + runs
	if _, _, err := m.CreateWithEnv("T1", "main", []string{"ORCH_TASK_SLOT=3"}); err != nil {
		t.Fatal(err)
	}
	commitOnMain := func(file, subject string) {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(subject+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-q", "-m", subject)
		runGit(t, root, "push", "-q", "origin", "main")
	}
	setupRuns := func() []string {
		b, err := os.ReadFile(runs) // #nosec G304 -- the test's own temp file
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(b))
	}

	commitOnMain("other.txt", "T0: other")
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatal(err)
	}
	if got := setupRuns(); len(got) != 1 {
		t.Fatalf("setup ran %d times after a base without lockfile changes, want 1 (the Create)", len(got))
	}

	commitOnMain("pnpm-lock.yaml", "T0: add a dependency")
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnMain("web/package-lock.json", "T0: add a web dependency")
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatal(err)
	}
	if got := setupRuns(); len(got) != 3 || got[1] != "3" || got[2] != "3" {
		t.Errorf("setup runs = %v, want 3 (Create and the two lockfile merges), each with the task's slot", got)
	}
}

// A setup that fails after the merge does not undo the merge: MergeBase
// reports it moved, and the verify after it says what is missing.
func TestMergeBaseKeepsTheMergeWhenTheSetupFails(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)
	if _, _, err := m.Create("T1", "main"); err != nil {
		t.Fatal(err)
	}
	m.Setup = "exit 3"
	if err := os.WriteFile(filepath.Join(root, "yarn.lock"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "T0: lock")
	runGit(t, root, "push", "-q", "origin", "main")

	got, err := m.MergeBase("T1", "main")
	if err != nil || !got.Moved {
		t.Fatalf("MergeBase = %+v, %v; want moved, no error", got, err)
	}
}

// A Manager that did not create the worktree (orch restarted, or a CI retry
// recreated it) does not know the task's compose project and slot: it skips
// the reinstall rather than run the setup against another task's containers.
func TestMergeBaseSkipsTheReinstallWithoutTheTasksEnvironment(t *testing.T) {
	root := newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	runs := filepath.Join(t.TempDir(), "runs")
	first := NewManager(root, true)
	first.Setup = `echo "slot=$ORCH_TASK_SLOT" >> ` + runs
	if _, _, err := first.CreateWithEnv("T1", "main", []string{"ORCH_TASK_SLOT=3"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "T0: lock")
	runGit(t, root, "push", "-q", "origin", "main")

	restarted := NewManager(root, true)
	restarted.Setup = first.Setup
	got, err := restarted.MergeBase("T1", "main")
	if err != nil || !got.Moved {
		t.Fatalf("MergeBase = %+v, %v; want moved, no error", got, err)
	}
	b, err := os.ReadFile(runs) // #nosec G304 -- the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Fields(string(b)); len(lines) != 1 {
		t.Errorf("setup runs = %v, want only the Create's", lines)
	}
}

// A renamed lockfile counts by either name.
func TestMergeBaseRerunsSetupWhenALockfileIsRenamed(t *testing.T) {
	root := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(root, "yarn.lock"), []byte("dep-a\ndep-b\ndep-c\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "lock")
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	runs := filepath.Join(t.TempDir(), "runs")
	m := NewManager(root, true)
	m.Setup = `echo run >> ` + runs
	if _, _, err := m.CreateWithEnv("T1", "main", nil); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "mv", "yarn.lock", "yarn.lock.old")
	runGit(t, root, "commit", "-q", "-m", "T0: drop yarn")
	runGit(t, root, "push", "-q", "origin", "main")
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(runs) // #nosec G304 -- the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Fields(string(b)); len(lines) != 2 {
		t.Errorf("setup runs = %d, want 2 (Create and the rename)", len(lines))
	}
}

// Starting a task over never deletes what a dead run's agent left uncommitted
// (#1006): it is salvaged with the commits, whatever the project's hooks say
// of half-done work, and what git cannot commit stops Create instead.
func TestCreateKeepsUncommittedWork(t *testing.T) {
	left := func(t *testing.T) (root, wt string) {
		t.Helper()
		root = newTestRepo(t)
		wt, _, err := NewManager(root, false).Create("F1.T1", "main")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "half.txt"), []byte("half done\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return root, wt
	}
	t.Run("salvaged", func(t *testing.T) {
		root, _ := left(t)
		hook := filepath.Join(root, ".git", "hooks", "pre-commit")
		if err := os.MkdirAll(filepath.Dir(hook), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a hook has to be executable
			t.Fatal(err)
		}
		wt, salvage, err := NewManager(root, false).Create("F1.T1", "main")
		if err != nil || salvage == "" {
			t.Fatalf("Create = %q, %v; want the work on a salvage branch", salvage, err)
		}
		if got := runGit(t, root, "show", salvage+":half.txt"); !strings.Contains(got, "half done") {
			t.Errorf("%s:half.txt = %q, want the uncommitted work", salvage, got)
		}
		if pathExists(filepath.Join(wt, "half.txt")) {
			t.Error("the new worktree starts with the old work in it")
		}
	})
	for name, spoil := range map[string]func(t *testing.T, root, wt string){
		"the index is locked": func(t *testing.T, root, _ string) {
			if err := os.WriteFile(filepath.Join(root, ".git", "worktrees", "F1.T1", "index.lock"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"somebody's branch is checked out": func(t *testing.T, _, wt string) { runGit(t, wt, "checkout", "-q", "-b", "mine") },
	} {
		t.Run(name, func(t *testing.T) {
			root, wt := left(t)
			spoil(t, root, wt)
			if _, _, err := NewManager(root, false).Create("F1.T1", "main"); err == nil || !strings.Contains(err.Error(), wt) {
				t.Errorf("Create err = %v, want a refusal naming %s", err, wt)
			}
			if _, err := os.Stat(filepath.Join(wt, "half.txt")); err != nil {
				t.Errorf("the uncommitted work is gone: %v", err)
			}
			if name == "the index is locked" && !pathExists(filepath.Join(root, ".git", "worktrees", "F1.T1", "index.lock")) {
				t.Error("somebody else's index.lock was deleted")
			}
		})
	}
}

// #1026: what `git status` leaves out, or git cannot commit as it is, is not
// deleted silently when a task starts over.
func TestCreateKeepsWhatGitWouldNotShow(t *testing.T) {
	put := func(t *testing.T, path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil { // #nosec G306 -- one of them is a hook
			t.Fatal(err)
		}
	}
	commit := func(t *testing.T, dir string) {
		t.Helper()
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "work")
	}
	nested := func(t *testing.T, wt string) string {
		t.Helper()
		put(t, filepath.Join(wt, "app", "main.txt"), "mine\n")
		runGit(t, filepath.Join(wt, "app"), "init", "-q")
		return filepath.Join(wt, "app")
	}
	for _, tc := range []struct {
		name  string
		leave func(t *testing.T, root, wt string)
		kept  string // the file the salvage branch holds
		// refused is what the error names when nothing is deleted instead.
		refused string
	}{
		{name: "status.showUntrackedFiles=no", kept: "half.txt", leave: func(t *testing.T, root, wt string) {
			runGit(t, root, "config", "status.showUntrackedFiles", "no")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
		}},
		{name: "commits on a detached HEAD", kept: "half.txt", leave: func(t *testing.T, _, wt string) {
			runGit(t, wt, "checkout", "-q", "--detach")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
			commit(t, wt)
		}},
		{name: "commits on a branch of its own", kept: "half.txt", leave: func(t *testing.T, _, wt string) {
			runGit(t, wt, "checkout", "-q", "-b", "mine")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
			commit(t, wt)
		}},
		{name: "the task's branch renamed", kept: "half.txt", leave: func(t *testing.T, _, wt string) {
			runGit(t, wt, "branch", "-m", "mine")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
			commit(t, wt)
		}},
		{name: "signing fails", kept: "half.txt", leave: func(t *testing.T, root, wt string) {
			runGit(t, root, "config", "commit.gpgsign", "true")
			runGit(t, root, "config", "gpg.program", "/usr/bin/false")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
		}},
		{name: "a hook --no-verify does not skip fails", kept: "half.txt", leave: func(t *testing.T, root, wt string) {
			put(t, filepath.Join(root, ".git", "hooks", "prepare-commit-msg"), "#!/bin/sh\nexit 1\n")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
		}},
		{name: "only the feedback file", leave: func(t *testing.T, _, wt string) {
			put(t, filepath.Join(wt, FeedbackFile), "fix it\n")
		}},
		{name: "a repository inside", refused: "app/", leave: func(t *testing.T, _, wt string) { commit(t, nested(t, wt)) }},
		{name: "a repository inside with no commit", refused: "app/", leave: func(t *testing.T, _, wt string) { nested(t, wt) }},
		{name: "a repository inside, committed as a pointer", refused: "app/", leave: func(t *testing.T, _, wt string) {
			commit(t, nested(t, wt))
			commit(t, wt)
		}},
		// The commit works, and still leaves work behind.
		{name: "a submodule with changes in it", refused: "some of it cannot be committed", leave: func(t *testing.T, _, wt string) {
			app := nested(t, wt)
			commit(t, app)
			put(t, filepath.Join(wt, ".gitmodules"), "[submodule \"app\"]\n\tpath = app\n\turl = ./app\n")
			commit(t, wt)
			put(t, filepath.Join(app, "main.txt"), "changed\n")
			put(t, filepath.Join(wt, "half.txt"), "mine\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newTestRepo(t)
			wt, _, err := NewManager(root, false).Create("F1.T1", "main")
			if err != nil {
				t.Fatal(err)
			}
			tc.leave(t, root, wt)
			_, salvage, err := NewManager(root, false).Create("F1.T1", "main")
			if tc.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refused) || !strings.Contains(err.Error(), wt) {
					t.Errorf("Create err = %v, want a refusal naming %s and %s", err, tc.refused, wt)
				}
				if !pathExists(filepath.Join(wt, "app", "main.txt")) {
					t.Error("the work is gone")
				}
				return
			}
			if err != nil || (salvage == "") != (tc.kept == "") {
				t.Fatalf("Create = %q, %v; want a salvage branch: %v", salvage, err, tc.kept != "")
			}
			if tc.kept != "" {
				if got := runGit(t, root, "show", salvage+":"+tc.kept); got != "mine\n" {
					t.Errorf("%s:%s = %q, want the work", salvage, tc.kept, got)
				}
				if id, ok := SalvageTaskID(salvage); !ok || id != "F1.T1" {
					t.Errorf("SalvageTaskID(%q) = %q, %v", salvage, id, ok)
				}
			}
		})
	}
}

// #1026: git would commit a repository inside the worktree as a pointer, and
// its files would go with the worktree.
func TestCommitPendingRefusesARepositoryInside(t *testing.T) {
	m := NewManager(newTestRepo(t), false)
	wt, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(wt, "app")
	runGit(t, wt, "init", "-q", app)
	runGit(t, app, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x")
	if _, err := m.CommitPending("F1.T1", "work"); err == nil || !strings.Contains(err.Error(), "app/") {
		t.Errorf("CommitPending err = %v, want it to name app/", err)
	}
}

// #1026: only takeovers in a row that ended with no verdict count.
func TestDefineForgetsTheTakeovers(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	if _, _, err := m.Create("F1.T1", "main"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.Define("F1.T1", "asked"); err != nil {
			t.Fatal(err)
		}
		for want := 1; want <= 2; want++ {
			if _, n, err := NewManager(root, false).Adopt("F1.T1", "asked", nil); err != nil || n != want {
				t.Errorf("Adopt = %d, %v; want %d", n, err, want)
			}
		}
	}
}

// #1026: a CI retry rebuilds the worktree from what was pushed, and keeps what
// was not.
func TestRecreateKeepsUnpushedWork(t *testing.T) {
	root := newTestRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, root, "init", "-q", "--bare", remote)
	runGit(t, root, "remote", "add", "origin", remote)
	runGit(t, root, "push", "-q", "origin", "main")
	m := NewManager(root, true)
	wt, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Push("F1.T1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "half.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Recreate("F1.T1"); err != nil {
		t.Fatal(err)
	}
	branch := strings.TrimSpace(runGit(t, root, "for-each-ref", "--format=%(refname:short)", "refs/heads/orch/F1.T1"+SalvageMarker+"*"))
	if branch == "" || runGit(t, root, "show", branch+":half.txt") != "mine\n" {
		t.Errorf("salvage branch %q does not hold the unpushed work", branch)
	}
}

// What a build leaves inside a submodule is not this repository's to commit,
// and is no reason to refuse the task's work.
func TestCommitPendingIgnoresABuiltSubmodule(t *testing.T) {
	m := NewManager(newTestRepo(t), false)
	wt, _, err := m.Create("F1.T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(wt, "app")
	runGit(t, wt, "init", "-q", app)
	runGit(t, app, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x")
	for _, f := range []struct{ path, body string }{
		{filepath.Join(wt, ".gitmodules"), "[submodule \"app\"]\n\tpath = app\n\turl = ./app\n"},
		{filepath.Join(app, "built.o"), "x"},
	} {
		if err := os.WriteFile(f.path, []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, wt, "add", ".gitmodules", "app")
	for _, want := range []bool{true, false} {
		if got, err := m.CommitPending("F1.T1", "work"); err != nil || got != want {
			t.Errorf("CommitPending = %v, %v; want %v", got, err, want)
		}
	}
}

// Work that is not on orch/<id> would be left out of what is published. An
// agent that only looked elsewhere has nothing there.
func TestCommitPendingWantsTheTasksBranch(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		work bool
		want string // in the error, "" for none
	}{
		{"a detached HEAD", []string{"checkout", "-q", "--detach"}, true, "a detached HEAD"},
		{"a branch of its own", []string{"checkout", "-q", "-b", "mine"}, true, "mine"},
		{"the branch renamed", []string{"branch", "-m", "mine"}, true, "mine"},
		{"a detached HEAD with nothing on it", []string{"checkout", "-q", "--detach"}, false, ""},
		{"an earlier commit of the branch", []string{"checkout", "-q", "--detach", "HEAD~1"}, false, "a detached HEAD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewManager(newTestRepo(t), false)
			wt, _, err := m.Create("F1.T1", "main")
			if err != nil {
				t.Fatal(err)
			}
			commit := func() {
				runGit(t, wt, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x")
			}
			commit() // so there is an earlier commit to go back to
			runGit(t, wt, tc.args...)
			if tc.work {
				commit()
			}
			_, err = m.CommitPending("F1.T1", "work")
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), "is on "+tc.want+" (") {
				t.Errorf("CommitPending err = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// A task sent back after its PR was squash-merged and the branch deleted
// there: the next attempt starts from the merged work, pushes, and keeps no
// salvage of what the base already holds (F30.4.T6).
func TestCreateAfterASquashMergeAndADeletedBranch(t *testing.T) {
	for name, pruned := range map[string]bool{"tracking ref left": false, "tracking ref pruned": true} {
		t.Run(name, func(t *testing.T) {
			root := newTestRepo(t)
			remote := newBareRemote(t, root)
			runGit(t, root, "push", "-q", "origin", "main")
			m := NewManager(root, true)
			attempt := func(file string) {
				t.Helper()
				wt, salvage, err := m.Create("T1", "main")
				// A ref pruned beforehand leaves nothing to tell that the
				// commits were pushed: they are kept, which loses nothing.
				if err != nil || salvage != "" && !pruned {
					t.Fatalf("Create = salvage %q, %v", salvage, err)
				}
				if err := os.WriteFile(filepath.Join(wt, file), []byte(file), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := m.CommitPending("T1", file); err != nil {
					t.Fatal(err)
				}
				if err := m.Push("T1"); err != nil {
					t.Fatalf("Push: %v", err)
				}
			}
			attempt("first.txt")
			// The forge squash-merges and deletes the branch.
			squash := strings.TrimSpace(runGit(t, remote, "-c", "user.email=f@f", "-c", "user.name=f",
				"commit-tree", "orch/T1^{tree}", "-p", "main", "-m", "squash"))
			runGit(t, remote, "update-ref", "refs/heads/main", squash)
			runGit(t, remote, "update-ref", "-d", "refs/heads/orch/T1")
			if pruned {
				runGit(t, root, "update-ref", "-d", "refs/remotes/origin/orch/T1")
			}
			attempt("second.txt")
			runGit(t, remote, "cat-file", "-e", "orch/T1:first.txt")
		})
	}
}

// Reopen checks out the branch a blocked attempt left, as it is: with no
// remote its commits are the only copy, and none is set aside.
func TestReopenChecksOutTheKeptBranch(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "work.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("T1", "work"); err != nil {
		t.Fatal(err)
	}
	head, err := m.Tip("T1")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}

	got, err := NewManager(root, false).Reopen("T1", "main", nil)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if now, err := m.Tip("T1"); err != nil || now != head {
		t.Errorf("branch at %q, %v; want %q", now, err, head)
	}
	if _, err := os.Stat(filepath.Join(got, "work.txt")); err != nil {
		t.Errorf("the unpushed work is not there: %v", err)
	}
	if out := runGit(t, root, "branch", "--list", "*salvage*"); strings.TrimSpace(out) != "" {
		t.Errorf("salvage branches: %s", out)
	}
	blobs, err := m.Blobs("T1", head, []string{"work.txt", "gone.txt"})
	want := strings.TrimSpace(runGit(t, root, "rev-parse", head+":work.txt"))
	if err != nil || blobs["work.txt"] != want || blobs["gone.txt"] != "" || len(blobs) != 2 {
		t.Errorf("Blobs = %v, %v", blobs, err)
	}
	if _, err := NewManager(root, false).Reopen("T2", "main", nil); err == nil {
		t.Error("Reopen of a task with no branch worked")
	}
}
