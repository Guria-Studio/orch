package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

const (
	// S-1 is over both limits of a small route, S-2 has no estimate.
	sizeTasksJSON = `{"meta": {"project": "demo"}, "tasks": [
  {"id": "S-1", "phase": 0, "title": "Big", "model": "pi/qwen", "status": "todo",
   "dependencies": [], "estimateHours": 2, "files": ["a", "b", "c", "d"]},
  {"id": "S-2", "phase": 0, "title": "Unsized", "model": "pi/qwen", "status": "todo", "dependencies": []}
]}`
	smallRouter  = "pi/qwen:\n  backend: pi\n  cli_model: qwen\n  tier: cheap\n  task_size: small\n"
	normalRouter = "pi/qwen:\n  backend: pi\n  cli_model: qwen\n  tier: cheap\n"
)

func writeRouter(t *testing.T, s *Server, body string) {
	t.Helper()
	dir := filepath.Join(s.paths.Root, ".orchestrator")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model_router.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func sizeServer(t *testing.T, st StateReader, router string) *Server {
	t.Helper()
	s, root := newMoneyServer(t, st, nil)
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte(sizeTasksJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	writeRouter(t, s, router)
	return s
}

// sizeRows is path's answer to /api/tasks, by task id, as the JSON spells it:
// an absent key is what these tests are about.
func sizeRows(t *testing.T, s *Server, path string) map[string]map[string]any {
	t.Helper()
	resp := get(t, s, path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s = %d, want 200", path, resp.StatusCode)
	}
	var got struct {
		Tasks []map[string]any `json:"tasks"`
	}
	decode(t, resp, &got)
	out := map[string]map[string]any{}
	for _, row := range got.Tasks {
		id, _ := row["id"].(string)
		out[id] = row
	}
	return out
}

func advice(kind string, value, limit float64) map[string]any {
	return map[string]any{"kind": kind, "value": value, "limit": limit}
}

func TestTasksOnASmallRouteSayTheSizeAndTheAdvice(t *testing.T) {
	s := sizeServer(t, &fakeState{}, smallRouter)
	rows := sizeRows(t, s, "/api/tasks")
	var detail map[string]any
	decode(t, get(t, s, "/api/task/S-1"), &detail)

	want := []any{advice("size.files", 4, 3), advice("size.estimate", 2, 1)}
	for name, row := range map[string]map[string]any{"list": rows["S-1"], "detail": detail} {
		if row["task_size"] != "small" {
			t.Errorf("%s: task_size = %v, want small", name, row["task_size"])
		}
		if !reflect.DeepEqual(row["advice"], want) {
			t.Errorf("%s: advice = %v, want %v", name, row["advice"], want)
		}
	}
}

func TestTasksOnANormalRouteHaveNeitherKey(t *testing.T) {
	row := sizeRows(t, sizeServer(t, &fakeState{}, normalRouter), "/api/tasks")["S-1"]
	if row == nil {
		t.Fatal("no S-1")
	}
	for _, key := range []string{"task_size", "advice"} {
		if v, ok := row[key]; ok {
			t.Errorf("%s = %v, want no key", key, v)
		}
	}
}

func TestATaskTheDatabaseCallsDoneHasNoAdvice(t *testing.T) {
	s := sizeServer(t, &fakeState{tasks: []state.TaskRuntime{{ID: "S-1", Status: model.StatusDone}}}, smallRouter)
	rows := sizeRows(t, s, "/api/tasks")
	if v, ok := rows["S-1"]["advice"]; ok {
		t.Errorf("done S-1: advice = %v, want none", v)
	}
	if rows["S-2"]["advice"] == nil {
		t.Error("S-2 is not done and lost its advice")
	}
}

func TestABrokenRouterKeepsOnlyTheMissingEstimate(t *testing.T) {
	rows := sizeRows(t, sizeServer(t, &fakeState{}, "pi/qwen: [\n"), "/api/tasks")
	for id, row := range rows {
		if v, ok := row["task_size"]; ok {
			t.Errorf("%s: task_size = %v, want no key", id, v)
		}
	}
	if v, ok := rows["S-1"]["advice"]; ok {
		t.Errorf("S-1: advice = %v, want none without sizes", v)
	}
	want := []any{advice("estimate.missing", 0, 0)}
	if got := rows["S-2"]["advice"]; !reflect.DeepEqual(got, want) {
		t.Errorf("S-2: advice = %v, want %v", got, want)
	}
}

// A client on the portal reads the same handlers as the operator, and gets
// neither field.
func TestAClientGetsNeitherSizeNorAdvice(t *testing.T) {
	s := sizeServer(t, &fakeState{}, smallRouter)
	for name, call := range map[string]struct {
		path    string
		handler http.HandlerFunc
	}{
		"list":   {"/api/tasks", s.handleTasks},
		"detail": {"/api/task/S-1", s.handleTaskDetail},
	} {
		body := func(client bool) string {
			req := httptest.NewRequest(http.MethodGet, call.path, nil)
			req.SetPathValue("task_id", "S-1")
			if client {
				req = req.WithContext(context.WithValue(req.Context(), portalViewKey{}, true))
			}
			rec := httptest.NewRecorder()
			call.handler(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"S-1"`) {
				t.Fatalf("%s = %d %s", name, rec.Code, rec.Body)
			}
			return rec.Body.String()
		}
		operator, client := body(false), body(true)
		for _, key := range []string{`"task_size"`, `"advice"`} {
			if !strings.Contains(operator, key) {
				t.Errorf("%s: the operator's has no %s: the fixture hides nothing", name, key)
			}
			if strings.Contains(client, key) {
				t.Errorf("%s: the client got %s: %s", name, key, client)
			}
		}
	}
}

// The portfolio builds a row per project from loadTasks, which must stay cheap:
// the router and the advice belong to loadView.
func TestThePortfolioRowDoesNotReadTheRouter(t *testing.T) {
	s := sizeServer(t, &fakeState{}, smallRouter)
	cheap, err := s.loadTasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cheap.Small != nil || cheap.Advice != nil {
		t.Errorf("loadTasks = small %v, advice %v, want neither", cheap.Small, cheap.Advice)
	}
	full, err := s.loadView(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !full.Small["S-1"] || len(full.Advice["S-1"]) == 0 {
		t.Errorf("loadView = small %v, advice %v, want both for S-1", full.Small, full.Advice)
	}
}
