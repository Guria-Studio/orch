package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Guria-Studio/orch/internal/workspace"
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
		rows = nil
		for _, row := range f.remote[sid] {
			row = maps.Clone(row)
			// The daemon sends the folder, and this Mac's client qualifies it.
			row["root"] = workspace.QualifyRoot(sid, folderOf(row))
			rows = append(rows, row)
		}
		if f.stale[sid] {
			w.Header().Set(offlineHeader, "2026-01-01T00:00:00Z")
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"projects": rows})
}

// folderOf is where a row's project is on its server: /srv/<id>, or the root
// the test gives it.
func folderOf(row map[string]any) string {
	if root, ok := row["root"].(string); ok {
		return root
	}
	return "/srv/" + row["project_id"].(string)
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
	// folders is what this Mac added on each server; nil: every project there.
	folders map[string][]string
	notices []Notice
	asked   int
	lang    string
	label   string
	w       *watcher
}

func newWatchRig(servers ...ServerInfo) *watchRig {
	r := &watchRig{lang: "en", f: &fakePortfolios{remote: map[string][]map[string]any{}, stale: map[string]bool{}}, servers: servers}
	r.w = &watcher{
		local: r.f, bridge: r.f,
		servers: func() []ServerInfo { return r.servers },
		folders: func(sid string) []string {
			if r.folders != nil {
				return r.folders[sid]
			}
			var all []string
			for _, row := range r.f.remote[sid] {
				all = append(all, folderOf(row))
			}
			return all
		},
		notice: func(n Notice) { r.notices = append(r.notices, n) },
		ask:    func() { r.asked++ },
		lang:   func() string { return r.lang },
		label:  func(l string) { r.label = l },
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

// On a server that other Macs use too, the tray counts the tasks of the
// folders this Mac added there.
func TestWatchTrayLeavesOutAnotherMacsTasks(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.folders = map[string][]string{"s1": {"/srv/mine"}}
	r.f.local = []map[string]any{prow("a", 1, 0, 0)}
	r.f.remote["s1"] = []map[string]any{prow("mine", 2, 0, 0), prow("theirs", 4, 0, 0)}
	r.w.poll()
	if r.label != "3" {
		t.Errorf("label = %q, want 3: one here and two in this Mac's folder there", r.label)
	}
	r.f.local, r.f.remote["s1"] = nil, []map[string]any{prow("mine", 0, 0, 0), prow("theirs", 4, 0, 0)}
	r.w.poll()
	if r.label != "" {
		t.Errorf("label = %q with only another Mac's tasks running, want none", r.label)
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

// A server's portfolio has the folders of every Mac that uses it: the notices
// are of this Mac's only.
func TestWatchRaisesNothingOfAnotherMacsFolder(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.folders = map[string][]string{"s1": {"/srv/mine"}, "s2": {"/srv/other"}}
	live, over := map[string]any{"run_id": "r1", "status": "live"}, map[string]any{"run_id": "r1", "status": "ended", "end_reason": "finished"}
	r.f.remote["s1"] = []map[string]any{listRow("mine", nil), listRow("mine-too", live), listRow("other", live)}
	r.w.poll()
	r.f.remote["s1"] = []map[string]any{listRow("mine", nil, blockedItem("T1")), listRow("mine-too", over), listRow("other", over, blockedItem("T9"))}
	r.w.poll()
	if len(r.notices) != 1 || r.notices[0].Target != (OpenTarget{Server: "s1", Project: "mine", Task: "T1"}) {
		t.Errorf("notices = %+v, want one, of this Mac's folder", r.notices)
	}
}

// A folder of a server that another Mac has there already raises, once added
// here, what comes after; removed here, nothing; added again, it starts over.
func TestWatchFolderAddedAndRemovedBetweenReadings(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.folders = map[string][]string{}
	tasks := []map[string]any{}
	step := func(when, task string, folders []string, want int) {
		t.Helper()
		r.folders["s1"] = folders
		if task != "" {
			tasks = append(tasks, blockedItem(task))
		}
		r.f.remote["s1"] = []map[string]any{listRow("api", nil, tasks...)}
		r.notices = nil
		r.w.poll()
		if len(r.notices) != want || want == 1 && r.notices[0].Target.Task != task {
			t.Errorf("%s: notices = %+v, want %d of %s", when, r.notices, want, task)
		}
	}
	api := []string{"/srv/api"}
	step("another Mac's", "T1", nil, 0)
	step("added", "", api, 0)
	step("added, and then an item", "T2", api, 1)
	step("removed", "T3", nil, 0)
	step("added again", "T4", api, 0)
	step("added again, and then an item", "T5", api, 1)
}

// Two folders may hold projects of one id, as two clones do: the one that
// takes the place of the other is not compared with it.
func TestWatchAnotherFolderWithTheSameProjectID(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	at := func(root string, items ...map[string]any) []map[string]any {
		row := listRow("api", nil, items...)
		row["root"] = root
		return []map[string]any{row}
	}
	r.f.local, r.f.remote["s1"] = at("/w/a"), at("/srv/a")
	r.w.poll()
	r.f.local, r.f.remote["s1"] = at("/w/b", blockedItem("T1")), at("/srv/b", blockedItem("T1"))
	r.w.poll()
	if len(r.notices) != 0 {
		t.Fatalf("the other folder raised %+v", r.notices)
	}
	r.f.local, r.f.remote["s1"] = at("/w/b", blockedItem("T1"), blockedItem("T2")), at("/srv/b", blockedItem("T1"), blockedItem("T2"))
	r.w.poll()
	if len(r.notices) != 2 || r.notices[0].Target.Task != "T2" || r.notices[1].Target.Task != "T2" {
		t.Errorf("notices = %+v, want two, of T2", r.notices)
	}
}

// Against a real daemon, which serves the folders of two Macs: what the
// watcher follows is this Mac's, whose root arrives as remote://<id><path>.
func TestWatchFollowsThisMacsFoldersOfARealServer(t *testing.T) {
	env := newBridgeEnv(t)
	mine := env.s.projects.remoteFolderPaths(env.sid)
	if len(mine) != 1 {
		t.Fatalf("folders = %q, want one", mine)
	}
	theirs := filepath.Join(env.pipe.home, "theirs")
	copyProject(t, theirs)
	cl, _, err := env.s.remoteClient(env.sid)
	if err != nil {
		t.Fatal(err)
	}
	if admitted, _, err := cl.SyncFolders(t.Context(), "another-mac", []string{theirs}); err != nil || len(admitted) != 1 {
		t.Fatalf("SyncFolders = %q, %v", admitted, err)
	}
	rows, err := readPortfolioAt(env.b, "/r/"+env.sid+"/api/portfolio")
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, r := range rows {
		roots = append(roots, r.Root)
	}
	slices.Sort(roots)
	if want := []string{workspace.QualifyRoot(env.sid, mine[0]), workspace.QualifyRoot(env.sid, theirs)}; !slices.Equal(roots, want) {
		t.Fatalf("the server's roots = %q, want %q", roots, want)
	}

	asked := 0
	w := &watcher{
		local: http.NotFoundHandler(), bridge: env.b, servers: env.s.List, folders: env.s.projects.remoteFolderPaths,
		notice: func(n Notice) { t.Errorf("a first reading raised %+v", n) }, ask: func() { asked++ },
		lang: func() string { return "en" }, label: func(string) {},
	}
	w.poll()
	if got := w.last[env.sid]; len(got) != 1 || got[0].Root != workspace.QualifyRoot(env.sid, mine[0]) {
		t.Errorf("the watcher follows %+v, want only %s", got, mine[0])
	}
	if asked != 1 {
		t.Errorf("asked %d times to show notices, want once: there is a project to follow", asked)
	}
}

// The system's permission is worth asking for once there is a project to
// follow: not at an empty first launch, nor for another Mac's.
func TestWatchAsksOnceThereIsAProject(t *testing.T) {
	r := newWatchRig(srvInfo("s1", "Dev box"))
	r.folders = map[string][]string{}
	r.w.poll()
	r.f.remote["s1"] = []map[string]any{listRow("other", nil)}
	r.w.poll()
	if r.asked != 0 {
		t.Errorf("asked with no project of this Mac")
	}
	r.folders["s1"] = []string{"/srv/other"}
	r.w.poll()
	if r.asked != 1 {
		t.Errorf("asked %d times with a project on a server, want 1", r.asked)
	}
	r.servers = nil
	r.f.local = []map[string]any{listRow("api", nil)}
	r.w.poll()
	if r.asked != 2 {
		t.Errorf("asked %d times with one on this Mac, want 2", r.asked)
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
func TestWatchNoticesOffAndOn(t *testing.T) { synctest.Test(t, watchNoticesOffAndOn) }

func watchNoticesOffAndOn(t *testing.T) {
	r := newWatchRig()
	system := &fakeSystem{quiet: true}
	sender := system.sender()
	r.w.notice, r.w.ask = sender.send, sender.ask
	r.f.local = []map[string]any{listRow("api", nil)}
	r.w.poll()
	r.f.local = []map[string]any{listRow("api", nil, blockedItem("T1"))}
	r.w.poll()
	system.quiet = false
	r.w.poll()
	synctest.Wait() // the system says yes
	if len(system.sent) != 0 || system.asked != 1 {
		t.Fatalf("sent %d and asked %d times, want nothing of what happened while they were off, and the question once they are on", len(system.sent), system.asked)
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
