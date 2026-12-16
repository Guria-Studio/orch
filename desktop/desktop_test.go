package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// A project with more blocked tasks than at the last reading needs a person;
// one whose running tasks all finished is news; the first reading is only a
// baseline, so opening the app does not announce what was already true.
func TestChanges(t *testing.T) {
	prev := []portfolioRow{
		{ID: "a", Name: "Alpha", Blocked: 1, InProgress: 2, Done: 3},
		{ID: "b", InProgress: 1, Done: 0},
		{ID: "c", Blocked: 2},
	}
	cur := []portfolioRow{
		{ID: "a", Name: "Alpha", Blocked: 2, InProgress: 1, Done: 4},
		{ID: "b", InProgress: 0, Done: 1},
		{ID: "c", Blocked: 1},
		{ID: "new", Blocked: 5},
	}
	got := changes(prev, cur)
	want := []Notice{
		{Title: "Alpha needs you", Body: "2 blocked task(s)"},
		{Title: "b", Body: "Run finished: 1 task(s) done"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes = %+v\nwant %+v", got, want)
	}
	if n := changes(nil, cur); n != nil {
		t.Errorf("first reading = %+v, want no notices", n)
	}
}

func TestTrayLabel(t *testing.T) {
	if l := trayLabel([]portfolioRow{{InProgress: 2}, {InProgress: 1}}); l != "3" {
		t.Errorf("label = %q, want 3", l)
	}
	if l := trayLabel([]portfolioRow{{Blocked: 1}}); l != "" {
		t.Errorf("label with nothing running = %q, want empty", l)
	}
}

// An app opened from the Finder has launchd's bare PATH; the login shell's
// comes first, and what a profile prints before it is ignored.
func TestShellPath(t *testing.T) {
	out := "Welcome!\n" + pathMarker + "/opt/homebrew/bin:/usr/bin\n"
	if p := parseShellPath(out); p != "/opt/homebrew/bin:/usr/bin" {
		t.Errorf("parseShellPath = %q", p)
	}
	if p := parseShellPath("no marker"); p != "" {
		t.Errorf("parseShellPath without the marker = %q, want empty", p)
	}
	if m := mergePath("/opt/homebrew/bin:/usr/bin", "/usr/bin:/bin"); m != "/opt/homebrew/bin:/usr/bin:/bin" {
		t.Errorf("mergePath = %q", m)
	}
}

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orch", "desktop.json")
	if s, err := loadSettings(path); err != nil || len(s.Projects) != 0 {
		t.Errorf("first launch = %+v, %v; want empty, no error", s, err)
	}
	want := []string{"~/code/*", "/work/api"}
	if err := saveSettings(path, Settings{Projects: want}); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(path); err != nil || !slices.Equal(s.Projects, want) {
		t.Errorf("saved = %+v, %v", s, err)
	}
	// Phase 1 saved one pattern as a string: it still loads, as a list of one.
	if err := os.WriteFile(path, []byte(`{"projects": "~/code/*"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(path); err != nil || !slices.Equal(s.Projects, []string{"~/code/*"}) {
		t.Errorf("phase 1 settings = %+v, %v", s, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(path); err == nil || !strings.Contains(err.Error(), "fix or delete") {
		t.Errorf("broken file: err = %v, want it to say how to fix it", err)
	}
}

// The window's own page is under /app/; the rest is the projects'
// portfolio, which sends a first launch to the setup page.
func TestAssets(t *testing.T) {
	page := http.FileServerFS(fstest.MapFS{"index.html": {Data: []byte("<title>orch</title>")}})
	h := assets(page, newProjects(Settings{}), nil)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if r := get("/"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "orch") {
		t.Errorf("/ = %d %q, want the window's page", r.Code, r.Body.String())
	}
	for _, path := range []string{"/api/portfolio", "/p/alpha/api/config"} {
		if r := get(path); r.Code != http.StatusServiceUnavailable {
			t.Errorf("%s with no projects = %d, want 503 from the portfolio", path, r.Code)
		}
	}
}

// The projects a person picks are served in this process, and a pattern
// that opens nothing changes nothing.
func TestProjects(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	alpha, beta := filepath.Join(dir, "alpha"), filepath.Join(dir, "beta")
	copyProject(t, alpha)
	copyProject(t, beta)
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	ids := func() []string {
		rows, err := readPortfolio(p)
		if err != nil {
			return nil
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}

	if err := p.Add(filepath.Join(dir, "nothing-*")); err == nil {
		t.Error("a folder that matches nothing was accepted")
	}
	if st := p.Status(); len(st.Paths) != 0 {
		t.Errorf("a refused folder changed the list: %+v", st)
	}

	// Projects are added one folder at a time, and served together.
	for _, path := range []string{alpha, beta, alpha} {
		if err := p.Add(path); err != nil {
			t.Fatalf("Add(%s): %v", path, err)
		}
	}
	if got := ids(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("portfolio = %v, want alpha and beta", got)
	}
	if st := p.Status(); !slices.Equal(st.Paths, []string{alpha, beta}) {
		t.Errorf("Status = %+v; a folder added twice is kept once", st)
	}

	if err := p.Remove(alpha); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []string{"beta"}) {
		t.Errorf("portfolio after removing alpha = %v", got)
	}
	if s, err := loadSettings(settingsPath()); err != nil || !slices.Equal(s.Projects, []string{beta}) {
		t.Errorf("saved settings = %+v, %v", s, err)
	}

	// Removing the last one leaves no projects, not the last served.
	if err := p.Remove(beta); err != nil {
		t.Fatal(err)
	}
	if got := ids(); got != nil {
		t.Errorf("portfolio with no folders = %v, want none", got)
	}
}

// A conversation's agents: the project's own acp.agents first, then the
// registry; a config that does not load is an error, never the registry.
func TestAgents(t *testing.T) {
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	cfg := filepath.Join(root, ".orchestrator", "config.yaml")
	c := newChatService()
	admitChat(t, c, root)
	ids, err := c.Agents(root)
	if err != nil || len(ids) < 2 || ids[0] != "fake" || !slices.Contains(ids, "codex-acp") {
		t.Errorf("agents = %v, %v; want fake first, then the registry", ids, err)
	}
	if err := os.WriteFile(cfg, []byte("acp: [not a map\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Agents(root); err == nil {
		t.Error("a broken config.yaml must be an error")
	}
}

// Wails gives the webview's requests RemoteAddr 192.0.2.1:1234, a
// documentation address, and the dashboard refuses every write that is not
// from loopback: the window could not add a note, accept, stop or answer.
// They come from this process's own webview (there is no listener), so the
// portfolio sees them as local.
func TestAssetsRequestsAreLocal(t *testing.T) {
	var seen string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = r.RemoteAddr })
	h := assets(http.NotFoundHandler(), api, nil)
	req := httptest.NewRequest(http.MethodPost, "/p/alpha/api/task/T1/note", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != "127.0.0.1:0" {
		t.Errorf("the portfolio saw RemoteAddr %q, want loopback", seen)
	}
}

// The dashboard's operator writes, served in this process, take the window's
// own page (wails://localhost) and refuse any other: a page in the browser
// tab's frame is loopback too (http://localhost:3000, or http://localhost on
// port 80, whose host a bare "localhost" would match), and is refused by the
// guard and again by the dashboard itself.
func TestInProcessWritesAreTheWindowsOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	root := filepath.Join(t.TempDir(), "alpha")
	copyProject(t, root)
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	inner := assets(http.NotFoundHandler(), p, nil)
	note := func(h http.Handler, origin string) int {
		req := httptest.NewRequest(http.MethodPost, "/p/alpha/api/task/F0.T1/note", strings.NewReader(`{"note":"x"}`))
		req.Host = "localhost" // wails://localhost/…
		req.RemoteAddr = "192.0.2.1:1234"
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, h := range map[string]http.Handler{"dashboard": inner, "guard": guardApp(inner, false)} {
		for _, origin := range []string{"http://localhost", "http://localhost:3000", "http://127.0.0.1:5173", "null"} {
			if code := note(h, origin); code != http.StatusForbidden {
				t.Errorf("a note from %s = %d, want 403", origin, code)
			}
		}
	}
	for _, origin := range []string{"wails://localhost", "wails://localhost:9245", ""} {
		if code := note(guardApp(inner, false), origin); code != http.StatusOK {
			t.Errorf("a note from the window (Origin %q) = %d, want 200", origin, code)
		}
	}
}
