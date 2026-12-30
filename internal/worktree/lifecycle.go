package worktree

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/guard"
)

// PurgeOrphanBranch best-effort deletes the local branch for taskID's
// worktree. Exported (not just inlined into Create) so a caller — or a
// test — can reproduce the F-7 cleanup (issue #71) on its own: a prior
// `git worktree add -b` may have created the branch ref before failing
// (rate limit, sqlite contention, a partial disk write), and Remove only
// cleans up the worktree directory, leaving the branch behind. Without
// purging it first, the next Create fails with "a branch named ... already
// exists" and the task blocks permanently.
//
// Unlike Remove, a failure here is not logged: "the branch doesn't exist"
// (git exits 1) is the expected outcome on every normal Create — logging
// it would mean a WARN line on every single task, training whoever reads
// the log to ignore them. The error is still returned rather than
// swallowed inside this function, so a caller with reason to care about a
// specific failure mode can inspect it.
func (m *Manager) PurgeOrphanBranch(taskID string) error {
	return m.runBestEffort(taskID, "git", "branch", "-D", m.BranchName(taskID))
}

// clearLeftoverBranch deletes orch/<taskID> when an earlier attempt left it
// behind and nothing uses it, so `git worktree add -b` can create it afresh —
// unless it holds commits that neither start nor any remote has, which are
// renamed to a salvage branch instead (#391).
//
// PurgeOrphanBranch alone was not enough (#345): when the earlier attempt's
// worktree directory vanished without `git worktree remove` — a killed run, a
// cleaned-up disk — git still lists that worktree, refuses to delete a branch
// it has checked out, and `worktree add -b` then fails with "a branch named
// ... already exists" on every dispatch. `git worktree prune` drops exactly
// those registrations (the ones whose directory is gone) and nothing else.
//
// A branch a worktree that does exist still has checked out is somebody's
// work in progress — most likely another `orch run` on the same project
// (#344) — and is left alone: Create fails, naming where it is checked out.
//
// Returns the salvage branch name when it created one, "" otherwise (#620):
// a Warn log alone never reached the caller, so a restarted task's prompt
// never named the branch holding its previous attempt's work, and side
// effects of that attempt (an already-applied DB migration, say) stayed
// live with nothing pointing back at why.
func (m *Manager) clearLeftoverBranch(taskID, start string) (string, error) {
	branch := m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return "", nil // no branch: the ordinary first dispatch
	}
	prune := []string{"git", "worktree", "prune"}
	if err := m.runBestEffort(taskID, prune...); err != nil {
		logGitWarning(taskID, prune, err)
	}
	list, err := m.run(taskID, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("worktree: listing worktrees to check who uses %s: %w", branch, err)
	}
	if at := worktreeUsing(list, branch); at != "" {
		return "", fmt.Errorf("worktree: branch %s is still checked out at %s; another orch run may be working on %s — "+
			"stop it, or run `git worktree remove %s` if nothing is", branch, at, taskID, at)
	}
	// Commits neither the new start nor origin has are the only copy of
	// an earlier attempt's work — one whose task ended blocked before a push
	// (#391). They are kept under a salvage name instead of deleted.
	out, err := m.run(taskID, append([]string{"git", "rev-list", "--count", "--ignore-missing", branch, "--not", start},
		m.Published(taskID)...)...)
	if err != nil {
		return "", fmt.Errorf("worktree: checking whether %s holds work to keep: %w", branch, err)
	}
	if n := strings.TrimSpace(out); n != "0" && !m.pushedAndTaken(taskID, start) {
		salvage, err := m.salvageAs(taskID, "", func(name string) error {
			_, err := m.run(taskID, "git", "branch", "-m", branch, name)
			return err
		})
		if err != nil {
			return "", fmt.Errorf("worktree: keeping the earlier attempt's work on %s: %w", branch, err)
		}
		slog.Warn("worktree: kept an earlier attempt's unpushed commits instead of deleting them; review them with `orch task salvage`",
			"task_id", taskID, "commits", n, "branch", salvage)
		return salvage, nil
	}
	if err := m.PurgeOrphanBranch(taskID); err != nil {
		return "", fmt.Errorf("worktree: deleting the leftover branch %s: %w", branch, err)
	}
	slog.Info("worktree: deleted a leftover branch from an earlier attempt", "task_id", taskID, "branch", branch)
	return "", nil
}

// pushedAndTaken reports that the task's branch was pushed and start holds all
// it changes: a PR squash-merged whose branch the forge deleted. The tracking
// ref alone proves nothing, an agent can write it, so the content is compared
// too; when git cannot tell, the branch is kept.
func (m *Manager) pushedAndTaken(taskID, start string) bool {
	branch := "refs/heads/" + m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "merge-base", "--is-ancestor", branch, "refs/remotes/origin/"+m.BranchName(taskID)); err != nil {
		return false
	}
	merged, conflicts, err := m.mergeTree(start, branch, start)
	if err != nil || len(conflicts) > 0 {
		return false
	}
	tree, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", start+"^{tree}")
	return err == nil && merged == strings.TrimSpace(tree)
}

// forgetDeletedBranch drops the remote-tracking ref of a task branch origin no
// longer has (a forge deletes a merged one): --force-with-lease would expect
// it there and refuse the next attempt's push. Origin not answering changes
// nothing.
func (m *Manager) forgetDeletedBranch(taskID string) {
	ref := "refs/remotes/origin/" + m.BranchName(taskID)
	if !m.pushEnabled {
		return
	}
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", ref); err != nil {
		return
	}
	heads, err := m.askOrigin(taskID, "refs/heads/"+m.BranchName(taskID))
	// Another origin than the one asked says nothing of this ref.
	if err != nil || strings.TrimSpace(heads) != "" || m.originMoved() {
		return
	}
	args := []string{"git", "update-ref", "-d", ref}
	if err := m.runBestEffort(taskID, args...); err != nil {
		logGitWarning(taskID, args, err)
	}
}

// salvageAs makes a salvage branch of taskID with create, which must refuse a
// name that is taken (`branch`, `branch -m`; never -f or -M), and returns its
// name: orch/<id>-salvage-<time><kind>, then -02, -03… so that names taken
// within one second still sort in the order they were made.
func (m *Manager) salvageAs(taskID, kind string, create func(name string) error) (string, error) {
	base := m.BranchName(taskID) + SalvageMarker + m.now().UTC().Format("20060102T150405Z") + kind
	name := base
	for n := 2; ; n++ {
		err := create(name)
		if err == nil {
			return name, nil
		}
		if _, missing := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+name); missing != nil || n > 99 {
			return "", err // it failed for something else
		}
		name = fmt.Sprintf("%s-%02d", base, n)
	}
}

// worktreeUsing returns the path of the worktree in `git worktree list
// --porcelain` output that has branch checked out, or "".
func worktreeUsing(porcelain, branch string) string {
	path := ""
	for _, line := range strings.Split(porcelain, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch:
			return path
		}
	}
	return ""
}

// startPoint is what a new task branch starts from: the remote's base when
// there is a remote to push to, freshly fetched, else the local base.
//
// A task dispatched right after its dependency's PR merged would otherwise
// branch from a local base that never saw the merge; its PR then conflicts,
// and GitHub runs no CI on a conflicting PR (#236). A fetch that fails (no
// network, no such branch on origin) falls back to the local base with a
// warning — a stale start is a conflict to resolve later, not a reason to
// block the task now.
func (m *Manager) startPoint(taskID, baseBranch string) string {
	if !m.pushEnabled {
		return baseBranch
	}
	if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil {
		slog.Warn("worktree: fetching the base failed; branching from the local base",
			"task_id", taskID, "base", baseBranch, "error", err)
		return baseBranch
	}
	return "origin/" + baseBranch
}

// HasBranch reports whether a branch of taskID is left, here or on origin.
// Origin not answering counts what was last fetched from it, and is an error
// when that is nothing.
func (m *Manager) HasBranch(taskID string) (bool, error) {
	branch := m.BranchName(taskID)
	if m.refExists(taskID, "refs/heads/"+branch) {
		return true, nil
	}
	if _, err := m.run(taskID, "git", "remote", "get-url", "origin"); err != nil {
		return false, nil // no origin
	}
	heads, err := m.run(taskID, "git", "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		if m.refExists(taskID, "refs/remotes/origin/"+branch) {
			return true, nil
		}
		return false, err
	}
	return strings.TrimSpace(heads) != "", nil
}

func (m *Manager) refExists(taskID, ref string) bool {
	_, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

func (m *Manager) isAncestor(taskID, a, b string) bool {
	_, err := m.run(taskID, "git", "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// Holds says where commit, work of an earlier attempt at taskID, is now: on
// the task's branch, or else on its newest salvage branch that has it, "" when
// none does.
func (m *Manager) Holds(taskID, commit string) (bool, string) {
	if m.isAncestor(taskID, commit, "refs/heads/"+m.BranchName(taskID)) {
		return true, ""
	}
	// Salvage names sort in the order they were made.
	out, err := m.run(taskID, "git", "for-each-ref", "--count=1", "--sort=-refname", "--contains="+commit,
		"--format=%(refname:short)", "refs/heads/"+m.BranchName(taskID)+SalvageMarker+"*")
	if err != nil {
		return false, ""
	}
	return false, strings.TrimSpace(out)
}

// Continue is Create over the branch an earlier attempt left, here or on
// origin, whichever has the newer commits: false when neither is there. When
// each has commits the other lacks nothing is moved and it is an error. The
// task's diff is the whole branch from where it left the base, so the pre-PR
// guard reads all of it.
func (m *Manager) Continue(taskID, baseBranch string, setupEnv []string) (string, bool, error) {
	branch := m.BranchName(taskID)
	local, wtPath := "refs/heads/"+branch, m.WorktreePath(taskID)
	if err := m.clearWorktree(taskID); err != nil {
		return "", false, err
	}
	start := m.startPoint(taskID, baseBranch)
	m.noteBase(taskID, baseBranch, true)
	remote := ""
	if m.pushEnabled {
		tracking := "refs/remotes/origin/" + branch
		// Only while the branch here has all of it: it may be the only copy.
		if m.isAncestor(taskID, tracking, local) {
			m.forgetDeletedBranch(taskID)
		}
		if heads, err := m.run(taskID, "git", "ls-remote", "--heads", "origin", local); err == nil && strings.TrimSpace(heads) != "" {
			if _, err := m.run(taskID, "git", "fetch", "origin", "+"+local+":"+tracking); err != nil {
				return "", false, err
			}
			remote = tracking
		} else if err != nil && m.refExists(taskID, tracking) {
			slog.Warn("worktree: origin did not answer; going on from what was last fetched", "task_id", taskID, "error", err)
			remote = tracking
		} else if err != nil && !m.refExists(taskID, local) {
			return "", false, err
		}
	}
	switch have := m.refExists(taskID, local); {
	case !have && remote == "":
		return "", false, nil
	case !have || remote != "" && m.isAncestor(taskID, local, remote):
		if _, err := m.run(taskID, "git", "branch", "--no-track", "-f", branch, remote); err != nil {
			return "", false, err
		}
	case remote != "" && !m.isAncestor(taskID, remote, local):
		return "", false, fmt.Errorf("worktree: %s here and on origin have diverged, each with commits the other lacks: "+
			"both are kept as they are; merge one into the other, then unblock %s", branch, taskID)
	}
	if base, _ := m.Commits(taskID); base != "" {
		start = base
	}
	if err := m.checkOut(taskID, wtPath, start, setupEnv); err != nil {
		return "", false, err
	}
	return wtPath, true, nil
}

// clearWorktree removes a worktree of taskID left behind, keeping what was
// not committed there, so its branch can be checked out again.
func (m *Manager) clearWorktree(taskID string) error {
	wtPath := m.WorktreePath(taskID)
	if _, err := m.keepLeftWork(taskID); err != nil {
		return err
	}
	if pathExists(wtPath) || pathExists(filepath.Join(LegacyDir(m.root), taskID)) {
		if err := m.Remove(taskID); err != nil && pathExists(wtPath) {
			return fmt.Errorf("worktree: stale worktree at %s could not be removed: %w", wtPath, err)
		}
	}
	prune := []string{"git", "worktree", "prune"}
	if err := m.runBestEffort(taskID, prune...); err != nil {
		logGitWarning(taskID, prune, err)
	}
	_, err := m.worktreesDir()
	return err
}

// checkOut makes the worktree of taskID's branch, as it is. The task's diff
// is the branch from where it left start.
func (m *Manager) checkOut(taskID, wtPath, start string, setupEnv []string) error {
	branch := m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "worktree", "add", wtPath, branch); err != nil {
		return err
	}
	if err := m.runSetup(taskID, wtPath, setupEnv); err != nil {
		return errors.Join(err, m.Remove(taskID))
	}
	fork, err := m.run(taskID, "git", "merge-base", start, "refs/heads/"+branch)
	if err != nil {
		return errors.Join(err, m.Remove(taskID))
	}
	fork = strings.TrimSpace(fork)
	if err := m.writeNote(taskID, wtPath, startFile, fork); err != nil {
		slog.Warn("worktree: noting where the task's work starts failed; if orch dies, the next run starts the task over",
			"task_id", taskID, "error", err)
	}
	if _, err := m.run(taskID, "git", "update-ref", handedRef(taskID), "refs/heads/"+branch); err != nil {
		return errors.Join(err, m.Remove(taskID))
	}
	m.mu.Lock()
	m.active[taskID] = wtPath
	m.start[taskID] = fork
	m.setupEnv[taskID] = setupEnv
	m.mu.Unlock()
	return nil
}

// Reopen checks out the branch a blocked attempt left here, with its unpushed
// commits, as it is: nothing is fetched, moved or set aside.
func (m *Manager) Reopen(taskID, baseBranch string, setupEnv []string) (string, error) {
	if !m.refExists(taskID, "refs/heads/"+m.BranchName(taskID)) {
		return "", fmt.Errorf("worktree: there is no branch %s here", m.BranchName(taskID))
	}
	if err := m.clearWorktree(taskID); err != nil {
		return "", err
	}
	start := baseBranch
	if m.pushEnabled && m.refExists(taskID, "refs/remotes/origin/"+baseBranch) {
		start = "origin/" + baseBranch
	}
	if base, _ := m.Commits(taskID); base != "" {
		start = base
	}
	wtPath := m.WorktreePath(taskID)
	return wtPath, m.checkOut(taskID, wtPath, start, setupEnv)
}

// Blobs is each file's blob at rev, "" for one rev does not have.
func (m *Manager) Blobs(taskID, rev string, files []string) (map[string]string, error) {
	args := append([]string{"git", "--literal-pathspecs", "ls-tree", "-z", "--full-tree", rev, "--"}, files...)
	out, err := m.run(taskID, args...)
	if err != nil {
		return nil, err
	}
	blobs := make(map[string]string, len(files))
	for _, f := range files {
		blobs[f] = ""
	}
	for _, entry := range strings.Split(out, "\x00") {
		what, file, ok := strings.Cut(entry, "\t")
		if fields := strings.Fields(what); ok && len(fields) == 3 {
			blobs[file] = fields[2]
		}
	}
	return blobs, nil
}

// Create makes an isolated worktree for taskID branched off baseBranch, with
// the branch of every task in deps merged in when the base does not already
// contain it (see mergeDependency). A stale worktree directory left by a
// crashed prior run is removed first; clearLeftoverBranch then deletes the
// branch an earlier attempt left behind (see its doc comment) before
// `git worktree add -b` runs, or refuses when a live worktree still uses it.
//
// Removing the stale directory is best-effort — Create can succeed despite it
// failing — but its error is not dropped (rule 19): Remove logs it at WARN,
// and if Create goes on to fail anyway it is folded into the returned error
// via errors.Join so nothing gets lost on the path that actually matters.
//
// The second return is the salvage branch clearLeftoverBranch created to
// keep an earlier attempt's unpushed work, or "" when there was none to
// salvage (#620) — so a caller rendering this task's prompt can name it.
func (m *Manager) Create(taskID, baseBranch string, deps ...string) (string, string, error) {
	return m.CreateWithEnv(taskID, baseBranch, nil, deps...)
}

// CreateWithEnv is Create with setupEnv added to dispatch.worktree_setup's
// environment, on top of orch's own and replacing any variable of the same
// name: the engine hands it the task's COMPOSE_PROJECT_NAME and
// ORCH_TASK_SLOT (#343), so a setup that starts containers starts the
// task's own rather than a sibling's.
func (m *Manager) CreateWithEnv(taskID, baseBranch string, setupEnv []string, deps ...string) (string, string, error) {
	m.ForgetHanded(taskID)
	wtPath := m.WorktreePath(taskID)
	detached, err := m.keepLeftWork(taskID)
	if err != nil {
		return "", "", err
	}
	var cleanupErr error
	if pathExists(wtPath) || pathExists(filepath.Join(LegacyDir(m.root), taskID)) {
		cleanupErr = m.Remove(taskID)
	}
	if pathExists(wtPath) {
		// This only fires if Remove silently failed to clear a directory it
		// saw as present, which "git worktree remove --force" essentially
		// never does — kept as a hard stop rather than letting `add -b`
		// collide with it.
		return "", "", errors.Join(
			fmt.Errorf("worktree: stale worktree at %s could not be removed", wtPath),
			cleanupErr,
		)
	}

	if _, err := m.worktreesDir(); err != nil {
		return "", "", errors.Join(err, cleanupErr)
	}

	start := m.startPoint(taskID, baseBranch)
	m.noteBase(taskID, baseBranch, true)
	salvage, err := m.clearLeftoverBranch(taskID, start)
	if err != nil {
		return "", "", errors.Join(err, cleanupErr)
	}
	// After the check above: the ref is what says its commits were pushed.
	m.forgetDeletedBranch(taskID)
	if detached != "" {
		salvage = detached
	}

	if _, err := m.run(taskID, "git", "worktree", "add", wtPath, "-b", m.BranchName(taskID), start); err != nil {
		return "", "", errors.Join(err, cleanupErr)
	}
	merged := false
	for _, dep := range deps {
		did, err := m.mergeDependency(taskID, wtPath, dep)
		if err != nil {
			// Leave nothing half-merged behind: the task blocks with the
			// reason, and its next dispatch starts from a clean slate.
			return "", "", errors.Join(err, m.Remove(taskID), cleanupErr)
		}
		merged = merged || did
	}
	// What the review leaves out: read before the setup and the agent.
	depsCommit := ""
	if merged {
		out, err := m.run(taskID, "git", "-C", wtPath, "rev-parse", "HEAD")
		if err != nil {
			return "", "", errors.Join(err, m.Remove(taskID), cleanupErr)
		}
		depsCommit = strings.TrimSpace(out)
	}
	if err := m.runSetup(taskID, wtPath, setupEnv); err != nil {
		return "", "", errors.Join(err, m.Remove(taskID), cleanupErr)
	}
	// Where the agent's own work starts: after the dependency merges, so
	// ChangedFiles does not count their files as the task's.
	head, err := m.run(taskID, "git", "-C", wtPath, "rev-parse", "HEAD")
	if err != nil {
		return "", "", errors.Join(err, m.Remove(taskID), cleanupErr)
	}

	head = strings.TrimSpace(head)
	if err := m.writeNote(taskID, wtPath, startFile, head); err != nil {
		// Only a run that takes this worktree over needs it.
		slog.Warn("worktree: noting where the task's work starts failed; if orch dies, the next run starts the task over",
			"task_id", taskID, "error", err)
	}

	m.mu.Lock()
	m.active[taskID] = wtPath
	m.start[taskID] = head
	if depsCommit == "" {
		delete(m.deps, taskID)
	} else {
		m.deps[taskID] = depsCommit
	}
	m.setupEnv[taskID] = setupEnv
	m.mu.Unlock()
	return wtPath, salvage, nil
}

// keepLeftWork makes sure a branch holds everything in the worktree an earlier
// attempt left for taskID, before it is removed. It returns the salvage branch
// it made for commits the agent put on a detached HEAD or a branch of its own,
// where neither orch/<id> nor `orch task salvage` has them, or "".
func (m *Manager) keepLeftWork(taskID string) (string, error) {
	wt := m.WorktreePath(taskID)
	if m.Sandboxed && pathExists(wt) {
		if _, err := Confine(m.root, wt); err != nil {
			return "", err // nothing below may remove what could not be read
		}
	}
	if !pathExists(wt) || m.verifyWorktree(taskID, wt) != nil {
		return "", nil // not a worktree any more: git has nothing to commit it to
	}
	if err := m.keepUncommitted(taskID, wt); err != nil {
		return "", err
	}
	branch := m.BranchName(taskID)
	if m.headBranch(taskID, wt) == branch {
		return "", nil
	}
	count := append([]string{"git", "-C", wt, "rev-list", "--count", "--ignore-missing", "HEAD", "--not"}, m.Published(taskID)...)
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		count = append(count, "refs/heads/"+branch)
	}
	n, err := m.run(taskID, count...)
	if err != nil {
		return "", fmt.Errorf("worktree: checking whether %s holds commits %s lacks: %w", wt, branch, err)
	}
	if strings.TrimSpace(n) == "0" {
		return "", nil
	}
	salvage, err := m.salvageAs(taskID, "-head", func(name string) error {
		_, err := m.run(taskID, "git", "-C", wt, "branch", name, "HEAD")
		return err
	})
	if err != nil {
		return "", fmt.Errorf("worktree: keeping the commits of %s that %s lacks: %w", wt, branch, err)
	}
	slog.Warn("worktree: kept an earlier attempt's commits that were not on the task's branch; review them with `orch task salvage`",
		"task_id", taskID, "commits", strings.TrimSpace(n), "branch", salvage)
	return salvage, nil
}

// headBranch is the branch checked out in wt, "" on a detached HEAD.
func (m *Manager) headBranch(taskID, wt string) string {
	out, err := m.run(taskID, "git", "-C", wt, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// onItsBranch is an error when what is in wt is not on orch/<id>, the branch
// that gets published: the agent committed on a detached HEAD or on a branch
// of its own, or left changes there.
func (m *Manager) onItsBranch(taskID, wt string) error {
	// A person accepting the work is told, rather than have it undone.
	if op, err := m.openOperation(taskID, wt); err != nil || op != "" {
		if err != nil {
			return err
		}
		return fmt.Errorf("worktree: a %s is open in %s; finish or abort it", op, wt)
	}
	branch := m.BranchName(taskID)
	at := m.headBranch(taskID, wt)
	if at == branch {
		return nil
	}
	// The guard and the checks read HEAD and the push sends the branch, so
	// anywhere else they are the same only at the branch's tip.
	earlier := false
	if _, err := m.run(taskID, "git", "-C", wt, "merge-base", "--is-ancestor", "HEAD", "refs/heads/"+branch); err == nil {
		if dirty, err := m.uncommitted(taskID, wt); err != nil {
			return err
		} else if !dirty {
			tips, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD", "refs/heads/"+branch)
			if f := strings.Fields(tips); err != nil || len(f) == 2 && f[0] == f[1] {
				return err
			}
			earlier = true
		}
	}
	head, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--short", "HEAD")
	if err != nil {
		return err
	}
	if at == "" {
		at = "a detached HEAD"
	}
	if earlier {
		return fmt.Errorf("worktree: the folder of %s is on %s (%s), an earlier commit of %s, the branch orch publishes; run `git switch %s` in %s, then set the task to todo",
			taskID, at, strings.TrimSpace(head), branch, branch, wt)
	}
	return fmt.Errorf("worktree: the work of %s is on %s (%s), not on %s, the branch orch publishes", taskID, at, strings.TrimSpace(head), branch)
}

// keepUncommitted commits what a dead run's agent left uncommitted, so that
// clearLeftoverBranch salvages it with the rest instead of Create deleting it
// (#1006). What cannot be committed (a stale index.lock, somebody's own branch
// checked out there, a repository inside it) is an error, and the work stays
// where it is.
func (m *Manager) keepUncommitted(taskID, wt string) error {
	refuse := func(err error) error {
		return fmt.Errorf("worktree: %s holds uncommitted work that orch will not delete; commit it or remove it, then set the task to todo: %w", wt, err)
	}
	// The agent's to read, not work.
	if err := RemoveAgentFiles(wt); err != nil {
		return refuse(err)
	}
	if err := m.nestedRepos(taskID, wt); err != nil {
		return refuse(err)
	}
	// No attempt of this run's left it: it may be a person's, and stays.
	op, err := m.openOperation(taskID, wt)
	if err != nil {
		return refuse(err)
	}
	if op != "" {
		return fmt.Errorf("worktree: a %s is open in %s, which orch will not delete; finish or abort it, then set the task to todo", op, wt)
	}
	dirty, err := m.uncommitted(taskID, wt)
	if err != nil || !dirty {
		return err
	}
	branch, err := m.run(taskID, "git", "-C", wt, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return refuse(err)
	}
	if branch = strings.TrimSpace(branch); branch != m.BranchName(taskID) {
		return refuse(fmt.Errorf("it is on %s", branch))
	}
	if err := m.unresolved(taskID, wt); err != nil {
		return refuse(err)
	}
	if _, err := m.run(taskID, "git", "-C", wt, "add", "-A"); err != nil {
		return refuse(err)
	}
	// Half-done work need not pass the project's hooks, or be signed, to be kept.
	if _, err := m.run(taskID, "git", "-C", wt, "-c", "user.email=orch@local", "-c", "user.name=orch", "-c", "core.hooksPath=/dev/null",
		"commit", "--no-gpg-sign", "-m", taskID+": work left uncommitted by an earlier attempt"); err != nil {
		return refuse(err)
	}
	if dirty, err := m.uncommitted(taskID, wt); err != nil || dirty {
		return refuse(errors.Join(errors.New("some of it cannot be committed"), err))
	}
	return nil
}

// uncommitted reads the status whatever the user's git config leaves out of it.
func (m *Manager) uncommitted(taskID, wt string) (bool, error) {
	out, err := m.run(taskID, "git", "-C", wt, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	return strings.TrimSpace(out) != "", err
}

// nestedRepos is an error naming the git repositories inside wt that are not
// submodules. Git commits such a directory as a bare pointer, without its
// files, which would then go with the worktree. Ignored ones are left out,
// like any ignored file.
func (m *Manager) nestedRepos(taskID, wt string) error {
	others, err := m.run(taskID, "git", "-C", wt, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	var nested []string
	for _, p := range strings.Split(others, "\x00") {
		if strings.HasSuffix(p, "/") { // only a repository is not listed file by file
			nested = append(nested, p)
		}
	}
	// And the ones already committed as a pointer.
	staged, err := m.run(taskID, "git", "-C", wt, "ls-files", "-z", "--stage")
	if err != nil {
		return err
	}
	var submodules []string
	if pathExists(filepath.Join(wt, ".gitmodules")) {
		// It fails when the file names none.
		out, _ := m.run(taskID, "git", "-C", wt, "config", "-z", "-f", ".gitmodules", "--get-regexp", `^submodule\..*\.path$`)
		for _, kv := range strings.Split(out, "\x00") {
			_, path, _ := strings.Cut(kv, "\n")
			submodules = append(submodules, path)
		}
	}
	for _, e := range strings.Split(staged, "\x00") {
		_, p, _ := strings.Cut(e, "\t")
		if strings.HasPrefix(e, "160000 ") && !slices.Contains(submodules, p) && pathExists(filepath.Join(wt, p, ".git")) {
			nested = append(nested, p+"/")
		}
	}
	if len(nested) == 0 {
		return nil
	}
	return fmt.Errorf("%s inside it is a git repository of its own, so its files cannot be committed; remove its .git, or move it away", strings.Join(nested, ", "))
}

// Uncommitted says whether taskID's worktree holds changes no commit has.
func (m *Manager) Uncommitted(taskID string) (bool, error) {
	return m.uncommitted(taskID, m.WorktreePath(taskID))
}

// What orch notes about a worktree for a run that takes it over, in the
// worktree's own git directory: `git worktree remove` takes it away with the
// rest.
const (
	// startFile holds the commit the task's work starts from.
	startFile = "orch-start"
	// definitionFile holds what the task's agent was asked to do, hashed.
	definitionFile = "orch-definition"
	// takeoversFile holds how many times a run took the worktree over.
	takeoversFile = "orch-takeovers"
)

func (m *Manager) notePath(taskID, wt, name string) (string, error) {
	dir, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(strings.TrimSpace(dir), name), nil
}

func (m *Manager) writeNote(taskID, wt, name, value string) error {
	path, err := m.notePath(taskID, wt, name)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(value+"\n"), 0o600)
}

func (m *Manager) readNote(taskID, wt, name string) (string, error) {
	path, err := m.notePath(taskID, wt, name)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- a file of orch's in the worktree's git directory
	return strings.TrimSpace(string(raw)), err
}

// Define notes what the agent about to run in taskID's worktree is asked to
// do, for Adopt to compare, and forgets the takeovers of the work before it:
// only the ones in a row that ended with no verdict count.
func (m *Manager) Define(taskID, definition string) error {
	wt := m.WorktreePath(taskID)
	if err := m.writeNote(taskID, wt, definitionFile, definition); err != nil {
		return err
	}
	path, err := m.notePath(taskID, wt, takeoversFile)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Adopt takes over the worktree an orch that died left for taskID, with the
// agent's work in it (#1006), and returns its path and how many times that has
// happened to it, this one included. An error means it is not one Create made
// for this definition and nobody moved since: the directory is gone, it is on
// another branch, the task was changed, or where its own work starts is
// unknown (a CI retry's Recreate, or an orch from before this). Nothing is
// changed then.
func (m *Manager) Adopt(taskID, definition string, setupEnv []string) (string, int, error) {
	wt, start, err := m.adoptable(taskID, definition)
	if err != nil {
		return "", 0, err
	}
	n := 0
	if raw, err := m.readNote(taskID, wt, takeoversFile); err == nil {
		if n, err = strconv.Atoi(raw); err != nil {
			return "", 0, fmt.Errorf("worktree: reading how often %s was taken over: %w", taskID, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", 0, fmt.Errorf("worktree: reading how often %s was taken over: %w", taskID, err)
	}
	n++
	if err := m.writeNote(taskID, wt, takeoversFile, strconv.Itoa(n)); err != nil {
		return "", 0, fmt.Errorf("worktree: noting that %s was taken over: %w", taskID, err)
	}
	m.mu.Lock()
	m.active[taskID] = wt
	// What the dispatch recorded wins over the note in the worktree, which the
	// agent can write.
	if m.start[taskID] == "" {
		m.start[taskID] = start
	}
	m.setupEnv[taskID] = setupEnv
	m.mu.Unlock()
	return wt, n, nil
}

// Disown undoes Adopt, so RemoveAll leaves the worktree and what is in it.
func (m *Manager) Disown(taskID string) {
	m.mu.Lock()
	delete(m.active, taskID)
	delete(m.start, taskID)
	delete(m.setupEnv, taskID)
	m.mu.Unlock()
}

func (m *Manager) adoptable(taskID, definition string) (wt, start string, err error) {
	wt = m.WorktreePath(taskID)
	if !pathExists(wt) {
		return "", "", fmt.Errorf("worktree: the worktree for %s is gone", taskID)
	}
	if err := m.verifyWorktree(taskID, wt); err != nil {
		return "", "", err
	}
	branch, err := m.run(taskID, "git", "-C", wt, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "", "", err
	}
	if branch = strings.TrimSpace(branch); branch != m.BranchName(taskID) {
		return "", "", fmt.Errorf("worktree: the worktree for %s is on %s", taskID, branch)
	}
	start, err = m.readNote(taskID, wt, startFile)
	if err != nil {
		return "", "", fmt.Errorf("worktree: where the work of %s starts is unknown: %w", taskID, err)
	}
	if _, err := m.run(taskID, "git", "-C", wt, "merge-base", "--is-ancestor", start, "HEAD"); err != nil {
		return "", "", fmt.Errorf("worktree: the branch of %s no longer holds the commit its work started from: %w", taskID, err)
	}
	asked, err := m.readNote(taskID, wt, definitionFile)
	if err != nil {
		return "", "", fmt.Errorf("worktree: what the agent of %s was asked to do is unknown: %w", taskID, err)
	}
	if asked != definition {
		return "", "", fmt.Errorf("worktree: %s was changed since its agent did the work", taskID)
	}
	return wt, start, nil
}

// mergeDependency brings dep's branch into taskID's fresh worktree, and says
// whether it made a merge.
//
// A dependency is "done" the moment its agent says so, which is before its PR
// is merged — and its dependents are ready right then. Branching them from the
// base alone handed the agent a tree without the work it was told to build on,
// and a sandboxed agent cannot fetch or merge it in (#322). So the dependency's
// branch is merged here: origin's copy when there is a remote and the branch
// is still there (a task's Push may have raced this dispatch), else the local
// one when there is no remote.
//
// Not merged, because the work is already in the base: a branch the base
// contains, and — with a remote — a branch the remote no longer has, which is
// what a forge deleting it after the merge looks like (#345). Its local copy
// is not merged instead: after a squash merge it conflicts with the squashed
// commit that already holds the same work. A squash-merged branch still on
// the remote is the engine's to leave out of deps; git cannot tell.
//
// A merge that conflicts is returned as an error naming the dependency: the
// dependency's own PR conflicts with the base too, and that is for a person
// to resolve before the dependent can meaningfully run.
func (m *Manager) mergeDependency(taskID, wtPath, dep string) (bool, error) {
	ref, why := m.dependencyRef(taskID, dep)
	if ref == "" {
		slog.Info("worktree: not merging the dependency's branch; its work is taken to be in the base",
			"task_id", taskID, "dependency", dep, "reason", why)
		return false, nil
	}
	if _, err := m.run(taskID, "git", "-C", wtPath, "merge-base", "--is-ancestor", ref, "HEAD"); err == nil {
		slog.Debug("worktree: the base already contains the dependency's branch",
			"task_id", taskID, "dependency", dep, "ref", ref)
		return false, nil
	}
	if _, err := m.run(taskID, "git", "-C", wtPath,
		"-c", "user.email=orch@local", "-c", "user.name=orch",
		"merge", "--no-ff", "--no-edit", ref,
	); err != nil {
		abort := []string{"git", "-C", wtPath, "merge", "--abort"}
		if abortErr := m.runBestEffort(taskID, abort...); abortErr != nil {
			logGitWarning(taskID, abort, abortErr)
		}
		return false, fmt.Errorf("worktree: merging dependency %s (%s) into the worktree of %s: %w", dep, ref, taskID, err)
	}
	return true, nil
}

// dependencyRef is the freshest ref holding dep's work, or "" and why there
// is none to merge.
//
// With a remote: origin's copy of its branch when the fetch finds it; nothing
// when origin answers that it has no such branch (deleted after its PR
// merged, #345); the local branch when origin cannot be asked at all, so a
// network blip does not drop work the base may lack. Without a remote: the
// local branch, if any.
func (m *Manager) dependencyRef(taskID, dep string) (ref, why string) {
	branch := m.BranchName(dep)
	if m.pushEnabled {
		if _, err := m.run(taskID, "git", "fetch", "origin", branch); err == nil {
			return "origin/" + branch, ""
		}
		heads, err := m.run(taskID, "git", "ls-remote", "--heads", "origin", "refs/heads/"+branch)
		if err == nil && strings.TrimSpace(heads) == "" {
			return "", "the branch is gone from the remote"
		}
	}
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return branch, ""
	}
	return "", "the dependency has no branch"
}

// CommitPending stages and commits any uncommitted changes inside taskID's
// worktree, using an inline git identity so it works even when the
// project's own git config has none set. Returns false (no error) when the
// tree was already clean. Ports commit_pending (Sprint F-6, fix #60): the
// dispatched agent writes files but is never asked to commit them, so
// without this step Push would send an empty branch and Remove would
// silently discard the agent's output.
func (m *Manager) CommitPending(taskID, message string) (bool, error) {
	wt := m.WorktreePath(taskID)

	if err := m.verifyWorktree(taskID, wt); err != nil {
		return false, err
	}
	if err := m.onItsBranch(taskID, wt); err != nil {
		return false, err
	}
	if err := m.nestedRepos(taskID, wt); err != nil {
		return false, fmt.Errorf("worktree: committing the work of %s: %w", taskID, err)
	}

	if err := m.unresolved(taskID, wt); err != nil {
		return false, err
	}

	if _, err := m.run(taskID, "git", "-C", wt, "add", "-A"); err != nil {
		return false, err
	}
	// What is staged, not the status: files a build left inside a submodule
	// show there and are not this repository's to commit.
	if m.Sandboxed {
		// `add -A` leaves a moved submodule out: its entry is a 160000 one.
		left, err := m.run(taskID, "git", "-C", wt, "diff", "--raw")
		if err != nil {
			return false, err
		}
		for line := range strings.Lines(left) {
			if meta, path, _ := strings.Cut(line, "\t"); strings.HasPrefix(meta, ":160000 160000 ") {
				return false, fmt.Errorf("worktree: with dispatch.sandbox a submodule is not at its recorded commit (%s) in %s: if the task moved it, run `git add` on it; if the base moved it, `git submodule update` there", strings.TrimSpace(path), wt)
			}
		}
	}
	staged, err := m.run(taskID, "git", "-C", wt, "diff", "--cached", "--name-only")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(staged) == "" {
		return false, nil
	}
	if _, err := m.run(taskID, "git", "-C", wt,
		"-c", "user.email=orch@local", "-c", "user.name=orch",
		"commit", "-m", message,
	); err != nil {
		return false, err
	}
	return true, nil
}

// unresolved is an error when wt holds a merge nobody finished: a file that
// is unmerged, or that a merge in progress touched, still carries conflict
// markers neither side has. `git add -A` would take them for the resolution.
func (m *Manager) unresolved(taskID, wt string) error {
	list := func(args ...string) ([]string, error) {
		out, err := m.run(taskID, append([]string{"git", "-C", wt}, args...)...)
		return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), err
	}
	files, err := list("diff", "--name-only", "-z", "--diff-filter=U")
	if err != nil {
		return err
	}
	sides := []string{"HEAD"}
	if _, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
		sides = append(sides, "MERGE_HEAD")
		// Resolved in the index is not resolved in the file: a marker
		// added with `git add` is no longer unmerged.
		changed, err := list("diff", "--name-only", "-z", "--diff-filter=d", "HEAD")
		if err != nil {
			return err
		}
		files = append(files, changed...)
	}
	slices.Sort(files)
	var marked []string
	for _, file := range slices.Compact(files) {
		data, err := readRegular(filepath.Join(wt, file))
		if err != nil || !conflictMarked(string(data)) {
			continue // deleted, or a submodule: nothing to read
		}
		// One side that already reads like this is a file about markers.
		if !slices.ContainsFunc(sides, func(side string) bool {
			was, err := m.run(taskID, "git", "-C", wt, "show", side+":"+file)
			return err == nil && conflictMarked(was)
		}) {
			marked = append(marked, file)
		}
	}
	if len(marked) > 0 {
		return fmt.Errorf("worktree: the merge in %s is not resolved: conflict markers in %s", wt, strings.Join(marked, ", "))
	}
	return nil
}

func conflictMarked(content string) bool {
	content = "\n" + content
	return strings.Contains(content, "\n<<<<<<< ") && strings.Contains(content, "\n>>>>>>> ")
}

// AbortMerge undoes a merge left in progress in taskID's worktree, and
// reports whether there was one. Git will not abort over a file the merge
// brought in and somebody edited: the worktree's work is then set aside.
func (m *Manager) AbortMerge(taskID, base string) (bool, error) {
	wt := m.WorktreePath(taskID)
	if !pathExists(wt) || m.verifyWorktree(taskID, wt) != nil {
		return false, nil
	}
	if _, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err != nil {
		return false, nil
	}
	if _, err := m.run(taskID, "git", "-C", wt, "merge", "--abort"); err == nil {
		return true, nil
	}
	if _, err := m.setAside(taskID, base, "a merge"); err != nil {
		return false, err
	}
	return true, nil
}

// readRegular reads a regular file and nothing else: a link an agent made may
// lead anywhere, to /dev/zero too.
func readRegular(path string) ([]byte, error) {
	info, err := os.Lstat(path) // #nosec G703 -- a path in the worktree or its git folder; only its kind is asked
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("worktree: %s is not a regular file", path)
	}
	return os.ReadFile(path) // #nosec G304 G703 -- a path in the task's worktree or its git folder, checked regular above
}

// Marked names the files to which taskID's branch adds a conflict between it
// and base: markers closed with base's own name, which a merge of base writes,
// in what differs from their common commit, committed or not. Lines base
// already has, and markers a task writes under other names, are content.
func (m *Manager) Marked(taskID, base string) ([]string, error) {
	wt := m.WorktreePath(taskID)
	return m.marked(taskID, wt, base, "HEAD", nil, true, func(file string) ([]byte, error) {
		return readRegular(filepath.Join(wt, file))
	})
}

// MarkedOnBranch is Marked for what is committed on branch, with no worktree.
func (m *Manager) MarkedOnBranch(taskID, base, branch string) ([]string, error) {
	// A person decides here: markers of any origin are worth saying.
	return m.marked(taskID, m.root, base, branch, []string{branch}, false, func(file string) ([]byte, error) {
		out, err := m.run(taskID, "git", "-C", m.root, "show", branch+":"+file)
		return []byte(out), err
	})
}

// marked is what both read: the files of dir that differ between base's common
// commit with tip and to (the working tree when to is empty), as read has them.
func (m *Manager) marked(taskID, dir, base, tip string, to []string, byBase bool, read func(string) ([]byte, error)) ([]string, error) {
	refs := []string{base}
	if _, err := m.run(taskID, "git", "-C", dir, "rev-parse", "--verify", "--quiet", "origin/"+base); err == nil {
		refs = []string{"origin/" + base, base}
	}
	from, err := m.run(taskID, "git", "-C", dir, "merge-base", refs[0], tip)
	if err != nil {
		return nil, err
	}
	args := []string{"git", "-C", dir, "diff", "--name-only", "-z", "--diff-filter=d"}
	if m.Sandboxed {
		args = append(args, "--ignore-submodules=dirty") // a submodule's settings are the agent's
	}
	out, err := m.run(taskID, append(append(args, strings.TrimSpace(from)), to...)...)
	if err != nil {
		return nil, err
	}
	closes := func(content string) bool {
		content = "\n" + strings.ReplaceAll(content, "\r\n", "\n") + "\n"
		return conflictMarked(content) && (!byBase || strings.Contains(content, "\n>>>>>>> "+base+"\n") ||
			strings.Contains(content, "\n>>>>>>> origin/"+base+"\n"))
	}
	var marked []string
	for _, file := range strings.FieldsFunc(out, func(r rune) bool { return r == 0 }) {
		data, err := read(file)
		if err != nil || !closes(string(data)) {
			continue // a submodule, a link, or content
		}
		if !slices.ContainsFunc(refs, func(ref string) bool {
			was, err := m.run(taskID, "git", "-C", dir, "show", ref+":"+file)
			return err == nil && closes(was)
		}) {
			marked = append(marked, file)
		}
	}
	return marked, nil
}

// verifyWorktree confirms wt is still git's registered worktree for taskID,
// not a directory that outlived `git worktree remove` and got recreated by
// a still-running agent (#253). `git -C <dir>` has no notion of "this isn't
// a worktree anymore" — without a `.git` file inside wt to anchor it, it
// walks up the filesystem and resolves to the main checkout's `.git`
// instead, so CommitPending's add/commit would silently run there. Comparing
// `git -C wt rev-parse --show-toplevel` against wt itself catches exactly
// that: for a real worktree it echoes wt back; for a plain directory it
// prints the main checkout's root.
func (m *Manager) verifyWorktree(taskID, wt string) error {
	top, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("worktree: the worktree for %s no longer exists: %w", taskID, err)
	}

	top = strings.TrimSpace(top)
	wantReal, resolveErr := filepath.EvalSymlinks(wt)
	if resolveErr != nil {
		wantReal = wt
	}
	gotReal, resolveErr := filepath.EvalSymlinks(top)
	if resolveErr != nil {
		gotReal = top
	}
	if gotReal != wantReal {
		return fmt.Errorf("worktree: the worktree for %s no longer exists (resolved to %s instead of %s)", taskID, top, wt)
	}
	return nil
}

// RemoveIndexLock removes the index.lock of taskID's worktree when it was
// written at since or later, and reports whether it did. The caller knows that
// whoever wrote it is gone: a git that is alive would lose its lock.
func (m *Manager) RemoveIndexLock(taskID string, since time.Time) (bool, error) {
	wt := m.WorktreePath(taskID)
	if err := m.verifyWorktree(taskID, wt); err != nil {
		return false, err
	}
	dir, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	lock := filepath.Join(strings.TrimSpace(dir), "index.lock")
	info, err := os.Lstat(lock)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.ModTime().Before(since) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, os.Remove(lock)
}

// Push is PushKeeping for a caller with nobody to tell what was kept.
func (m *Manager) Push(taskID string) error {
	_, err := m.PushKeeping(taskID)
	return err
}

// HasRemote reports whether there is an origin to publish to.
func (m *Manager) HasRemote() bool {
	_, err := m.run("", "git", "remote", "get-url", "origin")
	return err == nil
}

// Pushes reports whether Push sends anything: false under --no-push and with no
// remote to push to.
func (m *Manager) Pushes() bool { return m.pushEnabled }

// PushForward pushes taskID's branch only as a fast-forward of what origin
// holds, and is refused otherwise, with nothing moved. A no-op like Push.
func (m *Manager) PushForward(taskID string) error {
	if !m.pushEnabled {
		return nil
	}
	ref := "refs/heads/" + m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "push", "-u", "origin", ref+":"+ref); err != nil {
		return m.refused(taskID, ref, err)
	}
	return nil
}

// refused is why a forward push of ref did not go through.
func (m *Manager) refused(taskID, ref string, cause error) error {
	branch := m.BranchName(taskID)
	tip := ""
	if heads, err := m.run(taskID, "git", "ls-remote", "--heads", "origin", ref); err == nil {
		if f := strings.Fields(heads); len(f) == 2 {
			tip = f[0]
		}
	}
	switch handed := m.handed(taskID); {
	case tip == "" || m.isAncestor(taskID, tip, ref):
		return fmt.Errorf("worktree: %s was not pushed: %w", branch, cause)
	case handed != "" && m.isAncestor(taskID, tip, handed):
		// Nothing there that the attempt was not given.
		return fmt.Errorf("worktree: %s was not pushed: the agent rewrote commits that were already published "+
			"(origin is at %.7s), which stay there; put them back under the branch here and unblock %s: %w", branch, tip, taskID, cause)
	}
	return fmt.Errorf("worktree: %s was not pushed, and what origin holds there stays: someone pushed to it; "+
		"merge it into the branch here and unblock %s: %w", branch, taskID, cause)
}

// handedRef names the tip Continue handed out for taskID. A ref, so that it
// outlives the process.
func handedRef(taskID string) string { return "refs/orch/handed/" + taskID }

// handed is the commit handedRef names, "" when there is none.
func (m *Manager) handed(taskID string) string {
	out, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", handedRef(taskID)+"^{commit}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// ForgetHanded drops what was handed out for taskID: its work is published or
// accepted, or its branch is made afresh.
func (m *Manager) ForgetHanded(taskID string) {
	args := []string{"git", "update-ref", "-d", handedRef(taskID)}
	if err := m.runBestEffort(taskID, args...); err != nil {
		logGitWarning(taskID, args, err)
	}
}

// SetAside takes the work of an attempt off taskID's branch. The branch goes
// back to what Continue handed out or, when what it pushed is not behind that,
// to the last pushed tip. With neither the branch goes, and the next attempt
// starts from the base. Whatever leaves the branch is kept on a salvage
// branch, whose name is returned, "" when nothing left. The worktree is
// removed.
func (m *Manager) SetAside(taskID string) (string, error) {
	if err := m.Remove(taskID); err != nil && pathExists(m.WorktreePath(taskID)) {
		return "", err
	}
	branch := m.BranchName(taskID)
	local := "refs/heads/" + branch
	if !m.refExists(taskID, local) {
		return "", nil
	}
	back := m.handed(taskID)
	if tracking := "refs/remotes/origin/" + branch; m.pushEnabled && m.refExists(taskID, tracking) &&
		(back == "" || !m.isAncestor(taskID, tracking, back)) {
		back = tracking
	}
	aside := ""
	if back == "" || !m.isAncestor(taskID, local, back) {
		name, err := m.salvageAs(taskID, "-aside", func(name string) error {
			_, err := m.run(taskID, "git", "branch", "--no-track", name, local)
			return err
		})
		if err != nil {
			return "", err
		}
		aside = name
	}
	if back == "" {
		_, err := m.run(taskID, "git", "branch", "-D", branch)
		return aside, err
	}
	_, err := m.run(taskID, "git", "branch", "--no-track", "-f", branch, back)
	return aside, err
}

// Replaced is a tip of a task's branch on origin that a push took off it:
// Commits of its commits are not in what was pushed, and Branch keeps them
// here. The zero value is a push that replaced nothing.
type Replaced struct {
	Branch, Commit string
	Commits        int
}

// PushKeeping pushes taskID's branch to origin, over whatever is there: a
// retried task overwrites its own previous attempt. Commits on origin that
// the branch does not have, an earlier attempt's or a person's, are first
// kept on a salvage branch; when that fails nothing is pushed. The push is
// forced only over the tip read here, and refused if it has moved. A no-op
// when the Manager was built with pushEnabled=false (no remote configured).
func (m *Manager) PushKeeping(taskID string) (Replaced, error) {
	if !m.pushEnabled {
		return Replaced{}, nil
	}
	branch := m.BranchName(taskID)
	ref := "refs/heads/" + branch
	// Where the push goes, which a fork's setup makes another repository
	// than the one fetched from.
	url, err := m.run(taskID, "git", "remote", "get-url", "--push", "origin")
	if err != nil {
		return Replaced{}, err
	}
	url = strings.TrimSpace(url)
	heads, err := m.run(taskID, "git", "ls-remote", "--heads", url, ref)
	if err != nil {
		return Replaced{}, fmt.Errorf("worktree: %s was not pushed: what origin holds there could not be read: %w", branch, err)
	}
	tip := ""
	for _, line := range strings.Split(heads, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == ref {
			tip = f[0]
		}
	}
	var replaced Replaced
	if tip != "" {
		if replaced, err = m.keepReplaced(taskID, url, tip); err != nil {
			return Replaced{}, fmt.Errorf("worktree: %s was not pushed: the commits origin holds there could not be kept: %w", branch, err)
		}
	}
	if _, err := m.run(taskID, "git", "push", "--force-with-lease="+ref+":"+tip, "-u", "origin", ref+":"+ref); err != nil {
		return Replaced{}, err
	}
	return replaced, nil
}

// keepReplaced keeps tip, the branch's tip at url, on a salvage branch when
// pushing orch/<taskID> would take commits of it off origin. A salvage branch
// that has it already is the one.
func (m *Manager) keepReplaced(taskID, url, tip string) (Replaced, error) {
	ref := "refs/heads/" + m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "cat-file", "-e", tip+"^{commit}"); err != nil {
		// Somebody else's: it has to be here to be kept.
		if _, err := m.run(taskID, "git", "fetch", url, ref); err != nil {
			return Replaced{}, err
		}
	}
	n, err := m.run(taskID, "git", "rev-list", "--count", tip, "^"+ref)
	if err != nil {
		return Replaced{}, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil || count == 0 {
		return Replaced{}, err
	}
	have, err := m.run(taskID, "git", "for-each-ref", "--contains", tip, "--format=%(refname:short)", ref+SalvageMarker+"*")
	if err != nil {
		return Replaced{}, err
	}
	if names := strings.Fields(have); len(names) > 0 {
		return Replaced{Branch: names[0], Commit: tip, Commits: count}, nil
	}
	name, err := m.salvageAs(taskID, "-remote", func(name string) error {
		_, err := m.run(taskID, "git", "branch", "--no-track", name, tip)
		return err
	})
	if err != nil {
		return Replaced{}, err
	}
	slog.Warn("worktree: kept the commits a push replaces on origin; review them with `orch task salvage`",
		"task_id", taskID, "commits", count, "branch", name)
	return Replaced{Branch: name, Commit: tip, Commits: count}, nil
}

// Remove deletes taskID's worktree directory, and the one an orch from
// before #249 left inside the checkout for the same task, which would
// otherwise keep orch/<taskID> checked out and make every later Create fail.
// A no-op if both are absent. Uses --force so a dirty tree (untracked files
// left by a failed agent) is removed without complaint. A git failure here is
// best-effort — matching Python, removal must never block a caller cleaning
// up after a task that already failed for its own reason — but is logged
// (never silenced, rule 19) and returned: a non-nil error means "removed with
// warnings" (the active-worktree bookkeeping is cleared either way), not
// that the task itself should be treated as failed.
func (m *Manager) Remove(taskID string) error {
	var errs []error
	for _, wtPath := range []string{m.WorktreePath(taskID), filepath.Join(LegacyDir(m.root), taskID)} {
		if !pathExists(wtPath) {
			continue
		}
		if m.Sandboxed {
			if _, err := Confine(m.root, wtPath); err != nil {
				errs = append(errs, err) // left for a person
				continue
			}
		}
		args := []string{"git", "worktree", "remove", "--force", wtPath}
		if err := m.runBestEffort(taskID, args...); err != nil {
			logGitWarning(taskID, args, err)
			errs = append(errs, err)
		}
	}
	err := errors.Join(errs...)
	m.mu.Lock()
	delete(m.active, taskID)
	delete(m.start, taskID)
	delete(m.setupEnv, taskID)
	m.mu.Unlock()
	return err
}

// ChangedFiles lists the files committed in taskID's worktree since Create
// handed it to the agent — the task's own work, not its dependencies'. Nil
// for a worktree Create did not make (a CI retry's Recreate), since there is
// no starting point to compare against.
func (m *Manager) ChangedFiles(taskID string) ([]string, error) {
	m.mu.Lock()
	wtPath, start := m.active[taskID], m.start[taskID]
	m.mu.Unlock()
	if wtPath == "" || start == "" {
		return nil, nil
	}
	// -z: paths verbatim, not quoted or split on the spaces they may hold.
	out, err := m.run(taskID, "git", "-C", wtPath, "diff", "--name-only", "-z", start, "HEAD")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}

// Diff is the patch of the task's own work since Create, leaving out what
// the dependency merges brought in, like ChangedFiles. It is for the guard:
// a file git takes for binary is in it as text.
func (m *Manager) Diff(taskID string) (string, error) {
	m.mu.Lock()
	wtPath, start := m.active[taskID], m.start[taskID]
	m.mu.Unlock()
	if wtPath == "" || start == "" {
		return "", nil
	}
	args := append([]string{"git", "-C", wtPath}, guard.GitAsStoredArgs...)
	return m.runWith(guard.GitAsStored, taskID, append(args, "diff", "--text", "--no-color", "--no-ext-diff", "--no-textconv", start, "HEAD")...)
}

// Recreate checks out the already-pushed branch orch/<taskID> into a fresh
// worktree at the usual path, for CI re-dispatch. Unlike Create, it does
// not branch off a base — it fetches and reuses the remote branch a prior
// run already pushed, so downstream code (context file injection, the
// per-attempt spawn) works unchanged regardless of whether the worktree is
// fresh or recreated.
//
// The fetch only moves origin/orch/<taskID>; checking out the local
// orch/<taskID> ref afterwards would silently ignore it whenever the local
// ref is stale or missing commits an operator (or another orch instance)
// pushed straight to origin (#254). `worktree add -B` resets the local
// branch to match the freshly fetched remote ref before checkout, so the
// re-dispatch always starts from what's actually on origin. If origin has
// no such branch, the fetch fails and Recreate returns an error instead of
// falling back to a possibly-stale local branch.
//
// Work an earlier attempt left here and never pushed is kept on a salvage
// branch, as Create does.
func (m *Manager) Recreate(taskID string) (string, error) {
	if _, err := m.keepLeftWork(taskID); err != nil {
		return "", err
	}
	// Clean up any stale dir first. Best-effort — Remove already logs a
	// genuine failure at WARN — but folded into the returned error via
	// errors.Join below if Recreate goes on to fail anyway (rule 19).
	cleanupErr := m.Remove(taskID)
	branch := m.BranchName(taskID)
	wtPath := m.WorktreePath(taskID)
	remoteBranch := "origin/" + branch

	if _, err := m.worktreesDir(); err != nil {
		return "", errors.Join(err, cleanupErr)
	}
	if _, err := m.run(taskID, "git", "fetch", "origin", branch); err != nil {
		return "", errors.Join(err, cleanupErr)
	}
	if _, err := m.clearLeftoverBranch(taskID, remoteBranch); err != nil {
		return "", errors.Join(err, cleanupErr)
	}
	if _, err := m.run(taskID, "git", "worktree", "add", "-B", branch, wtPath, remoteBranch); err != nil {
		return "", errors.Join(err, cleanupErr)
	}
	if err := m.runSetup(taskID, wtPath, nil); err != nil {
		return "", errors.Join(err, m.Remove(taskID), cleanupErr)
	}

	m.mu.Lock()
	m.active[taskID] = wtPath
	m.mu.Unlock()
	return wtPath, nil
}

// baseMerge is the head of a task's branch around a merge of the base.
type baseMerge struct{ before, after string }

// UndoMerge takes back the merge MergeBase committed, while it is still the
// head of the task's branch: what is left is what the branch already had, so
// no salvage branch is made for orch's own merge. Anything committed on top
// stays, merge and all.
func (m *Manager) UndoMerge(taskID string) error {
	m.mu.Lock()
	merge, ok := m.merged[taskID]
	delete(m.merged, taskID)
	m.mu.Unlock()
	wt := m.WorktreePath(taskID)
	if !ok || !pathExists(wt) || m.headBranch(taskID, wt) != m.BranchName(taskID) {
		return nil
	}
	head, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("worktree: reading the head of %s: %w", taskID, err)
	}
	if strings.TrimSpace(head) != merge.after {
		return nil
	}
	if _, err := m.run(taskID, "git", "-C", wt, "reset", "--quiet", "--keep", merge.before); err != nil {
		return fmt.Errorf("worktree: undoing the merge of the base into %s: %w", taskID, err)
	}
	return nil
}

// MergeResult is what merging the base into a task's worktree left there.
type MergeResult struct {
	// Moved reports whether the merge brought anything in: false when the
	// branch already contained the base.
	Moved bool
	// Conflicts are the paths the merge stopped on, with the merge left in
	// progress; empty when it went through.
	Conflicts []string
	// Commits are the base's commits that touched them, "<hash> <subject>".
	Commits []string
	// Unlike: the committed merge does not hold what orch's own merge of the
	// two commits does, so whoever reviewed them has not read it.
	Unlike bool
}

// MergeBase merges the freshly fetched base into taskID's worktree (#438).
// A merge, not a rebase: orch squash-merges its PRs, so the branch's history
// is flattened anyway, and a merge stops once with every conflict at once
// where a rebase stops per commit. It also keeps the push a fast-forward.
//
// A clean merge is committed. One that conflicts is left in progress, with
// the markers in the files, for the agent to resolve; committing what it
// leaves (CommitPending) concludes it. Any other failure is aborted.
func (m *Manager) MergeBase(taskID, baseBranch string) (MergeResult, error) {
	wt := m.WorktreePath(taskID)
	ref := baseBranch
	if m.pushEnabled {
		if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil {
			return MergeResult{}, fmt.Errorf("worktree: fetching %s to merge into %s: %w", baseBranch, taskID, err)
		}
		ref = "origin/" + baseBranch
	}
	before, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD")
	if err != nil {
		return MergeResult{}, fmt.Errorf("worktree: reading the head of %s: %w", taskID, err)
	}
	_, mergeErr := m.run(taskID, "git", "-C", wt,
		"-c", "user.email=orch@local", "-c", "user.name=orch",
		"merge", "--no-edit", ref)
	if mergeErr == nil {
		after, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD")
		if err != nil {
			return MergeResult{}, fmt.Errorf("worktree: reading the head of %s after the merge: %w", taskID, err)
		}
		if after != before {
			m.reinstallIfLockfileChanged(taskID, wt, before, after)
			m.mu.Lock()
			m.merged[taskID] = baseMerge{strings.TrimSpace(before), strings.TrimSpace(after)}
			m.mu.Unlock()
		}
		m.noteBase(taskID, baseBranch, false)
		unlike := after != before && m.unlike(taskID, wt, strings.TrimSpace(before), ref)
		return MergeResult{Moved: after != before, Unlike: unlike}, nil
	}
	out, err := m.run(taskID, "git", "-C", wt, "diff", "--name-only", "-z", "--diff-filter=U")
	files := strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
	if err != nil || len(files) == 0 {
		abort := []string{"git", "-C", wt, "merge", "--abort"}
		if abortErr := m.runBestEffort(taskID, abort...); abortErr != nil {
			logGitWarning(taskID, abort, abortErr)
		}
		return MergeResult{}, fmt.Errorf("worktree: merging %s into %s: %w", ref, taskID, errors.Join(mergeErr, err))
	}
	m.noteBase(taskID, baseBranch, false)
	logArgs := append([]string{"git", "-C", wt, "log", "--format=%h %s", "HEAD..MERGE_HEAD", "--"}, files...)
	log, err := m.run(taskID, logArgs...)
	if err != nil {
		// The files are what the agent needs; the commits only say why.
		slog.Warn("worktree: listing the base commits behind a conflict failed",
			"task_id", taskID, "error", err)
	}
	var commits []string
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		if line != "" {
			commits = append(commits, line)
		}
	}
	return MergeResult{Moved: true, Conflicts: files, Commits: commits}, nil
}

// unlike reports whether the merge of ref that `git merge` just committed on
// before holds other content than orch's own merge of the same two commits
// (MergeTree). A fast-forward made no merge. One that cannot be compared
// counts as unlike.
func (m *Manager) unlike(taskID, wt, before, ref string) bool {
	out, err := m.run(taskID, "git", "-C", wt, "rev-list", "--parents", "--max-count=1", "HEAD")
	c := strings.Fields(out)
	if err == nil && len(c) > 0 {
		var theirs string
		theirs, err = m.run(taskID, "git", "-C", wt, "rev-parse", "--verify", ref+"^{commit}")
		if err == nil && c[0] == strings.TrimSpace(theirs) {
			return false
		}
	}
	if err != nil || len(c) != 3 || c[1] != before {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	dir := wt
	if m.Sandboxed {
		dir = m.root // the same repository, and MergeTree names no worktree
	}
	own, err := MergeTree(ctx, dir, Merge{Ours: c[1], Theirs: c[2], Attrs: c[2]})
	if err != nil || len(own.Conflicts) > 0 {
		return true
	}
	tree, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--verify", c[0]+"^{tree}")
	return err != nil || strings.TrimSpace(tree) != own.Tree
}

// RemoveAll removes every tracked worktree, once a branch holds what is in it:
// one that waited for a retry can hold work nobody committed. A worktree whose
// work cannot be kept that way stays, and is reported. Called from the run loop's
// shutdown path (SIGTERM/drain), after — not during — the drain wait: see
// the package doc comment's caller-contract section. Returns the task IDs
// that were removed with warnings (Remove's error was non-nil — already
// logged by runBestEffort), if a caller wants to report that; a shutdown
// path that doesn't care can ignore the return.
func (m *Manager) RemoveAll() []string {
	m.mu.Lock()
	ids := make([]string, 0, len(m.active))
	for id := range m.active {
		ids = append(ids, id)
	}
	m.mu.Unlock()

	var withWarnings []string
	for _, id := range ids {
		if _, err := m.keepLeftWork(id); err != nil {
			slog.Warn("worktree: left in place at the end of the run", "task_id", id, "error", err)
			withWarnings = append(withWarnings, id)
			continue
		}
		if err := m.Remove(id); err != nil {
			withWarnings = append(withWarnings, id)
		}
	}
	return withWarnings
}

// runSetup runs m.Setup inside a fresh worktree (#324). A worktree is a clean
// checkout — no node_modules, no .venv — so without it every agent's first
// test run failed, and the agent had to decide whether installing from the
// lockfile broke its "do not touch dependencies" rule. The error carries the
// tail of the command's output, which is where an installer says why. env,
// when non-empty, is added to the inherited environment (see CreateWithEnv).
func (m *Manager) runSetup(taskID, wtPath string, env []string) error {
	if strings.TrimSpace(m.Setup) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	// #nosec G204 -- dispatch.worktree_setup is the project owner's own command.
	cmd := exec.CommandContext(ctx, "sh", "-c", m.Setup)
	cmd.Dir = wtPath
	if len(env) > 0 {
		cmd.Env = overrideEnv(os.Environ(), env)
	}
	// Its own process group, killed whole on timeout: an installer forks.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	tail := shown(strings.TrimSpace(string(out)))
	if len(tail) > 500 {
		tail = "…" + tail[len(tail)-500:]
	}
	return fmt.Errorf("worktree: dispatch.worktree_setup %q failed for %s: %w: %s", shown(m.Setup), taskID, err, tail)
}

// lockfiles are the installers' lockfiles: a merge that changes one brings
// dependencies the worktree's install does not have. Go and Cargo fetch on
// build, so go.sum and Cargo.lock are not here.
var lockfiles = map[string]bool{
	"pnpm-lock.yaml": true, "package-lock.json": true, "npm-shrinkwrap.json": true,
	"yarn.lock": true, "bun.lock": true, "bun.lockb": true,
	"uv.lock": true, "poetry.lock": true, "Pipfile.lock": true,
	"Gemfile.lock": true, "composer.lock": true,
}

// reinstallIfLockfileChanged runs the setup again when the commits a merge
// brought in changed a lockfile: another task added a dependency, and the
// verify after the merge would fail on the missing module, not on the work.
// It needs the environment Create ran the setup with; a worktree this
// Manager did not create is left alone, with a warning. A failed setup
// leaves the merge in place and is logged with its command; the verify then
// reports what is missing.
func (m *Manager) reinstallIfLockfileChanged(taskID, wt, before, after string) {
	if strings.TrimSpace(m.Setup) == "" {
		return
	}
	out, err := m.run(taskID, "git", "-C", wt, "diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(before), strings.TrimSpace(after))
	if err != nil {
		slog.Warn("worktree: listing the files a base merge changed failed; dependencies not reinstalled",
			"task_id", taskID, "error", err)
		return
	}
	var changed string
	for _, f := range strings.FieldsFunc(out, func(r rune) bool { return r == 0 }) {
		if lockfiles[filepath.Base(f)] {
			changed = f
			break
		}
	}
	if changed == "" {
		return
	}
	if m.Sandboxed {
		// The command would run the worktree's scripts, the agent's copy.
		slog.Warn("worktree: the base changed a lockfile; dispatch.sandbox is on, so orch does not run dispatch.worktree_setup again in a worktree an agent has worked in: its dependencies may be old",
			"task_id", taskID, "worktree", wt, "lockfile", changed)
		return
	}
	m.mu.Lock()
	env, known := m.setupEnv[taskID]
	m.mu.Unlock()
	if !known {
		// Without the compose project and slot Create gave it, the setup
		// could start or reset another task's containers.
		slog.Warn("worktree: the base changed a lockfile, but this worktree was not created in this run; dependencies not reinstalled — run dispatch.worktree_setup in it if its checks miss a module",
			"task_id", taskID, "worktree", wt, "lockfile", changed)
		return
	}
	slog.Info("worktree: the base changed a lockfile; running dispatch.worktree_setup again",
		"task_id", taskID, "lockfile", changed)
	if err := m.runSetup(taskID, wt, env); err != nil {
		slog.Warn("worktree: reinstalling after the base changed a lockfile failed; run dispatch.worktree_setup in the worktree, or fix the command",
			"task_id", taskID, "worktree", wt, "error", err)
	}
}

// overrideEnv is base with every variable vars sets replaced by vars' value.
func overrideEnv(base, vars []string) []string {
	set := make(map[string]bool, len(vars))
	for _, kv := range vars {
		key, _, _ := strings.Cut(kv, "=")
		set[key] = true
	}
	out := make([]string, 0, len(base)+len(vars))
	for _, kv := range base {
		if key, _, _ := strings.Cut(kv, "="); !set[key] {
			out = append(out, kv)
		}
	}
	return append(out, vars...)
}

// FeedbackFile is what orch leaves in a worktree for the agent's next attempt
// to read. It is never committed.
const FeedbackFile = ".orch-ci-feedback.md"

// PackageDiffFile is what orch leaves in a closing task's worktree: the diffs
// of its package, to review. Like FeedbackFile, never part of the work.
const PackageDiffFile = ".orch-package.diff"

// RemoveAgentFiles removes the files orch left in dir for its agent; one that
// is not there is not an error.
func RemoveAgentFiles(dir string) error {
	var errs []error
	for _, name := range []string{FeedbackFile, PackageDiffFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SalvageMarker sits between a task's branch name and a timestamp on a branch
// that keeps an earlier attempt's unpushed work (#391):
// orch/<id>-salvage-20261022T213000Z.
const SalvageMarker = "-salvage-"

// SalvageTaskID is the task a salvage branch belongs to, and whether branch
// is one. It takes the short name (`orch/F0.1.T5-salvage-…`).
func SalvageTaskID(branch string) (string, bool) {
	rest, ok := strings.CutPrefix(branch, "orch/")
	if !ok {
		return "", false
	}
	id, _, found := strings.Cut(rest, SalvageMarker)
	return id, found && id != ""
}
