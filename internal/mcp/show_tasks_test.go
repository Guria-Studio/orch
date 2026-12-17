package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/state"
)

// generatedProject is a project of n tasks in phase 2, each after the one
// before, its runtime seeded.
func generatedProject(t testing.TB, n int) (string, state.Backend) {
	t.Helper()
	root := t.TempDir()
	var tasks model.TasksFile
	for i := range n {
		task := model.Task{ID: fmt.Sprintf("F2.T%d", i+1), Title: fmt.Sprintf("Task %d", i+1), Phase: 2, Model: "claude/sonnet", Status: model.StatusTodo}
		if i > 0 {
			task.Dependencies = []string{fmt.Sprintf("F2.T%d", i)}
		}
		tasks.Tasks = append(tasks.Tasks, task)
	}
	if err := model.SaveTasksFile(filepath.Join(root, "tasks.json"), tasks); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, _, err := state.Open(ctx, filepath.Join(root, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, "gen", root)
	if err := backend.Bootstrap(ctx, tasks.Tasks); err != nil {
		t.Fatal(err)
	}
	return root, backend
}

func showServer(root string, backend state.Backend) *server {
	return &server{opts: Options{
		Project:   project.New(config.Paths{}, config.Config{}, backend),
		TasksJSON: filepath.Join(root, "tasks.json"),
	}}
}

func resolve(t testing.TB, s *server, in string) show.TasksData {
	t.Helper()
	shown, err := s.resolveTasks(context.Background(), json.RawMessage(in))
	if err != nil {
		t.Fatalf("resolveTasks(%s): %v", in, err)
	}
	var d show.TasksData
	if err := json.Unmarshal(shown.Data, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestResolveTasksBlockedIsWhatTheDatabaseSays(t *testing.T) {
	root, backend := generatedProject(t, 5)
	ctx := context.Background()
	for _, id := range []string{"F2.T2", "F2.T4"} {
		if err := backend.Transition(ctx, id, model.StatusBlocked, state.Note{Author: "test", Body: "waiting"}); err != nil {
			t.Fatal(err)
		}
	}
	d := resolve(t, showServer(root, backend), `{"component":"tasks","filter":{"status":["blocked"]}}`)
	if d.Total != 2 || len(d.Rows) != 2 {
		t.Fatalf("data = %+v, want the two blocked tasks", d)
	}
	for i, id := range []string{"F2.T2", "F2.T4"} {
		r := d.Rows[i]
		if r.ID != id || r.Status != "blocked" || r.Phase != 2 || r.Deps != 1 || r.Title == "" {
			t.Errorf("row %d = %+v", i, r)
		}
	}
	if !slices.Equal(d.Filter.Status, []string{"blocked"}) {
		t.Errorf("filter = %+v, want it echoed", d.Filter)
	}
}

func TestResolveTasksReadyMatchesOrchListTasks(t *testing.T) {
	root, backend := generatedProject(t, 4)
	ctx := context.Background()
	for _, id := range []string{"F2.T1"} {
		for _, to := range []model.Status{model.StatusInProgress, model.StatusDone} {
			if err := backend.Transition(ctx, id, to, state.Note{Author: "test"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	d := resolve(t, showServer(root, backend), `{"component":"tasks","filter":{"ready":true}}`)
	var got []string
	for _, r := range d.Rows {
		got = append(got, r.ID)
	}

	cs := connect(t, showServer(root, backend).opts)
	var listed listTasksOut
	call(t, cs, "orch_list_tasks", map[string]any{"ready": true}, &listed)
	var want []string
	for _, r := range listed.Tasks {
		want = append(want, r.ID)
	}
	if !slices.Equal(got, want) || len(got) == 0 {
		t.Errorf("ready rows = %v, orch_list_tasks = %v", got, want)
	}
}

func TestResolveTasksCapsTheRows(t *testing.T) {
	root, backend := generatedProject(t, 250)
	s := showServer(root, backend)
	shown, err := s.resolveTasks(context.Background(), json.RawMessage(`{"component":"tasks"}`))
	if err != nil {
		t.Fatal(err)
	}
	var d show.TasksData
	_ = json.Unmarshal(shown.Data, &d)
	if d.Total != 250 || len(d.Rows) != show.MaxTaskRows {
		t.Fatalf("total %d, rows %d; want 250 and %d", d.Total, len(d.Rows), show.MaxTaskRows)
	}
	shown.Component = show.Tasks
	if text := show.Text(shown); !strings.HasSuffix(text, "and 50 more") {
		t.Errorf("text ends %q", text[max(0, len(text)-40):])
	}
	if d := resolve(t, s, `{"component":"tasks","limit":3}`); d.Total != 250 || len(d.Rows) != 3 {
		t.Errorf("limit 3: total %d, rows %d", d.Total, len(d.Rows))
	}
}

func TestResolveTasksNoMatch(t *testing.T) {
	root, backend := generatedProject(t, 3)
	s := showServer(root, backend)
	shown, err := s.resolveTasks(context.Background(), json.RawMessage(`{"component":"tasks","filter":{"status":["blocked"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	var d show.TasksData
	_ = json.Unmarshal(shown.Data, &d)
	if d.Total != 0 || d.Rows == nil || len(d.Rows) != 0 {
		t.Errorf("data = %+v, want no rows (an empty list, not null)", d)
	}
	shown.Component = show.Tasks
	if text := show.Text(shown); !strings.HasPrefix(text, "No tasks match") {
		t.Errorf("text = %q", text)
	}
}

// Through the tool: the text result carries the rows the bridge got.
func TestOrchShowTasksAnswersWithTheRows(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	root, backend := generatedProject(t, 3)
	opts := showServer(root, backend).opts
	opts.Show = chat.c
	cs := connect(t, opts)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "orch_show", Arguments: map[string]any{"component": "tasks"}})
	if err != nil || res.IsError {
		t.Fatalf("orch_show: %v %s", err, resultText(res))
	}
	var d show.TasksData
	_ = json.Unmarshal((<-got).Data, &d)
	if len(d.Rows) != 3 || !strings.Contains(resultText(res), "F2.T3 — Task 3 (todo)") {
		t.Errorf("rows %+v, text %q", d.Rows, resultText(res))
	}
}

// NFR-9: one read per call. Run on demand: go test -bench ResolveTasks500.
func BenchmarkResolveTasks500(b *testing.B) {
	root, backend := generatedProject(b, 500)
	s := showServer(root, backend)
	for b.Loop() {
		resolve(b, s, `{"component":"tasks","filter":{"status":["todo"]}}`)
	}
}
