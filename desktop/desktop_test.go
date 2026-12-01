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
	if s, err := loadSettings(path); err != nil || s.Projects != "" {
		t.Errorf("first launch = %+v, %v; want empty, no error", s, err)
	}
	if err := saveSettings(path, Settings{Projects: "~/code/*"}); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(path); err != nil || s.Projects != "~/code/*" {
		t.Errorf("saved = %+v, %v", s, err)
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
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>orch</title>")}}
	h := assets(ui, newProjects(Settings{}))
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if r := get("/app/"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "orch") {
		t.Errorf("/app/ = %d %q", r.Code, r.Body.String())
	}
	if r := get("/"); r.Code != http.StatusFound || r.Header().Get("Location") != "/app/#setup" {
		t.Errorf("/ with no projects = %d → %q, want the setup page", r.Code, r.Header().Get("Location"))
	}
	if r := get("/api/portfolio"); r.Code != http.StatusServiceUnavailable {
		t.Errorf("/api/portfolio with no projects = %d, want 503", r.Code)
	}
}

// The projects a person picks are served in this process, and a pattern
// that opens nothing changes nothing.
func TestProjects(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	root := filepath.Join(dir, "alpha")
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	tasks := `{"meta":{"project":"Alpha"},"tasks":[{"id":"T-1","phase":0,"title":"One","model":"claude/sonnet","status":"todo","dependencies":[],"estimateHours":1.0}]}`
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte(tasks), 0o600); err != nil {
		t.Fatal(err)
	}

	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.SetPattern(filepath.Join(dir, "nothing-*")); err == nil {
		t.Error("a pattern that matches nothing was accepted")
	}
	if err := p.SetPattern(filepath.Join(dir, "*")); err != nil {
		t.Fatal(err)
	}
	rows, err := readPortfolio(p)
	if err != nil || len(rows) != 1 || rows[0].Name != "Alpha" {
		t.Errorf("portfolio = %+v, %v", rows, err)
	}
	if s, err := loadSettings(settingsPath()); err != nil || s.Projects != filepath.Join(dir, "*") {
		t.Errorf("saved settings = %+v, %v", s, err)
	}
}

// A conversation's agents: the project's own acp.agents first, then the
// registry; a config that does not load is an error, never the registry.
func TestAgents(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, ".orchestrator", "config.yaml")
	if err := os.WriteFile(cfg, []byte("acp:\n  agents:\n    mine: [my-agent, acp]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := newChatService().Agents(root)
	if err != nil || len(ids) < 2 || ids[0] != "mine" || !slices.Contains(ids, "codex-acp") {
		t.Errorf("agents = %v, %v; want mine first, then the registry", ids, err)
	}
	if err := os.WriteFile(cfg, []byte("acp: [not a map\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newChatService().Agents(root); err == nil {
		t.Error("a broken config.yaml must be an error")
	}
}
