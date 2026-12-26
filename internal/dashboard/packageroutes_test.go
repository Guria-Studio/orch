package dashboard

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/state"
)

const packageTasksJSON = `{
  "meta": {"project": "demo"},
  "tasks": [
    {"id": "F1.1.T1", "phase": 1, "title": "Form", "model": "claude/sonnet",
     "dependencies": [], "specRef": "specs/f1.md#F1.1.T1"},
    {"id": "F1.1.T2", "phase": 1, "title": "Close", "model": "claude/sonnet",
     "dependencies": ["F1.1.T1"]}
  ]
}`

func newPackageServer(t *testing.T, c Config, tasksJSON string, st StateReader) *Server {
	t.Helper()
	root := writeProject(t, "spec_root: specs\n", tasksJSON)
	if err := os.Mkdir(filepath.Join(root, "specs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "specs", "f1.md"), "# F1 — Accounts\n\n## F1.1 — Package: Login\n")
	s, err := New(c, Options{
		Static: spaHandler(t),
		State:  st,
		Paths:  config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func readBody(t *testing.T, res *http.Response) string {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestPackagesPayload(t *testing.T) {
	st := &fakeState{
		tasks: []state.TaskRuntime{
			{ID: "F1.1.T1", Status: "done"},
			{ID: "F1.1.T2", Status: "done", Comments: []json.RawMessage{json.RawMessage(`{"author":"claude/sonnet","body":"Verdict: ready"}`)}},
		},
		events: []state.Event{{TaskID: "F1.1.T1", EventType: "verify_passed", Extra: map[string]any{"reviewer": "codex"}}},
		spends: []state.Spend{{TaskID: "F1.1.T1", Model: "claude-sonnet-5", CostUSD: 0.5, TS: "2026-12-01T10:00:00Z"}},
	}
	s := newPackageServer(t, cfg(ProfileOperator, ""), packageTasksJSON, st)
	res := get(t, s, "/api/packages")
	body := readBody(t, res)
	const want = `[{"id":"F1.1","phase":1,"title":"Login","tasks":[` +
		`{"id":"F1.1.T1","title":"Form","status":"done","findings":{"blocking":0,"minor":0},"cost_usd":0.5},` +
		`{"id":"F1.1.T2","title":"Close","status":"done"}],` +
		`"closer_task":"F1.1.T2","verdict":"Verdict: ready"}]`
	if res.StatusCode != http.StatusOK || body != want {
		t.Errorf("GET /api/packages = %d %s, want 200 %s", res.StatusCode, body, want)
	}
	// The log is read once for the project, not once per task.
	if st.allEventAsks != 1 {
		t.Errorf("the event log was read %d times, want 1", st.allEventAsks)
	}
}

func TestPackagesOfAProjectWithNoneIsAnEmptyList(t *testing.T) {
	s := newPackageServer(t, cfg(ProfileOperator, ""), `{"meta":{"project":"demo"},"tasks":[]}`, &fakeState{})
	res := get(t, s, "/api/packages")
	if body := readBody(t, res); res.StatusCode != http.StatusOK || body != "[]" {
		t.Errorf("GET /api/packages = %d %s, want 200 []", res.StatusCode, body)
	}
}

func TestPackagesRefusesAStakeholder(t *testing.T) {
	const token = "test-token-stakeholder"
	c := cfg(ProfileStakeholder, token)
	s := newPackageServer(t, c, packageTasksJSON, &fakeState{})
	res := get(t, s, "/api/packages?token="+token)
	if body := readBody(t, res); res.StatusCode != http.StatusForbidden {
		t.Errorf("GET /api/packages as a stakeholder = %d %s, want 403", res.StatusCode, body)
	}
}

// The specs only give titles here: one that cannot be read costs its titles,
// not the view.
func TestPackagesWithASpecThatCannotBeRead(t *testing.T) {
	const tasks = `{"meta":{"project":"demo"},"tasks":[
	  {"id":"F2.1.T1","phase":2,"title":"Broken","model":"claude/sonnet","dependencies":[],"specRef":"specs/broken.md#F2.1.T1"},
	  {"id":"F1.1.T1","phase":1,"title":"Form","model":"claude/sonnet","dependencies":[],"specRef":"specs/f1.md#F1.1.T1"}]}`
	s := newPackageServer(t, cfg(ProfileOperator, ""), tasks, &fakeState{})
	// A directory where a spec should be: it is there and cannot be read.
	if err := os.Mkdir(filepath.Join(s.paths.Root, "specs", "broken.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	res := get(t, s, "/api/packages")
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"F1.1","phase":1,"title":"Login"`) ||
		!strings.Contains(body, `"id":"F2.1","phase":2,"title":""`) {
		t.Errorf("GET /api/packages = %d %s, want 200 with the title that could be read", res.StatusCode, body)
	}
}
