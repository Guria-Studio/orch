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

// listRow is a row of a server that sends its latest run and what needs a person.
func listRow(id string, run map[string]any, items ...map[string]any) map[string]any {
	row := prow(id, 0, 0, 3)
	row["run"] = run
	row["needs_attention"] = map[string]any{"items": append([]map[string]any{}, items...), "total": len(items)}
	return row
}

func blockedItem(task string) map[string]any {
	return map[string]any{"task_id": task, "title": "Title " + task, "reason": "blocked", "since": "2026-12-25T10:00:00Z", "detail": ""}
}

type watchRig struct {
	f       *fakePortfolios
	servers []ServerInfo
	notices []Notice
	lang    string
	label   string
	w       *watcher
}

func newWatchRig(servers ...ServerInfo) *watchRig {
	r := &watchRig{lang: "en", f: &fakePortfolios{remote: map[string][]map[string]any{}, stale: map[string]bool{}}, servers: servers}
	r.w = &watcher{
		local: r.f, bridge: r.f,
		servers: func() []ServerInfo { return r.servers },
		notice:  func(n Notice) { r.notices = append(r.notices, n) },
		lang:    func() string { return r.lang },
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
	if got := changes(rows, []portfolioRow{{ServerID: "s1", ID: "app", Blocked: 1}, {ServerID: "s2", ID: "app"}}, "en"); len(got) != 1 {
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

// What was already true when the app starts, or when a server connects for the
// first time, is no news.
func TestWatchFirstReadingRaisesNothing(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	over := map[string]any{"run_id": "r1", "status": "ended", "end_reason": "died"}
	r.f.local = []map[string]any{listRow("api", over, blockedItem("T1")), prow("old", 0, 2, 0)}
	r.f.remote["s1"] = r.f.local
	r.setState("s1", remote.StateOffline)
	r.w.poll()
	r.setState("s1", remote.StateConnected)
	r.w.poll()
	r.w.poll()
	if len(r.notices) != 0 {
		t.Errorf("notices = %+v, want none", r.notices)
	}
}

// A notice names the server, and its target tells the project from the one
// with the same id on this Mac.
func TestWatchNoticeOfAServer(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	live, over := map[string]any{"run_id": "r1", "status": "live"}, map[string]any{"run_id": "r1", "status": "ended", "end_reason": "stuck"}
	r.f.local = []map[string]any{listRow("api", live)}
	r.f.remote["s1"] = []map[string]any{listRow("api", live)}
	r.w.poll()
	r.f.remote["s1"] = []map[string]any{listRow("api", over, blockedItem("T1"))}
	r.w.poll()
	want := []Notice{
		{Title: "api needs you", Body: "T1 is blocked: Title T1 (on Dev box)", Target: OpenTarget{Server: "s1", Project: "api", Task: "T1"}},
		{Title: "api", Body: "The run is stuck. Tasks done: 3 (on Dev box)", Target: OpenTarget{Server: "s1", Project: "api"}},
	}
	if !slices.Equal(r.notices, want) {
		t.Errorf("notices =\n%+v\nwant\n%+v", r.notices, want)
	}
}

// A server that was away is compared with its last reading: what changed
// meanwhile is raised once, and what it had already is not.
func TestWatchServerThatWasAwayRaisesTheChangesOnce(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.f.remote["s1"] = []map[string]any{listRow("api", nil, blockedItem("T1"))}
	r.w.poll()
	r.setState("s1", remote.StateOffline)
	r.f.remote["s1"] = []map[string]any{listRow("api", nil, blockedItem("T1"), blockedItem("T2"))}
	r.w.poll()
	r.setState("s1", remote.StateConnected)
	r.w.poll()
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Target.Task != "T2" {
		t.Errorf("notices = %+v, want one, of T2", r.notices)
	}
}

// A project the server could not read for a moment is compared with its last
// good reading.
func TestWatchReadingThatFailedIsSkipped(t *testing.T) {
	r := newWatchRig()
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"))}
	r.w.poll()
	r.f.local = []map[string]any{prow("api", 0, 1, 3)} // no list
	r.w.poll()
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"), blockedItem("T2"))}
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Target.Task != "T2" {
		t.Errorf("notices = %+v, want one, of T2", r.notices)
	}
}

// The readings go on while the notices are off, so turning them on again does
// not raise what happened meanwhile.
func TestWatchNoticesOffAndOn(t *testing.T) {
	r := newWatchRig()
	system := &fakeSystem{quiet: true}
	r.w.notice = system.sender()
	r.f.local = []map[string]any{listRow("api", nil)}
	r.w.poll()
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"))}
	r.w.poll()
	system.quiet = false
	r.w.poll()
	if len(system.sent) != 0 || system.asked != 0 {
		t.Fatalf("sent %d and asked %d times, want nothing of what happened while they were off", len(system.sent), system.asked)
	}
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"), blockedItem("T2"))}
	r.w.poll()
	if len(system.sent) != 1 || system.sent[0].Body != "T2 is blocked: Title T2" {
		t.Errorf("sent %+v, want one, of T2", system.sent)
	}
}

// Another language raises nothing by itself; the next notice is in it.
func TestWatchLanguageChanged(t *testing.T) {
	r := newWatchRig()
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"))}
	r.w.poll()
	r.lang = "es"
	r.w.poll()
	if len(r.notices) != 0 {
		t.Fatalf("the language raised %+v", r.notices)
	}
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"), blockedItem("T2"))}
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Title != "api te necesita" {
		t.Errorf("notices = %+v, want one in Spanish", r.notices)
	}
}
