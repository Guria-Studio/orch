package dashboard

import (
	"net/http"

	"github.com/Guria-Studio/orch/internal/tunnel"
)

// loopbackBind reports whether host only listens on this machine. An empty
// host is the default, 127.0.0.1.
func loopbackBind(host string) bool {
	return host == "" || tunnel.IsLoopbackHost(host)
}

// foreignHost reports whether r reached a listener bound to loopback under a
// name that is not this machine's: a page on a domain that rebinds to
// 127.0.0.1 sends its own name as Host, and could read through the operator's
// browser what the listener answers.
func foreignHost(bind string, r *http.Request) bool {
	return loopbackBind(bind) && !tunnel.IsLoopbackHost(tunnel.ExtractHost(r.Host))
}

// bindVerdict is the gate the listening address adds to every data route
// (#537), before the profile's own rules.
//
// Bound to loopback, only a loopback Host is served (foreignHost): logs, diffs
// and config are behind it.
//
// Bound beyond loopback (`--host 0.0.0.0`), anyone not on this machine shows
// the dashboard token — the operator surface included, which the operator
// profile otherwise leaves open. The stakeholder surface keeps its own rule
// (decide), which already wants that token.
func (s *Server) bindVerdict(r *http.Request) Verdict {
	if foreignHost(s.cfg.Host, r) {
		return Forbidden
	}
	if loopbackBind(s.cfg.Host) || isLocalRequest(r) || s.cfg.stakeholderContext(r.URL.Path) {
		return Allow
	}
	hash := s.expectedTokenHash(r.Context())
	if hash == "" || !constantTimeEqual(HashToken(tokenFrom(r)), hash) {
		return Unauthorized
	}
	return Allow
}
