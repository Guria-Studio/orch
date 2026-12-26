package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// fakeQueue serves a project API's findings routes — GET
// <base>/p/<id>/api/findings and POST …/findings/<n>/send|dismiss — the way
// internal/dashboard/findingsroutes.go answers them, for this Mac's projects
// (base "") and a server's through the bridge (base "/r/<sid>").
type fakeQueue struct {
	mu sync.Mutex
	// rows are each project's queue, by base+"/p/"+id.
	rows map[string][]map[string]any
	// sendErr, when set, is the detail a send answers 400 with.
	sendErr string
	// posts are the POSTs made, as "<path>" with the RemoteAddr and Host they carried.
	posts []string
}

func newFakeQueue() *fakeQueue { return &fakeQueue{rows: map[string][]map[string]any{}} }

func (f *fakeQueue) add(base, pid string, id int64, title string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := base + "/p/" + pid
	f.rows[k] = append(f.rows[k], map[string]any{"id": id, "status": "queued", "title": title,
		"body": "## Summary\n" + title, "task_id": "T1", "queued_at": "2026-12-22T10:00:00Z", "url": ""})
}

func (f *fakeQueue) sends() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.posts {
		if strings.Contains(p, "/send ") {
			n++
		}
	}
	return n
}

var reFindingPath = regexp.MustCompile(`^(.*/p/[^/]+)/api/findings(?:/(\d+)/(send|dismiss))?$`)

func (f *fakeQueue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := reFindingPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	key := m[1]
	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{"findings": f.rows[key], "pending": len(f.rows[key]),
			"can_send": true, "repo": "Guria-Studio/orch", "is_local": true})
		return
	}
	f.posts = append(f.posts, r.URL.Path+" "+r.RemoteAddr+" "+r.Host)
	if m[3] == "send" && f.sendErr != "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": f.sendErr})
		return
	}
	found := false
	for _, row := range f.rows[key] {
		if fmt.Sprint(row["id"]) == m[2] {
			row["status"] = map[string]string{"send": "sent", "dismiss": "dismissed"}[m[3]]
			found = true
		}
	}
	if !found {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "no finding " + m[2] + " in this project's queue"})
		return
	}
	url := ""
	if m[3] == "send" {
		url = "https://github.com/Guria-Studio/orch/issues/" + m[2]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": m[2], "status": m[3], "url": url})
}

// findingsRig is a Findings over a fakeQueue (this Mac's and the servers'),
// with a Projects on a temp HOME for the preference, recording the events.
type findingsRig struct {
	q      *fakeQueue
	p      *Projects
	f      *Findings
	mu     sync.Mutex
	events []FindingsEvent
}

func newFindingsRig(t *testing.T) *findingsRig {
	t.Helper()
	r := &findingsRig{q: newFakeQueue(), p: localProjects(t)}
	r.f = newFindings(r.p, r.q, r.q)
	r.f.emit = func(name string, data any) {
		if name != "findings" {
			t.Errorf("emitted %q, want findings", name)
		}
		r.mu.Lock()
		r.events = append(r.events, data.(FindingsEvent))
		r.mu.Unlock()
	}
	return r
}

func (r *findingsRig) local(rows ...portfolioRow) []findingSource {
	return []findingSource{{rows: rows}}
}

func (r *findingsRig) take() []FindingsEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	ev := r.events
	r.events = nil
	return ev
}

func row(id, name string) portfolioRow { return portfolioRow{ID: id, Name: name} }

// A queued finding is asked about once, exactly as it would be filed (the
// title and body the project's API returns, which is what `orch findings`
// prints); the next tick does not ask again, nor does a report already sent
// or dismissed ever reach the dialog.
func TestFindingsAskOncePerSession(t *testing.T) {
	r := newFindingsRig(t)
	r.q.add("", "app", 3, "explain lists backlog as ready")
	r.q.add("", "app", 4, "already handled")
	r.q.rows["/p/app"][1]["status"] = "sent"

	r.f.check(r.local(row("app", "My app")))
	ev := r.take()
	if len(ev) != 1 || len(ev[0].Ask) != 1 {
		t.Fatalf("events = %+v, want one asking about one finding", ev)
	}
	got := ev[0].Ask[0]
	if got.ID != 3 || got.Title != "explain lists backlog as ready" || got.Body != "## Summary\nexplain lists backlog as ready" ||
		got.ProjectID != "app" || got.ProjectName != "My app" || got.Repo != "Guria-Studio/orch" || got.Key == "" || got.Server != "" {
		t.Errorf("asked %+v", got)
	}

	r.f.check(r.local(row("app", "My app")))
	if ev := r.take(); len(ev) != 0 {
		t.Errorf("the same finding was asked about again: %+v", ev)
	}
	if r.q.sends() != 0 {
		t.Errorf("a finding was sent without the person: %v", r.q.posts)
	}

	// A new one is asked about on its own.
	r.q.add("", "app", 5, "doctor misses a stale route")
	r.f.check(r.local(row("app", "My app")))
	if ev := r.take(); len(ev) != 1 || len(ev[0].Ask) != 1 || ev[0].Ask[0].ID != 5 {
		t.Errorf("events = %+v, want one asking about #5", ev)
	}
}

// Send and Dismiss are the project API's own routes — the ones the
// dashboard's Findings page posts, findings.Send through gh as `orch
// findings send` — made as this window's own (loopback) requests.
func TestFindingsSendAndDismissGoThroughTheProjectAPI(t *testing.T) {
	r := newFindingsRig(t)
	r.q.add("", "app", 3, "one")
	r.q.add("", "app", 4, "two")

	url, err := r.f.Send("", "app", 3)
	if err != nil || url != "https://github.com/Guria-Studio/orch/issues/3" {
		t.Fatalf("Send = %q, %v", url, err)
	}
	if err := r.f.Dismiss("", "app", 4); err != nil {
		t.Fatal(err)
	}
	want := []string{"/p/app/api/findings/3/send 127.0.0.1:0 localhost:0", "/p/app/api/findings/4/dismiss 127.0.0.1:0 localhost:0"}
	if strings.Join(r.q.posts, "|") != strings.Join(want, "|") {
		t.Errorf("posts = %q, want %q", r.q.posts, want)
	}
}

// A send that fails (gh missing, not signed in) is a coded error naming the
// project and the reason, for the page's toast.
func TestFindingsSendFailureIsCoded(t *testing.T) {
	r := newFindingsRig(t)
	r.q.add("", "app", 3, "one")
	r.q.sendErr = "filing finding 3 in Guria-Studio/orch: vcs: gh not found in PATH"
	_, err := r.f.Send("", "app", 3)
	code, params := codeOf(err)
	if code != "findings.send_failed" || params["project"] != "app" || !strings.Contains(params["reason"], "gh not found") {
		t.Errorf("err = %v (code %q, params %v)", err, code, params)
	}
	err = r.f.Dismiss("", "nope", 9)
	if code, _ := codeOf(err); code != "findings.dismiss_failed" {
		t.Errorf("dismissing an unknown finding = %v (code %q)", err, code)
	}
}

// With the preference on, a new finding is sent on the tick without asking,
// and the event says where it was filed.
func TestFindingsAutoSendSendsWithoutAsking(t *testing.T) {
	r := newFindingsRig(t)
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	r.q.add("", "app", 3, "one")
	r.f.check(r.local(row("app", "My app")))
	ev := r.take()
	if len(ev) != 1 || len(ev[0].Ask) != 0 || len(ev[0].Sent) != 1 || ev[0].Failed != nil {
		t.Fatalf("events = %+v, want one saying #3 was sent", ev)
	}
	if s := ev[0].Sent[0]; s.URL != "https://github.com/Guria-Studio/orch/issues/3" || s.Finding.ID != 3 || s.Finding.ProjectName != "My app" {
		t.Errorf("sent = %+v", s)
	}
	r.f.check(r.local(row("app", "My app")))
	if r.q.sends() != 1 || len(r.take()) != 0 {
		t.Errorf("sent %d time(s), want once", r.q.sends())
	}
}

// A report something was redacted from came close to a credential, so it is
// asked about even with the preference on (#1007); the others still go.
func TestFindingsAutoSendHoldsARedactedReport(t *testing.T) {
	r := newFindingsRig(t)
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for i, q := range []struct{ title, body string }{
		{"deploy fails with token=[redacted]", "b"},
		{"t", "it ran `deploy --token [redacted]`"},
		// Queued by an orch that did not know the shape: judged by today's.
		{"t", "it ran `deploy --token abc123def456`"},
		{"curl -u ana:hunter2 fails", "b"},
		{"a path is not a secret", "in " + home + "/x"},
	} {
		r.q.add("", "app", int64(i+3), q.title)
		r.q.rows["/p/app"][i]["body"] = q.body
	}
	r.f.check(r.local(row("app", "My app")))
	ev := r.take()
	if len(ev) != 1 || len(ev[0].Ask) != 4 || len(ev[0].Sent) != 1 || ev[0].Sent[0].Finding.ID != 7 || ev[0].Failed != nil {
		t.Fatalf("events = %+v, want #3 to #6 asked about and #7 sent", ev)
	}
	for i, n := range ev[0].Ask {
		if n.ID != int64(i+3) || !n.Hold {
			t.Errorf("asked %+v, want #%d marked to hold", n, i+3)
		}
	}
	if ev[0].Sent[0].Finding.Hold {
		t.Error("#7 was sent and marked to hold")
	}
}

// A value orch does not find the end of, or whose shape it only half knows, is
// still marked where it starts: that mark is what keeps the report from being
// sent by itself with the rest of the value in it.
func TestFindingsAutoSendHoldsWhatIsOnlyPartlyRedacted(t *testing.T) {
	r := newFindingsRig(t)
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	bodies := []string{
		"password: | # note\n  hunter2abc",
		"password: |\r\n  hunter2abc\r\n",
		"> password: |\n>   hunter2abc",
		"password:\n  - hunter2abc",
		"* password: |\n    hunter2abc",
		"+ password: |\n    hunter2abc",
		"1. password: |\n     hunter2abc",
		"+password: |\n+  hunter2abc",
		"{password: |\n  hunter2abc}",
		"password: - hunter2abc",
		"password: > hunter2abc",
		"| password: | hunter2abc |",
		"token: -> hunter2abc",
		"secrets => hunter2abc",
	}
	for i, body := range bodies {
		r.q.add("", "app", int64(i+3), "t")
		r.q.rows["/p/app"][i]["body"] = body
	}
	r.f.check(r.local(row("app", "My app")))
	held := map[int64]bool{}
	for _, ev := range r.take() {
		for _, s := range ev.Sent {
			t.Errorf("%q was sent by itself", bodies[s.Finding.ID-3])
		}
		for _, n := range ev.Ask {
			held[n.ID] = n.Hold
		}
	}
	for i, body := range bodies {
		if !held[int64(i+3)] {
			t.Errorf("%q was not held", body)
		}
	}
}

// An automatic send that fails says so once, asks about that finding, and
// stops sending by itself: the next ticks ask instead of trying gh again,
// until the person acts (turns the preference on again, or a Send of theirs
// goes through).
func TestFindingsAutoSendFailureDoesNotRetryEveryTick(t *testing.T) {
	r := newFindingsRig(t)
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	r.q.sendErr = "filing finding 3 in Guria-Studio/orch: vcs: gh not authenticated"
	r.q.add("", "app", 3, "one")
	r.f.check(r.local(row("app", "My app")))
	ev := r.take()
	if len(ev) != 1 || ev[0].Failed == nil || len(ev[0].Ask) != 1 || ev[0].Ask[0].ID != 3 || len(ev[0].Sent) != 0 {
		t.Fatalf("events = %+v, want the failure and #3 asked about", ev)
	}
	if f := ev[0].Failed; f.Code != "findings.send_failed" || !strings.Contains(f.Params["reason"], "not authenticated") || f.Finding.ID != 3 {
		t.Errorf("failed = %+v", f)
	}

	for range 3 {
		r.f.check(r.local(row("app", "My app")))
	}
	r.q.add("", "app", 4, "two")
	r.f.check(r.local(row("app", "My app")))
	if n := r.q.sends(); n != 1 {
		t.Errorf("gh was tried %d times, want once", n)
	}
	if ev := r.take(); len(ev) != 1 || len(ev[0].Ask) != 1 || ev[0].Ask[0].ID != 4 || ev[0].Failed != nil {
		t.Errorf("events = %+v, want #4 asked about, nothing tried", ev)
	}

	// The person turns it on again: the next new one is sent by itself.
	r.q.sendErr = ""
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	r.q.add("", "app", 5, "three")
	r.f.check(r.local(row("app", "My app")))
	if ev := r.take(); len(ev) != 1 || len(ev[0].Sent) != 1 || ev[0].Sent[0].Finding.ID != 5 {
		t.Errorf("events = %+v, want #5 sent", ev)
	}

	// Or a Send of theirs goes through after a failure.
	r.q.sendErr = "vcs: gh not found in PATH"
	r.q.add("", "app", 6, "four")
	r.f.check(r.local(row("app", "My app")))
	_ = r.take()
	r.q.sendErr = ""
	if _, err := r.f.Send("", "app", 6); err != nil {
		t.Fatal(err)
	}
	r.q.add("", "app", 7, "five")
	r.f.check(r.local(row("app", "My app")))
	if ev := r.take(); len(ev) != 1 || len(ev[0].Sent) != 1 || ev[0].Sent[0].Finding.ID != 7 {
		t.Errorf("events = %+v, want #7 sent", ev)
	}
}

// The preference is the app's, global: saved in desktop.json, read back by
// Prefs, off in a file without it, and owned by SetAutoSend — a SetPrefs from
// a page holding older prefs does not undo it.
func TestFindingsAutoSendIsAGlobalPref(t *testing.T) {
	r := newFindingsRig(t)
	if r.p.Prefs().FindingsAutoSend {
		t.Fatal("auto-send is on in a new app")
	}
	if err := r.f.SetAutoSend(true); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(r.p.path)
	if err != nil || !s.FindingsAutoSend {
		t.Fatalf("saved = %+v, %v; want findingsAutoSend on", s.Prefs, err)
	}
	b, _ := os.ReadFile(r.p.path) // #nosec G304 -- the test's own settings file
	if !strings.Contains(string(b), `"findingsAutoSend": true`) {
		t.Errorf("desktop.json = %s", b)
	}
	if err := r.p.SetPrefs(Prefs{}); err != nil {
		t.Fatal(err)
	}
	if !r.p.Prefs().FindingsAutoSend {
		t.Error("SetPrefs turned auto-send off")
	}
	if err := r.f.SetAutoSend(false); err != nil {
		t.Fatal(err)
	}
	if s, _ := loadSettings(r.p.path); s.FindingsAutoSend {
		t.Error("auto-send is still saved on")
	}
}

// A server's folders are read and sent through the bridge (/r/<sid>/…, the
// server's own project API and gh), and the dialog names the server.
func TestFindingsOfAServerGoThroughTheBridge(t *testing.T) {
	r := newFindingsRig(t)
	r.q.add("/r/s1", "api", 2, "remote one")
	r.f.check([]findingSource{{rows: []portfolioRow{row("api", "API")}},
		{serverID: "s1", server: "Dev box", rows: []portfolioRow{row("api", "API")}}})
	ev := r.take()
	if len(ev) != 1 || len(ev[0].Ask) != 1 {
		t.Fatalf("events = %+v", ev)
	}
	if a := ev[0].Ask[0]; a.ServerID != "s1" || a.Server != "Dev box" || a.ID != 2 {
		t.Errorf("asked %+v", a)
	}
	if _, err := r.f.Send("s1", "api", 2); err != nil {
		t.Fatal(err)
	}
	if len(r.q.posts) != 1 || !strings.HasPrefix(r.q.posts[0], "/r/s1/p/api/api/findings/2/send ") {
		t.Errorf("posts = %q", r.q.posts)
	}
}

// The watcher hands each tick's readings to the findings check: this Mac's
// portfolio and each connected server's, with the server's name.
func TestWatchHandsReadingsToFindings(t *testing.T) {
	rig := newWatchRig(srvInfo("s1", "Dev box"), ServerInfo{ID: "s2", Name: "Off", State: "disconnected"})
	rig.f.local = []map[string]any{prow("app", 0, 0, 0)}
	rig.f.remote["s1"] = []map[string]any{prow("api", 0, 0, 0)}
	var got []findingSource
	rig.w.findings = func(s []findingSource) { got = s }
	rig.w.poll()
	if len(got) != 2 || got[0].serverID != "" || got[0].rows[0].ID != "app" ||
		got[1].serverID != "s1" || got[1].server != "Dev box" || got[1].rows[0].ID != "api" {
		t.Errorf("sources = %+v", got)
	}
}

// sharedServer is a watcher over a server two Macs use, feeding a Findings:
// the server's portfolio has the project of each, with one report queued in
// both. folders is what this Mac added there.
func sharedServer(t *testing.T, auto bool, folders ...string) (*watchRig, *findingsRig) {
	t.Helper()
	w, r := newWatchRig(srvInfo("s1", "Dev box")), newFindingsRig(t)
	if err := r.f.SetAutoSend(auto); err != nil {
		t.Fatal(err)
	}
	w.folders = map[string][]string{"s1": folders}
	w.f.remote["s1"] = []map[string]any{prow("mine", 0, 0, 0), prow("theirs", 0, 0, 0)}
	r.q.add("/r/s1", "mine", 3, "doctor misses a stale route")
	r.q.add("/r/s1", "theirs", 3, "doctor misses a stale route")
	w.w.findings = r.f.check
	return w, r
}

// announced is which reports the events sent and asked about, as project#id.
func announced(events []FindingsEvent) (sent, asked []string) {
	for _, ev := range events {
		for _, s := range ev.Sent {
			sent = append(sent, fmt.Sprintf("%s#%d", s.Finding.ProjectID, s.Finding.ID))
		}
		for _, n := range ev.Ask {
			asked = append(asked, fmt.Sprintf("%s#%d", n.ProjectID, n.ID))
		}
	}
	return sent, asked
}

// A server's portfolio has the folders of every Mac that uses it: a report
// queued in another Mac's project is that person's. This app neither files it
// nor shows it; the same report in a folder added here is this Mac's.
func TestFindingsLeaveAnotherMacsReportsAlone(t *testing.T) {
	for _, tc := range []struct {
		name        string
		auto        bool
		sent, asked []string
		posts       []string
	}{
		{name: "auto-send on", auto: true, sent: []string{"mine#3"}, posts: []string{"/r/s1/p/mine/api/findings/3/send 127.0.0.1:0 localhost:0"}},
		{name: "auto-send off", asked: []string{"mine#3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := sharedServer(t, tc.auto, "/srv/mine")
			w.w.poll()
			if sent, asked := announced(r.take()); !slices.Equal(sent, tc.sent) || !slices.Equal(asked, tc.asked) {
				t.Errorf("sent %q and asked about %q, want %q and %q", sent, asked, tc.sent, tc.asked)
			}
			if !slices.Equal(r.q.posts, tc.posts) {
				t.Errorf("posts = %q, want %q", r.q.posts, tc.posts)
			}
		})
	}
}

// A folder of a server added while the app runs: its reports waiting since
// before are announced at the next tick, once.
func TestFindingsOfAFolderAddedWhileTheAppRuns(t *testing.T) {
	for _, tc := range []struct {
		name        string
		auto        bool
		sent, asked []string
	}{
		{name: "auto-send on", auto: true, sent: []string{"mine#3"}},
		{name: "auto-send off", asked: []string{"mine#3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := sharedServer(t, tc.auto)
			w.w.poll()
			if sent, asked := announced(r.take()); len(sent) != 0 || len(asked) != 0 {
				t.Errorf("before the folder was added: sent %q and asked about %q, want nothing", sent, asked)
			}
			w.folders["s1"] = []string{"/srv/mine"}
			w.w.poll()
			if sent, asked := announced(r.take()); !slices.Equal(sent, tc.sent) || !slices.Equal(asked, tc.asked) {
				t.Errorf("once added: sent %q and asked about %q, want %q and %q", sent, asked, tc.sent, tc.asked)
			}
			w.w.poll()
			if ev := r.take(); len(ev) != 0 {
				t.Errorf("announced again: %+v", ev)
			}
		})
	}
}

// End to end over a real project: an agent's queued report reaches the
// dialog through the app's own portfolio, and Send files it with gh (a fake
// one on PATH here) — the queue then says sent, with the issue's URL.
func TestFindingsEndToEndOverARealProject(t *testing.T) {
	p := localProjects(t)
	dir := realTemp(t)
	copyProject(t, dir)
	if err := p.Add(dir); err != nil {
		t.Fatal(err)
	}
	paths, err := config.ResolvePaths(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	proj, err := project.Open(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proj.Close() })
	id, err := proj.Backend.QueueFinding(ctx, state.QueuedFinding{Title: "run ignores --max-tasks",
		Body: "## Summary\nrun ignores --max-tasks with token=abc123def456", QueuedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	gh := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + args + "\necho https://github.com/Guria-Studio/orch/issues/4242\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o700); err != nil { // #nosec G306 -- a fake gh the test runs
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	f := newFindings(p, p, nil)
	var events []FindingsEvent
	f.emit = func(_ string, data any) { events = append(events, data.(FindingsEvent)) }
	w := &watcher{local: p, label: func(string) {}, notice: func(Notice) {}, ask: func() {}, lang: func() string { return "en" }, findings: f.check}
	w.poll()
	if len(events) != 1 || len(events[0].Ask) != 1 || events[0].Ask[0].Title != "run ignores --max-tasks" {
		t.Fatalf("events = %+v", events)
	}
	a := events[0].Ask[0]
	// Queued without today's rules: the dialog shows what Send will file.
	if want := "## Summary\nrun ignores --max-tasks with token=[redacted]"; a.Body != want || !a.Hold {
		t.Errorf("asked about %+v, want the body %q, held", a, want)
	}
	url, err := f.Send(a.ServerID, a.ProjectID, a.ID)
	if err != nil || url != "https://github.com/Guria-Studio/orch/issues/4242" {
		t.Fatalf("Send = %q, %v", url, err)
	}
	if b := readFile(t, args); !strings.Contains(b, "issue\ncreate\n--repo\nGuria-Studio/orch\n--title\nrun ignores --max-tasks\n") || !strings.Contains(b, a.Body) {
		t.Errorf("gh ran with %q", b)
	}
	rows, err := proj.Backend.QueuedFindings(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Status != state.FindingSent || rows[0].URL != url {
		t.Errorf("queue after Send = %+v, %v", rows, err)
	}
}

// Every code findings.go emits has a message in en, es and pt.
func TestFindingsCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`(?:codedErr|newCoded|NewCoded)\(\s*"([a-z]+\.[a-z_.]+)"`)
	b, err := os.ReadFile("findings.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
		codes[m[1]] = true
	}
	if !codes["findings.send_failed"] || !codes["findings.dismiss_failed"] {
		t.Fatalf("codes = %v", codes)
	}
	part, err := os.ReadFile(filepath.Join("frontend", "src", "i18n", "parts", "findings.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "es", "pt"} {
		block := string(part)
		start := strings.Index(block, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("findings.ts has no %s dictionary", lang)
		}
		block = block[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`":`) {
				t.Errorf("%s has no message for %s", lang, code)
			}
		}
	}
}
