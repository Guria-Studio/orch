package main

import (
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// router picks the host of a bound call (arch 002, C9 *Router*, D2): a
// root or an id the page holds names this Mac or one server, and the call
// goes to that host with the host's own path or id. The bound signatures
// stay as they are: a remote root is remote://<server-id><abs-path> and a
// remote terminal or chat id is <server-id>:<id>.
//
// F5.1.T8 routes the terminals through it and F6.1.T5 the files, git and
// search calls, adding the check that a remote root is a folder of that
// server in this Mac's remoteFolders (or a task worktree under one).
type router struct {
	local   workspace.Host // this Mac
	servers *Servers
}

func newRouter(local workspace.Host, servers *Servers) *router {
	return &router{local: local, servers: servers}
}

// parseRoot is root's host and the path on it: the local host and root
// unchanged for an absolute local path, the server's client and its path
// for a remote root. A root that breaks either form, or names no saved
// server, is remote.bad_target {target}; a saved server that is not
// connected is remote.offline {server, state, since}.
func (r *router) parseRoot(root string) (workspace.Host, string, error) {
	server, path, remote, err := workspace.ParseRoot(root)
	if err != nil {
		return nil, "", err
	}
	if !remote {
		return r.local, path, nil
	}
	h, err := r.server(server, root)
	if err != nil {
		return nil, "", err
	}
	return h, path, nil
}

// parseID is a terminal or chat id's host and the id on it: <server-id>:<id>
// is the server's client and <id>; any other non-empty id is this Mac's,
// unchanged (local ids, "t1", never take that form). An empty id, an empty
// server-side id or an unknown server is remote.bad_target {target}; a
// server not connected is remote.offline.
func (r *router) parseID(id string) (workspace.Host, string, error) {
	server, plain, remote := splitID(id)
	if !remote {
		if id == "" {
			return nil, "", badTarget(id)
		}
		return r.local, id, nil
	}
	if plain == "" {
		return nil, "", badTarget(id)
	}
	h, err := r.server(server, id)
	if err != nil {
		return nil, "", err
	}
	return h, plain, nil
}

// server is the live client of server id; target is what the page gave,
// named in the refusal when no such server is saved.
func (r *router) server(id, target string) (workspace.Host, error) {
	c, known, err := r.servers.client(id)
	if !known {
		return nil, badTarget(target)
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// qualifyID is the id the page holds for session id on server: the inverse
// of parseID.
func qualifyID(server, id string) string { return server + ":" + id }

// splitID: remote when id is 8 lowercase hex, ":" and the rest.
func splitID(id string) (server, plain string, remote bool) {
	head, rest, ok := strings.Cut(id, ":")
	if !ok || !isServerID(head) {
		return "", "", false
	}
	return head, rest, true
}

// isServerID: exactly 8 lowercase hex digits, as Add makes them and
// workspace.ParseRoot reads them.
func isServerID(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
