package worktree

// Where orch asks what the remote has. A task's agent can write the
// repository's git configuration, so the address is read when the Manager is
// made, before any agent of the run, and asked by address. A person can change
// origin too: nothing here refuses their work, an address that cannot be asked
// means "compare with what orch last knew".

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
)

// originAddress is origin as git would fetch it: url after the person's
// insteadOf rewrites, again what git makes of url itself, which a rewrite added
// later would change.
type originAddress struct{ url, again string }

// Origin names an address without holding it, which may carry a credential.
type Origin struct {
	ID string
	// Local is an address on this machine.
	Local bool
}

func (a originAddress) named() Origin {
	if a.url == "" {
		return Origin{}
	}
	sum := sha256.Sum256([]byte(shown(a.url)))
	return Origin{ID: hex.EncodeToString(sum[:8]), Local: isLocalAddress(a.url)}
}

// isLocalAddress reports a path or a file:// URL, not ssh's host:path.
func isLocalAddress(url string) bool {
	if strings.HasPrefix(url, "file://") {
		return true
	}
	if strings.Contains(url, "://") {
		return false
	}
	host, _, colon := strings.Cut(url, ":")
	return !colon || strings.Contains(host, "/")
}

var (
	errNoOrigin      = errors.New("the repository had no origin when the run started")
	errOriginChanged = errors.New("origin is not what it was")
)

// addressOf is what git would fetch from for name, a remote or a URL.
func (m *Manager) addressOf(name string) string {
	out, err := m.run("", "git", "ls-remote", "--get-url", "--", name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (m *Manager) readOrigin() originAddress {
	if _, err := m.run("", "git", "remote", "get-url", "origin"); err != nil {
		return originAddress{}
	}
	url := m.addressOf("origin")
	return originAddress{url: url, again: m.addressOf(url)}
}

// originMoved reports that origin no longer is the address read at the start,
// and says so once.
func (m *Manager) originMoved() bool {
	now := m.addressOf("origin")
	if now == m.origin.url {
		return false
	}
	m.mu.Lock()
	warned := m.warnedMoved
	m.warnedMoved = true
	m.mu.Unlock()
	if !warned {
		slog.Warn("worktree: origin changed during this run; orch keeps asking the address it read when it started, "+
			"and the next run takes the new one", "was", shown(m.origin.url), "now", shown(now))
	}
	return true
}

// TaskOrigin is where taskID's base is asked: what an earlier dispatch
// recorded, else the address of this run.
func (m *Manager) TaskOrigin(taskID string) Origin {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o, ok := m.originOf[taskID]; ok {
		return o
	}
	return m.origin.named()
}

// RestoreOrigin takes the address an earlier run recorded for taskID. An
// origin that has turned into a local path since is not asked for that task:
// that is how an agent would answer for the remote.
func (m *Manager) RestoreOrigin(taskID string, was Origin) {
	now := m.origin.named()
	m.mu.Lock()
	defer m.mu.Unlock()
	if was.ID == "" || m.originOf[taskID].ID != "" {
		return
	}
	m.originOf[taskID] = was
	if was.ID != now.ID && now.Local && !was.Local {
		m.distrusted[taskID] = true
		slog.Warn("worktree: origin is now a local path, and was not when the task was dispatched; orch does not ask it "+
			"about this task and compares with what it last knew; `orch task set --status todo` starts over",
			"task_id", taskID, "origin", shown(m.origin.url))
	}
}
