package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

const openModelsTasksJSON = `{"meta":{"project":"demo"},"tasks":[
  {"id":"T1","phase":1,"title":"a","model":"pi/up","dependencies":[]},
  {"id":"T2","phase":1,"title":"b","model":"pi/up","dependencies":[]},
  {"id":"T3","phase":1,"title":"c","model":"pi/up","dependencies":[]},
  {"id":"T4","phase":1,"title":"d","model":"pi/up","dependencies":[]},
  {"id":"T5","phase":1,"title":"e","model":"pi/down","dependencies":[]}
]}`

var openModelsNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func openModels(t *testing.T, routes string, st *fakeState) openModelsPayload {
	t.Helper()
	// No models.json of this machine's is read.
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	root := writeProject(t, "spec_root: specs\n", openModelsTasksJSON)
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o700); err != nil {
		t.Fatal(err)
	}
	paths := config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")}
	writeFile(t, paths.RouterYAML(), routes)
	s, err := New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), State: st, Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return openModelsNow }
	res := get(t, s, "/api/open-models")
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/open-models = %d %s", res.StatusCode, body)
	}
	var out openModelsPayload
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func smallRoute(key, cliModel, server string) string {
	return key + ":\n  backend: pi\n  cli_model: " + cliModel + "\n  tier: cheap\n  task_size: small\n  server: " + server + "\n"
}

// TestOpenModelsSaysWhichServersAnswerAndWhatWaitsOnThem (F31.4.T1).
func TestOpenModelsSaysWhichServersAnswerAndWhatWaitsOnThem(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	var probed atomic.Int32
	never := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { probed.Add(1) }))
	defer never.Close()

	routes := smallRoute("pi/up", "a/up", up.URL+"/v1") +
		smallRoute("pi/up-again", "a/again", up.URL+"/v1/") +
		smallRoute("pi/down", "a/down", gone.URL) +
		smallRoute("pi/off", "a/off", "none") +
		"claude/opus:\n  backend: claude\n  cli_model: opus\n  tier: premium\n"
	st := &fakeState{
		tasks: []state.TaskRuntime{
			{ID: "T1", Status: model.StatusInProgress},
			{ID: "T2", Status: model.StatusTodo},
			{ID: "T3", Status: model.StatusDone},
			// Handed over: it waits on its new route, not here.
			{ID: "T4", Status: model.StatusTodo},
			{ID: "T5", Status: model.StatusBacklog},
		},
		inFlight: []state.Dispatch{{TaskID: "T1", Backend: "pi"}},
		spends: []state.Spend{
			{TaskID: "T5", Backend: "pi", Model: "a/down", TS: "2026-12-26T11:00:00Z"},
			{TaskID: "T5", Backend: "pi", Model: "a/down", TS: "2026-12-26T10:00:00Z"},
		},
		events: []state.Event{
			handover("T4", "pi/up", "claude/opus", "verify", "2026-12-26T09:00:00Z"),
			// Written before F29: no cause, not listed.
			handover("T3", "pi/up", "claude/opus", "", "2026-12-26T09:30:00Z"),
			handover("T5", "pi/down", "claude/opus", "failed", "2026-12-26T10:00:00Z"),
		},
	}
	// T5's hand-over is over: an edit of its model came after it.
	st.events = append(st.events, state.Event{TaskID: "T5", EventType: "task_edited", Extra: map[string]any{"fields": []any{"model"}}})

	out := openModels(t, routes, st)
	if len(out.Servers) != 2 {
		t.Fatalf("servers = %+v, want the two with an address", out.Servers)
	}
	a, b := out.Servers[0], out.Servers[1]
	if a.State == serverIsDown {
		a, b = b, a
	}
	// Running: never idle. Two routes on one address are one server.
	if a.Server != up.URL || a.State != serverIsUp || strings.Join(a.Routes, ",") != "pi/up,pi/up-again" ||
		a.Running != 1 || a.Pending != 1 || a.IdleS == nil || *a.IdleS != 0 {
		t.Errorf("up = %+v idle %s", a, idle(a.IdleS))
	}
	if b.Server != gone.URL || b.State != serverIsDown || b.Running != 0 || b.Pending != 0 || b.IdleS == nil || *b.IdleS != 3600 {
		t.Errorf("down = %+v idle %s", b, idle(b.IdleS))
	}
	if probed.Load() != 0 {
		t.Error("a server no route names was probed")
	}
	want := []openHandover{
		{Task: "T5", From: "pi/down", To: "claude/opus", Cause: "failed", At: "2026-12-26T10:00:00Z"},
		{Task: "T4", From: "pi/up", To: "claude/opus", Cause: "verify", At: "2026-12-26T09:00:00Z"},
	}
	if !reflect.DeepEqual(out.Handovers, want) {
		t.Errorf("handovers = %+v, want %+v", out.Handovers, want)
	}
}

// A server nothing ever ran on has no idle time, and its address is shown with
// nothing that may hold a key.
func TestOpenModelsRedactsTheAddressAndSaysNeverUsed(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	address := up.URL + "/invented-token-123/v1?key=invented-key-456"
	out := openModels(t, smallRoute("pi/up", "a/up", address), &fakeState{})
	if len(out.Servers) != 1 || out.Servers[0].Server != up.URL || out.Servers[0].IdleS != nil {
		t.Fatalf("servers = %+v, want %s never used", out.Servers, up.URL)
	}
}

// The newest 50, newest first.
func TestOpenModelsListsTheNewestFiftyHandovers(t *testing.T) {
	st := &fakeState{}
	for i := range 60 {
		st.events = append(st.events, handover("T"+strconv.Itoa(i), "pi/up", "claude/opus", "failed", "2026-12-26T09:00:00Z"))
	}
	out := openModels(t, "{}\n", st)
	if len(out.Handovers) != 50 || out.Handovers[0].Task != "T59" || out.Handovers[49].Task != "T10" {
		t.Fatalf("%d handovers, want T59 down to T10", len(out.Handovers))
	}
}

func TestOpenModelsOfAProjectWithNoServerIsEmptyLists(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	s := newPackageServer(t, cfg(ProfileOperator, ""), openModelsTasksJSON, &fakeState{})
	body := readBody(t, get(t, s, "/api/open-models"))
	if body != `{"servers":[],"handovers":[]}` {
		t.Errorf("body = %s, want empty lists", body)
	}
}

func TestOpenModelsIsRefusedToAStakeholder(t *testing.T) {
	s := newPackageServer(t, cfg(ProfileStakeholder, "test-token-stakeholder"), openModelsTasksJSON, &fakeState{})
	if got := get(t, s, "/api/open-models?token=test-token-stakeholder").StatusCode; got != http.StatusForbidden {
		t.Errorf("status = %d, want 403", got)
	}
}

func handover(task, from, to, cause, at string) state.Event {
	extra := map[string]any{"from_route": from, "to_route": to}
	if cause != "" {
		extra["cause"] = cause
	}
	return state.Event{TaskID: task, EventType: "escalate", TS: at, Extra: extra}
}

func idle(s *int) string {
	if s == nil {
		return "never"
	}
	return strconv.Itoa(*s)
}
