package worktree

// The base a task's work is reviewed and guarded against is a commit orch
// reads itself and keeps in memory: every worktree shares one repository, so a
// task's agent can point main, origin/main or any remote ref at its own work.
// A commit older than the base only makes the change larger.

import "strings"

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

// noteBase records what taskID's work is compared against: what origin has for
// baseBranch, asked of origin itself, else the last commit orch saw there or
// landed. The local ref is read only when there is neither and read is true:
// at a dispatch, never after an agent has worked on the task.
func (m *Manager) noteBase(taskID, baseBranch string, read bool) {
	sha := m.remoteBase(taskID, baseBranch)
	m.mu.Lock()
	if sha != "" {
		m.trusted[baseBranch] = sha
	} else {
		sha = m.trusted[baseBranch]
	}
	m.mu.Unlock()
	if sha == "" && read {
		out, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+baseBranch+"^{commit}")
		if err != nil {
			return
		}
		sha = strings.TrimSpace(out)
		m.mu.Lock()
		m.trusted[baseBranch] = sha
		m.mu.Unlock()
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
	out, err := m.run(taskID, "git", "ls-remote", "origin", "refs/heads/"+baseBranch)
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
			return ""
		}
	}
	return fields[0]
}

// landed moves the base orch trusts to the commit a land made, when it was
// made on that base. When something else moved the branch since, the old one
// stays: what it brought is reviewed again, never taken for the base.
func (m *Manager) landed(baseBranch, parent, commit string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.trusted[baseBranch] == parent {
		m.trusted[baseBranch] = commit
	}
}

// Published are the commits origin's branches are at, as origin says: what it
// has is already out, and no ref here can be trusted to say what that is. Nil
// when it cannot be asked. Those this clone lacks are among them.
func (m *Manager) Published(taskID string) []string {
	out, err := m.run(taskID, "git", "ls-remote", "--heads", "origin")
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
