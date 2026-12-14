package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// fakePortfolios serves /api/portfolio (this machine) and
// /r/<sid>/api/portfolio (the bridge) from rows it holds.
type fakePortfolios struct {
	local  []map[string]any
	remote map[string][]map[string]any
	// stale marks servers whose answer the bridge serves from its cache.
	stale map[string]bool
}

func (f *fakePortfolios) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rows := f.local
	if sid, ok := strings.CutPrefix(r.URL.Path, "/r/"); ok {
		sid, _, _ = strings.Cut(sid, "/")
		rows = f.remote[sid]
		if f.stale[sid] {
			w.Header().Set(offlineHeader, "2026-01-01T00:00:00Z")
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"projects": rows})
}

func prow(id string, inProgress, blocked, done int) map[string]any {
	return map[string]any{"project_id": id, "project_name": id, "in_progress": inProgress, "blocked": blocked, "done": done}
}

type watchRig struct {
	f       *fakePortfolios
	servers []ServerInfo
	notices []Notice
	label   string
	w       *watcher
}

func newWatchRig(servers ...ServerInfo) *watchRig {
	r := &watchRig{f: &fakePortfolios{remote: map[string][]map[string]any{}, stale: map[string]bool{}}, servers: servers}
	r.w = &watcher{
		local: r.f, bridge: r.f,
		servers: func() []ServerInfo { return r.servers },
		notice:  func(n Notice) { r.notices = append(r.notices, n) },
		label:   func(l string) { r.label = l },
	}
	return r
}

func (r *watchRig) setState(sid, state string) {
	for i := range r.servers {
		if r.servers[i].ID == sid {
			r.servers[i].State = state
		}
	}
}

func srvInfo(id, name string) ServerInfo {
	return ServerInfo{ID: id, Name: name, State: remote.StateConnected}
}

// A remote task that becomes blocked raises one notice, and it names its server.
func TestWatchRemoteBlockedNamesServer(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.f.remote["s1"] = []map[string]any{prow("api", 1, 0, 0)}
	r.w.poll() // baseline
	r.f.remote["s1"] = []map[string]any{prow("api", 1, 1, 0)}
	r.w.poll()
	if len(r.notices) != 1 {
		t.Fatalf("notices = %+v, want one", r.notices)
	}
	n := r.notices[0]
	if n.Title != "api needs you" || !strings.Contains(n.Body, "Dev box") {
		t.Errorf("notice = %+v, want api needing you, naming Dev box", n)
	}
	r.w.poll()
	if len(r.notices) != 1 {
		t.Errorf("an unchanged reading raised again: %+v", r.notices)
	}
}

// The same project id on two servers (and here, on this machine) are separate
// rows: one server's change does not read as the other's.
func TestWatchSameIDOnTwoServersAreTwoRows(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "One"), srvInfo("s2", "Two"))
	r.f.local = []map[string]any{prow("app", 0, 0, 0)}
	r.f.remote["s1"] = []map[string]any{prow("app", 0, 0, 0)}
	r.f.remote["s2"] = []map[string]any{prow("app", 0, 0, 0)}
	r.w.poll()
	r.f.remote["s2"] = []map[string]any{prow("app", 0, 2, 0)}
	r.w.poll()
	if len(r.notices) != 1 || !strings.Contains(r.notices[0].Body, "Two") || strings.Contains(r.notices[0].Body, "One") {
		t.Fatalf("notices = %+v, want one, for Two only", r.notices)
	}
	r.f.remote["s1"] = []map[string]any{prow("app", 0, 1, 0)}
	r.w.poll()
	if len(r.notices) != 2 || !strings.Contains(r.notices[1].Body, "One") {
		t.Errorf("notices = %+v, want a second one, for One", r.notices)
	}
	rows := slices.Concat(
		[]portfolioRow{{ServerID: "s1", ID: "app"}},
		[]portfolioRow{{ServerID: "s2", ID: "app"}},
	)
	if got := changes(rows, []portfolioRow{{ServerID: "s1", ID: "app", Blocked: 1}, {ServerID: "s2", ID: "app"}}); len(got) != 1 {
		t.Errorf("changes over two servers = %+v, want one", got)
	}
}

// An offline server raises nothing, and what changed meanwhile is raised
// when it connects again.
func TestWatchOfflineRaisesNothingThenOnReconnect(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.f.remote["s1"] = []map[string]any{prow("api", 0, 0, 0)}
	r.w.poll()

	r.setState("s1", remote.StateOffline)
	r.f.remote["s1"] = []map[string]any{prow("api", 0, 1, 0)}
	r.w.poll()
	// The bridge answering from its cache while the state says connected is
	// no reading either.
	r.setState("s1", remote.StateConnected)
	r.f.stale["s1"] = true
	r.w.poll()
	if len(r.notices) != 0 {
		t.Fatalf("offline raised %+v", r.notices)
	}

	r.f.stale["s1"] = false
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Title != "api needs you" {
		t.Errorf("after reconnect notices = %+v, want the one change", r.notices)
	}
}

// The tray counts running tasks of this machine and of the servers together;
// an offline server's last reading is not counted.
func TestWatchTrayCountsRemoteAndLocal(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "One"), srvInfo("s2", "Two"))
	r.f.local = []map[string]any{prow("a", 2, 0, 0)}
	r.f.remote["s1"] = []map[string]any{prow("b", 1, 0, 0)}
	r.f.remote["s2"] = []map[string]any{prow("c", 3, 0, 0)}
	r.w.poll()
	if r.label != "6" {
		t.Errorf("label = %q, want 6", r.label)
	}
	r.setState("s2", remote.StateReconnecting)
	r.w.poll()
	if r.label != "3" {
		t.Errorf("label with Two offline = %q, want 3", r.label)
	}
}

// With no server connected the loop behaves as before: this machine's
// portfolio alone, and nothing is read when it cannot be.
func TestWatchLocalOnlyUnchanged(t *testing.T) {
	r := newWatchRig()
	r.f.local = []map[string]any{prow("a", 1, 0, 0)}
	r.w.poll()
	r.f.local = []map[string]any{prow("a", 1, 1, 0)}
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Body != "1 blocked task(s)" || r.label != "1" {
		t.Errorf("notices = %+v label = %q", r.notices, r.label)
	}
}
