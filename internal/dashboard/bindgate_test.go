package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hostRequest(t *testing.T, s *Server, path, host, remote, token string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	req.RemoteAddr = remote
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code
}

// TestOperatorReadsAreGatedOffLoopback (#537): the operator profile gated
// writes only. Bound to 0.0.0.0, logs, diffs and config were open to the LAN
// without a token; bound to localhost, a page on a rebinding domain could
// read them through the victim's browser, since GETs never looked at Host.
func TestOperatorReadsAreGatedOffLoopback(t *testing.T) {
	t.Run("loopback bind refuses a foreign Host", func(t *testing.T) {
		s := newReadServer(t, &fakeState{})
		if got := hostRequest(t, s, "/api/tasks", "127.0.0.1:7420", "127.0.0.1:50000", ""); got != http.StatusOK {
			t.Errorf("local read = %d, want 200", got)
		}
		if got := hostRequest(t, s, "/api/tasks", "localhost:7420", "127.0.0.1:50000", ""); got != http.StatusOK {
			t.Errorf("localhost read = %d, want 200", got)
		}
		if got := hostRequest(t, s, "/api/tasks", "attacker.example:7420", "127.0.0.1:50000", ""); got != http.StatusForbidden {
			t.Errorf("rebinding read = %d, want 403", got)
		}
	})
	t.Run("non-loopback bind wants the token from anyone not local", func(t *testing.T) {
		c := cfg(ProfileOperator, "lan-secret")
		c.Host = "0.0.0.0"
		s := newReadServerWith(t, c, &fakeState{})
		if got := hostRequest(t, s, "/api/tasks", "192.168.1.5:7420", "192.168.1.9:50000", ""); got != http.StatusUnauthorized {
			t.Errorf("LAN read without a token = %d, want 401", got)
		}
		if got := hostRequest(t, s, "/api/tasks", "192.168.1.5:7420", "192.168.1.9:50000", "wrong"); got != http.StatusUnauthorized {
			t.Errorf("LAN read with a wrong token = %d, want 401", got)
		}
		if got := hostRequest(t, s, "/api/tasks", "192.168.1.5:7420", "192.168.1.9:50000", "lan-secret"); got != http.StatusOK {
			t.Errorf("LAN read with the token = %d, want 200", got)
		}
		if got := hostRequest(t, s, "/api/tasks", "127.0.0.1:7420", "127.0.0.1:50000", ""); got != http.StatusOK {
			t.Errorf("local read = %d, want 200", got)
		}
	})
}

// The portfolio's own routes are no project's, so no project's gate judged
// them: a page on a rebinding domain could read every project's row.
func TestThePortfolioRefusesAForeignHost(t *testing.T) {
	portfolio := func(host string) *Portfolio {
		c := cfg(ProfileOperator, "")
		c.Host = host
		return newPortfolio(t, PortfolioOptions{
			Config:   c,
			Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
		})
	}
	code := func(p *Portfolio, path, host string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	own := map[string]int{
		"/api/portfolio":      http.StatusOK,
		"/p/demo":             http.StatusMovedPermanently,
		"/p/demo/stakeholder": http.StatusMovedPermanently,
		"/p/ghost/":           http.StatusNotFound,
		"/p/ghost":            http.StatusNotFound,
		"/":                   http.StatusOK,
		"/login":              http.StatusFound,
		"/welcome":            http.StatusFound,
		"/p/demo/api/tasks":   http.StatusOK, // the project's, which has its own gate
	}

	for _, bind := range []string{"", "127.0.0.1", "localhost", "::1"} {
		p := portfolio(bind)
		for path, want := range own {
			// The browser at the printed address or at localhost, the desktop
			// app in process, and a server's daemon through the bridge.
			for _, host := range []string{"127.0.0.1:7420", "localhost:7420", "[::1]:7420", "localhost", "localhost:0"} {
				if got := code(p, path, host); got != want {
					t.Errorf("bound to %q, %s for Host %q = %d, want %d", bind, path, host, got, want)
				}
			}
			for _, host := range []string{"attacker.example:7420", "attacker.example", "127.0.0.1.attacker.example:7420", ""} {
				if got := code(p, path, host); got != http.StatusForbidden {
					t.Errorf("bound to %q, %s for Host %q = %d, want 403", bind, path, host, got)
				}
			}
		}
	}

	// --allow-remote: the operator said that whoever reaches the port may
	// read it, under whatever name the machine has there.
	remote := portfolio("0.0.0.0")
	for _, path := range []string{"/api/portfolio", "/"} {
		if got := code(remote, path, "box.lan:7420"); got != http.StatusOK {
			t.Errorf("--allow-remote: %s = %d, want 200", path, got)
		}
	}
}

// A non-loopback bind with no token would serve the operator surface to the
// network: the server refuses to start (#537).
func TestANonLoopbackBindNeedsAToken(t *testing.T) {
	c := cfg(ProfileOperator, "")
	c.Host = "0.0.0.0"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("Validate = %v, want a refusal naming the token", err)
	}
	c.Host = "127.0.0.1"
	if err := c.Validate(); err != nil {
		t.Errorf("loopback without a token: %v", err)
	}
}
