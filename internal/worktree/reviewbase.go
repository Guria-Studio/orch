package worktree

// The base a task's work is reviewed and guarded against is a commit orch
// reads itself and keeps in memory: every worktree shares one repository, so a
// task's agent can point main, origin/main or any remote ref at its own work.
// With push on it is what origin says it has; with none, what the branch was
// at the task's first dispatch, moved only by orch's own lands. A commit older
// than the base only makes the change larger.

import (
	"log/slog"
	"strings"
	"time"
)

// lsRemoteTimeout bounds asking origin what it has: offline, or behind a VPN
// that is down, orch goes on with what it last knew.
const lsRemoteTimeout = 20 * time.Second

// Commits are the base taskID's work is compared against and the commit its
// own work starts at, each "" when this process has none.
func (m *Manager) Commits(taskID string) (base, start string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.base[taskID], m.start[taskID]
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
	} else if sha = m.landedOn(baseBranch, m.base[taskID]); sha == "" {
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
	if err != nil {
		slog.Warn("worktree: origin could not be asked for the base; comparing with what orch last knew: "+
			"the commit recorded for the task, else what origin last answered, else the local branch",
			"task_id", taskID, "branch", baseBranch, "err", err)
		return ""
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return ""
	}
	has := func() bool {
		_, err := m.run(taskID, "git", "cat-file", "-e", fields[0]+"^{commit}")
		return err == nil
	}
	if !has() {
		if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil || !has() {
			return ""
		}
	}
	return fields[0]
}

// landed records a land orch made: commit on top of parent.
func (m *Manager) landed(baseBranch, parent, commit string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lands[baseBranch] == nil {
		m.lands[baseBranch] = map[string]string{}
	}
	m.lands[baseBranch][parent] = commit
}

// landedOn is base moved by the lands orch made on it, one after another, ""
// for "". What something else put on the branch ends the chain: a task that
// takes it in is charged with it. m.mu is held.
func (m *Manager) landedOn(baseBranch, base string) string {
	lands := m.lands[baseBranch]
	for range len(lands) {
		next, ok := lands[base]
		if !ok {
			break
		}
		base = next
	}
	return base
}

// askOrigin is `git ls-remote --heads origin`, bounded by lsRemoteTimeout.
func (m *Manager) askOrigin(taskID string, refs ...string) (string, error) {
	return m.runWithin(min(m.timeout, lsRemoteTimeout), nil, taskID,
		append([]string{"git", "ls-remote", "--heads", "origin"}, refs...)...)
}

// Published are the commits origin's branches are at, as origin says: what it
// has is already out, and no ref here can be trusted to say what that is. Nil
// when there is no origin or it cannot be asked: nothing then counts as
// published. Those this clone lacks are among them.
func (m *Manager) Published(taskID string) []string {
	if _, err := m.run(taskID, "git", "remote", "get-url", "origin"); err != nil {
		return nil
	}
	out, err := m.askOrigin(taskID)
	if err != nil {
		slog.Warn("worktree: origin could not be asked what it has; none of the task's commits counts as published, "+
			"so all of them are checked and kept", "task_id", taskID, "err", err)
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
