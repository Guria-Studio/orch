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
	"path/filepath"
	"regexp"
	"strings"
)

// originAddress is origin as git would fetch it: url after the person's
// insteadOf rewrites, again what git makes of url itself, which a rewrite added
// later would change.
type originAddress struct {
	url, again string
	// self is an address that leads back to this repository.
	self bool
}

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

// remoteHelper is git's `<helper>::<address>`, ext:: included: a program on
// this machine answers for it, whatever the address says.
var remoteHelper = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*::`)

// isLocalAddress reports a path, a file:// URL or a remote helper, not ssh's
// host:path.
func isLocalAddress(url string) bool {
	if strings.HasPrefix(url, "file://") || remoteHelper.MatchString(url) {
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
	errOriginLocal   = errors.New("origin is not an address orch trusts to answer for the remote")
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
	return originAddress{url: url, again: m.addressOf(url), self: isLocalAddress(url) && m.leadsHere(url)}
}

// leadsHere reports a local address whose git directory is this repository's
// own, a worktree of it included.
func (m *Manager) leadsHere(url string) bool {
	path, isFile := strings.CutPrefix(url, "file://")
	if i := strings.IndexByte(path, '/'); isFile && i > 0 {
		path = path[i:] // file://host/path: git reads the path here
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.root, path)
	}
	common := func(dir string) string {
		out, err := m.run("", "git", "-C", dir, "rev-parse", "--git-common-dir")
		if err != nil {
			return ""
		}
		got := strings.TrimSpace(out)
		if !filepath.IsAbs(got) {
			got = filepath.Join(dir, got)
		}
		real, err := filepath.EvalSymlinks(got)
		if err != nil {
			return ""
		}
		return real
	}
	theirs := common(path)
	return theirs != "" && theirs == common(m.root)
}

// warnOnce says something of origin once in the Manager's life.
func (m *Manager) warnOnce(msg string, args ...any) {
	m.mu.Lock()
	said := m.warned[msg]
	m.warned[msg] = true
	m.mu.Unlock()
	if !said {
		slog.Warn(msg, args...)
	}
}

// originMoved reports that origin no longer is the address read at the start.
func (m *Manager) originMoved() bool {
	now := m.addressOf("origin")
	if now == m.origin.url {
		return false
	}
	m.warnOnce("worktree: origin changed during this run; orch keeps asking the address it read when it started, "+
		"and the next run takes the new one", "was", shown(m.origin.url), "now", shown(now))
	return true
}

// Origin is the address read at the start, without credentials, its name, and
// whether it leads back to this repository; all empty with no origin.
func (m *Manager) Origin() (url string, o Origin, self bool) {
	return shown(m.origin.url), m.origin.named(), m.origin.self
}

// KnownOrigin is what earlier dispatches of the project recorded: whether one
// asked an address that was not on this machine, and the last one's name. An
// origin that has turned into a local path since is how an agent would answer
// for the remote, for every task, unless a person approved it.
func (m *Manager) KnownOrigin(wasRemote bool, lastID string) {
	now := m.origin.named()
	m.mu.Lock()
	m.localSuspect = now.Local && wasRemote && now.ID != m.ApprovedOrigin
	suspect := m.localSuspect
	m.mu.Unlock()
	if !suspect && lastID != "" && now.ID != "" && lastID != now.ID {
		m.warnOnce("worktree: origin is not the address the last dispatch asked", "origin", shown(m.origin.url))
	}
}

// trustedOrigin says why origin is not asked, nil when it is.
func (m *Manager) trustedOrigin() error {
	if m.origin.url == "" {
		return errNoOrigin
	}
	if m.origin.self {
		m.warnOnce("worktree: origin is this repository itself, so it says nothing of the remote; orch compares with "+
			"what it last knew", "origin", shown(m.origin.url))
		return errOriginLocal
	}
	if remoteHelper.MatchString(m.origin.url) && m.origin.named().ID != m.ApprovedOrigin {
		m.warnOnce("worktree: origin is answered by a program on this machine (a `::` address); orch does not ask it "+
			"and compares with what it last knew. If you set it on purpose, run `orch approve origin` in the project",
			"origin", shown(m.origin.url))
		return errOriginLocal
	}
	m.mu.Lock()
	suspect := m.localSuspect
	m.mu.Unlock()
	if suspect {
		m.warnOnce("worktree: origin is now a local path, and was not before; orch does not ask it and compares with "+
			"what it last knew. If you moved it there on purpose, run `orch approve origin` in the project",
			"origin", shown(m.origin.url))
		return errOriginLocal
	}
	return nil
}
