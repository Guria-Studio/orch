package worktree

// The base a task's work is reviewed and guarded against is a commit orch
// reads itself and keeps in memory: every worktree shares one repository, so a
// task's agent can point main, origin/main or any remote ref at its own work.
// With push on it is what origin says it has; with none, what the branch was
// at the task's first dispatch, moved only by orch's own lands. A commit older
// than the base only makes the change larger.

import (
	"errors"
	"log/slog"
	"strings"
	"time"
)

// lsRemoteTimeout bounds asking origin what it has: offline, or behind a VPN
// that is down, orch goes on with what it last knew.
const lsRemoteTimeout = 20 * time.Second

// originRetry is how long an origin that did not answer is left alone.
const originRetry = time.Minute

var errOriginDown = errors.New("origin did not answer a moment ago")

// Commits are the base taskID's work is compared against and the commit its
// own work starts at, each "" when this process has none.
func (m *Manager) Commits(taskID string) (base, start string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.standing(m.base[taskID]), m.start[taskID]
}

// RestoreCommits takes what an earlier run recorded at dispatch, where this
// process has nothing of its own.
func (m *Manager) RestoreCommits(taskID, base, start string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base[taskID] == "" && base != "" {
		m.base[taskID] = base
	}
	if m.start[taskID] == "" && start != "" {
		m.start[taskID] = start
	}
}

// DepsCommit is where taskID's branch stood with its dependencies merged in
// and nothing of its own, "" when none was merged. Unlike the start, going on
// over the branch keeps it.
func (m *Manager) DepsCommit(taskID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deps[taskID]
}

// RestoreDepsCommit is RestoreCommits for DepsCommit.
func (m *Manager) RestoreDepsCommit(taskID, commit string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deps[taskID] == "" && commit != "" {
		m.deps[taskID] = commit
	}
}

// ResolveBase records the base of a task whose worktree was not branched from
// it here: one rebuilt from its PR's branch.
func (m *Manager) ResolveBase(taskID, baseBranch string) { m.noteBase(taskID, baseBranch, true) }

// Forget drops what taskID's work was compared against: a person reset the
// task, so its next dispatch reads the base anew.
func (m *Manager) Forget(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.base, taskID)
	delete(m.start, taskID)
	delete(m.deps, taskID)
}

// noteBase records what taskID's work is compared against: what origin has for
// baseBranch, asked of origin itself. With no push, or no answer, the task
// keeps its own, moved by orch's lands; one with none takes the last origin
// gave, and the local ref is read only when there is neither and read is true:
// at a dispatch, never after an agent has worked on the task.
func (m *Manager) noteBase(taskID, baseBranch string, read bool) {
	sha := m.remoteBase(taskID, baseBranch)
	m.mu.Lock()
	if sha != "" {
		m.seen[baseBranch] = sha
	} else if sha = m.standing(m.base[taskID]); sha == "" {
		sha = m.seen[baseBranch]
	}
	m.mu.Unlock()
	if sha == "" && read {
		out, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+baseBranch+"^{commit}")
		if err != nil {
			return
		}
		sha = strings.TrimSpace(out)
	}
	if sha != "" {
		m.mu.Lock()
		m.base[taskID] = sha
		m.mu.Unlock()
	}
}

// remoteBase is the commit origin has for baseBranch, fetched, "" with no push
// or when origin does not say.
func (m *Manager) remoteBase(taskID, baseBranch string) string {
	if !m.pushEnabled {
		return ""
	}
	out, err := m.askOrigin(taskID, "refs/heads/"+baseBranch)
	fields := strings.Fields(out)
	if err != nil || len(fields) == 0 {
		return ""
	}
	has := func() bool {
		_, err := m.run(taskID, "git", "cat-file", "-e", fields[0]+"^{commit}")
		return err == nil
	}
	if !has() {
		if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil || !has() {
			// origin may not be the address that answered any more.
			if _, err := m.run(taskID, "git", "fetch", "--", m.origin.url, baseBranch); err != nil || !has() {
				return ""
			}
		}
	}
	return fields[0]
}

// Refresh asks origin for the base again, and moves taskID's to what the
// task's work shares with that answer, what others merged and it took in not
// being its change. It only moves forward, to a descendant of the one it has.
func (m *Manager) Refresh(taskID, baseBranch string) {
	sha := m.remoteBase(taskID, baseBranch)
	if sha == "" {
		return
	}
	m.mu.Lock()
	m.seen[baseBranch] = sha
	base := m.base[taskID]
	m.mu.Unlock()
	dir, head := m.WorktreePath(taskID), "HEAD"
	if !pathExists(dir) {
		dir, head = m.root, "refs/heads/"+m.BranchName(taskID)
	}
	out, err := m.run(taskID, "git", "-C", dir, "merge-base", sha, head)
	shared := strings.TrimSpace(out)
	if err != nil || base == "" && shared != sha {
		return
	}
	if base != "" {
		if _, err := m.run(taskID, "git", "-C", dir, "merge-base", "--is-ancestor", base, shared); err != nil {
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.base[taskID] = shared
}

// Lands records the lands orch made on baseBranch, here or in earlier runs, and
// which of all it knows a person has since taken off the branch.
func (m *Manager) Lands(baseBranch string, commits []string) {
	m.mu.Lock()
	known := map[string]bool{}
	for _, c := range m.lands {
		known[c] = true
	}
	m.mu.Unlock()
	for _, c := range commits {
		if known[c] {
			continue
		}
		out, err := m.run("", "git", "rev-parse", "--verify", "--quiet", c+"^")
		if err == nil {
			m.landed(strings.TrimSpace(out), c)
			known[c] = true
		} // else not a commit of this clone
	}
	if len(known) == 0 {
		return
	}
	args := []string{"git", "rev-list", "--ignore-missing"}
	for c := range known {
		args = append(args, c)
	}
	out, err := m.run("", append(args, "--not", "refs/heads/"+baseBranch)...)
	if err != nil {
		return
	}
	gone := map[string]bool{}
	for _, c := range strings.Fields(out) {
		if known[c] {
			gone[c] = true
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gone = gone
}

// landed records a land orch made: commit on top of parent.
func (m *Manager) landed(parent, commit string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lands[parent] = commit
	delete(m.gone, commit)
}

// standing is base as the branch now has orch's lands: back off those a person
// removed, then on over those made on it, one after another; "" for "". What
// something else put on the branch ends the chain: a task that takes it in is
// charged with it. m.mu is held.
func (m *Manager) standing(base string) string {
	for m.gone[base] {
		parent := ""
		for p, c := range m.lands {
			if c == base {
				parent = p
			}
		}
		if parent == "" {
			break
		}
		base = parent
	}
	for range len(m.lands) {
		next, ok := m.lands[base]
		if !ok || m.gone[next] {
			break
		}
		base = next
	}
	return base
}

// askOrigin is `git ls-remote --heads` of the address read at the start,
// bounded by lsRemoteTimeout. An
// origin that did not answer is not asked again for originRetry.
func (m *Manager) askOrigin(taskID string, refs ...string) (string, error) {
	if err := m.trustedOrigin(); err != nil {
		return "", err
	}
	m.originMoved()
	if m.addressOf(m.origin.url) != m.origin.again {
		m.warnOnce("worktree: git now rewrites origin's address (url.<base>.insteadOf) otherwise than when the run "+
			"started; going on with what orch last knew", "origin", shown(m.origin.url))
		return "", errOriginChanged
	}
	m.mu.Lock()
	until := m.unreachable
	m.mu.Unlock()
	if m.now().Before(until) {
		return "", errOriginDown
	}
	out, err := m.runWithin(min(m.timeout, lsRemoteTimeout), nil, taskID,
		append([]string{"git", "ls-remote", "--heads", "--", m.origin.url}, refs...)...)
	if err != nil {
		m.mu.Lock()
		m.unreachable = m.now().Add(originRetry)
		m.mu.Unlock()
		slog.Warn("worktree: origin could not be asked; going on with what orch last knew: each task's recorded "+
			"base, and no commit of its own counted as published, so all are checked and kept", "task_id", taskID, "err", err)
	}
	return out, err
}

// Published are the commits origin's branches are at, as origin says: what it
// has is already out, and no ref here can be trusted to say what that is. Nil
// when there is no origin or it cannot be asked: nothing then counts as
// published. Those this clone lacks are among them.
func (m *Manager) Published(taskID string) []string {
	out, err := m.askOrigin(taskID)
	if err != nil {
		return nil
	}
	var commits []string
	for _, line := range strings.Split(out, "\n") {
		if sha, _, ok := strings.Cut(line, "\t"); ok {
			commits = append(commits, sha)
		}
	}
	return commits
}
