package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

// newSteerServer is a dashboard with the operator's write endpoints over a real
// database whose T-1 is in-progress.
func newSteerServer(t *testing.T, profile Profile, token string) (*Server, state.Backend) {
	t.Helper()
	ctx := context.Background()
	root := writeProject(t, "spec_root: specs\n", testTasksJSON)
	db, _, err := state.Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, "demo", root)
	tasks, err := model.LoadTasksFile(filepath.Join(root, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Bootstrap(ctx, tasks.Tasks); err != nil {
		t.Fatal(err)
	}
	if err := backend.Transition(ctx, "T-1", model.StatusInProgress, state.Note{}); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	s, err := New(cfg(profile, token), Options{
		Static: spaHandler(t),
		State:  backend,
		Paths:  config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")},
		Steer:  &project.Steer{Backend: backend, StateDir: stateDir},
		Editor: &project.TaskEditor{TasksJSON: filepath.Join(root, "tasks.json"), StateDir: stateDir, Backend: backend, Source: "dashboard"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s, backend
}

func steerPost(t *testing.T, s *Server, path, body, remote, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Host = "127.0.0.1:7420"
	req.RemoteAddr = remote
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Authorization", "Bearer test-token-stakeholder")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// TestSteerEndpointsRefuseAnyoneButTheLocalOperator: #356. Stakeholders,
// callers off this machine and pages from another site are refused, and
// none of them moved the task.
func TestSteerEndpointsRefuseAnyoneButTheLocalOperator(t *testing.T) {
	for _, tc := range []struct {
		name, remote, origin string
		profile              Profile
	}{
		{"stakeholder", "127.0.0.1:50000", "", ProfileStakeholder},
		{"not loopback", "192.168.1.20:50000", "", ProfileOperator},
		{"cross-origin", "127.0.0.1:50000", "https://evil.example", ProfileOperator},
		{"another local server", "127.0.0.1:50000", "http://localhost:3000", ProfileOperator},
		{"another port of this host", "127.0.0.1:50000", "http://127.0.0.1:5173", ProfileOperator},
		{"a sandboxed frame", "127.0.0.1:50000", "null", ProfileOperator},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := ""
			if tc.profile == ProfileStakeholder {
				token = "test-token-stakeholder"
			}
			s, backend := newSteerServer(t, tc.profile, token)
			for _, path := range []string{"/api/task/T-1/stop", "/api/task/T-1/note", "/api/task/T-1/answer"} {
				rec := steerPost(t, s, path, `{"note":"x","answer":"x"}`, tc.remote, tc.origin)
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s = %d, want 403: %s", path, rec.Code, rec.Body)
				}
			}
			rt, _ := backend.Task(context.Background(), "T-1")
			if rt.Status != model.StatusInProgress || len(prompt.OperatorNotes(rt.Comments)) != 0 {
				t.Errorf("a refused request wrote: %s, %v", rt.Status, rt.Comments)
			}
		})
	}
}

func TestSteerEndpointsForTheLocalOperator(t *testing.T) {
	s, backend := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()

	rec := steerPost(t, s, "/api/task/T-1/note", `{"note":"keep it small"}`, "127.0.0.1:50000", "http://127.0.0.1:7420")
	if rec.Code != http.StatusOK {
		t.Fatalf("note = %d: %s", rec.Code, rec.Body)
	}
	rec = steerPost(t, s, "/api/task/T-1/stop", `{"hold":true}`, "127.0.0.1:50000", "http://127.0.0.1:7420")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no orch run is running") {
		t.Fatalf("stop = %d: %s", rec.Code, rec.Body)
	}
	rt, _ := backend.Task(ctx, "T-1")
	if rt.Status != model.StatusBlocked {
		t.Errorf("T-1 = %s, want blocked (held, no run)", rt.Status)
	}
	if got := prompt.OperatorNotes(rt.Comments); len(got) != 1 || got[0] != "keep it small" {
		t.Errorf("notes = %q", got)
	}
	if rec := steerPost(t, s, "/api/task/NOPE/note", `{"note":"x"}`, "127.0.0.1:50000", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown task = %d, want 404", rec.Code)
	}
	if rec := steerPost(t, s, "/api/task/T-1/note", `{"note":"  "}`, "127.0.0.1:50000", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("empty note = %d, want 400", rec.Code)
	}
}

// A hold on a done task is an illegal move (409); a dashboard built without
// Steer has no such routes (404).
func TestSteerEndpointsConflictAndAbsence(t *testing.T) {
	s, backend := newSteerServer(t, ProfileOperator, "")
	if err := backend.Transition(context.Background(), "T-1", model.StatusDone, state.Note{}); err != nil {
		t.Fatal(err)
	}
	if rec := steerPost(t, s, "/api/task/T-1/stop", `{"hold":true}`, "127.0.0.1:50000", ""); rec.Code != http.StatusConflict {
		t.Errorf("hold on a done task = %d, want 409: %s", rec.Code, rec.Body)
	}

	off, err := New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), State: backend})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/task/T-1/stop", "/api/task/T-1/note"} {
		if rec := steerPost(t, off, path, `{"note":"x"}`, "127.0.0.1:50000", ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s without Steer = %d, want 404", path, rec.Code)
		}
	}
}

// orch_ask's question shows on the task, and the operator answers it from the
// dashboard: back to todo with the answer for the next attempt.
func TestAnswerEndpoint(t *testing.T) {
	s, backend := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()
	if err := project.Ask(ctx, backend, "T-1", "Which port?", []string{"8000", "8080"}, "claude"); err != nil {
		t.Fatal(err)
	}

	resp := get(t, s, "/api/task/T-1")
	var task struct {
		Question *project.Question `json:"question"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if task.Question == nil || task.Question.Text != "Which port?" || len(task.Question.Options) != 2 {
		t.Fatalf("question = %+v, want the open question", task.Question)
	}

	if rec := steerPost(t, s, "/api/task/T-1/answer", `{"answer":"  "}`, "127.0.0.1:50000", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("empty answer = %d, want 400", rec.Code)
	}
	if rec := steerPost(t, s, "/api/task/T-1/answer", `{"answer":"8080"}`, "127.0.0.1:50000", "http://127.0.0.1:7420"); rec.Code != http.StatusOK {
		t.Fatalf("answer = %d: %s", rec.Code, rec.Body)
	}
	rt, _ := backend.Task(ctx, "T-1")
	if notes := prompt.OperatorNotes(rt.Comments); rt.Status != model.StatusTodo || len(notes) != 1 || !strings.Contains(notes[0], "8080") {
		t.Errorf("T-1 = %s, notes %q; want todo with the answer", rt.Status, notes)
	}
	if rec := steerPost(t, s, "/api/task/T-1/answer", `{"answer":"8000"}`, "127.0.0.1:50000", ""); rec.Code != http.StatusConflict {
		t.Errorf("a second answer = %d, want 409", rec.Code)
	}
}

// The agent's question is the operator's: a client session the operator
// opened the task routes to gets neither the question nor its comment.
func TestQuestionStaysWithTheOperator(t *testing.T) {
	s, backend := newSteerServer(t, ProfileStakeholder, "test-token-stakeholder")
	s.cfg.StakeholderRoutes = append(s.cfg.StakeholderRoutes, "api_tasks", "api_task_detail")
	if err := project.Ask(context.Background(), backend, "T-1", "Which port?", []string{"8000"}, "claude"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/task/T-1", "/api/tasks"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "127.0.0.1:7420"
		req.Header.Set("Authorization", "Bearer test-token-stakeholder")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body)
		}
		if body := rec.Body.String(); strings.Contains(body, "Which port?") || strings.Contains(body, `"question"`) {
			t.Errorf("%s gave a client the question: %s", path, body)
		}
	}
}

// Answered, the exchange is still the operator's: a client session — the
// stakeholder profile, or the portal behind the tunnel — gets neither the
// question nor the answer that quotes it; the operator keeps both.
func TestAnsweredQuestionStaysWithTheOperator(t *testing.T) {
	ctx := context.Background()
	s, backend := newSteerServer(t, ProfileStakeholder, "test-token-stakeholder")
	s.cfg.StakeholderRoutes = append(s.cfg.StakeholderRoutes, "api_tasks", "api_task_detail")
	if err := project.Ask(ctx, backend, "T-1", "Which port?", []string{"8000"}, "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.steer.Answer(ctx, "T-1", "8080 please"); err != nil {
		t.Fatal(err)
	}
	private := func(t *testing.T, where, body string) {
		t.Helper()
		if strings.Contains(body, "Which port?") || strings.Contains(body, "8080 please") {
			t.Errorf("%s gave a client the exchange: %s", where, body)
		}
	}
	for _, path := range []string{"/api/task/T-1", "/api/tasks"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "127.0.0.1:7420"
		req.Header.Set("Authorization", "Bearer test-token-stakeholder")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("stakeholder %s = %d: %s", path, rec.Code, rec.Body)
		}
		private(t, "stakeholder "+path, rec.Body.String())
	}

	op, _ := newSteerServer(t, ProfileOperator, "")
	op.state, op.steer = s.state, s.steer
	portal := func(r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), portalViewKey{}, true))
	}
	detail := httptest.NewRequest(http.MethodGet, "/api/task/T-1", nil)
	detail.SetPathValue("task_id", "T-1")
	for name, h := range map[string]func(http.ResponseWriter, *http.Request){
		"detail": func(w http.ResponseWriter, r *http.Request) { op.handleTaskDetail(w, r) },
		"list":   func(w http.ResponseWriter, r *http.Request) { op.handleTasks(w, r) },
	} {
		req := detail
		if name == "list" {
			req = httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
		}
		rec := httptest.NewRecorder()
		h(rec, portal(req))
		private(t, "portal "+name, rec.Body.String())

		rec = httptest.NewRecorder()
		h(rec, req)
		if body := rec.Body.String(); !strings.Contains(body, "8080 please") {
			t.Errorf("the operator's %s lost the answer: %s", name, body)
		}
	}
}

// TestLineComments: the route's gates and limits, and what it writes.
func TestLineComments(t *testing.T) {
	const path = "/api/task/T-1/comments"
	one := `{"path":"a.go","line":2,"side":"new","code":"x","text":"%s"}`
	body := func(n int, text string) string {
		return `{"comments":[` + strings.TrimSuffix(strings.Repeat(fmt.Sprintf(one, text)+",", n), ",") + `]}`
	}
	for _, c := range []struct {
		name, body, remote, origin string
		profile                    Profile
		status                     int
	}{
		{"stakeholder", body(1, "x"), "127.0.0.1:50000", "", ProfileStakeholder, http.StatusForbidden},
		{"cross-origin", body(1, "x"), "127.0.0.1:50000", "https://evil.example", ProfileOperator, http.StatusForbidden},
		{"not loopback", body(1, "x"), "192.168.1.20:50000", "", ProfileOperator, http.StatusForbidden},
		{"none", `{"comments":[]}`, "127.0.0.1:50000", "", ProfileOperator, http.StatusBadRequest},
		{"31", body(31, "x"), "127.0.0.1:50000", "", ProfileOperator, http.StatusBadRequest},
		{"long text", body(1, strings.Repeat("x", 1001)), "127.0.0.1:50000", "", ProfileOperator, http.StatusBadRequest},
		{"running", body(1, "x"), "127.0.0.1:50000", "", ProfileOperator, http.StatusConflict},
		{"30 long ones", body(30, strings.Repeat("あ", 1000)), "127.0.0.1:50000", "", ProfileOperator, http.StatusOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			token := ""
			if c.profile == ProfileStakeholder {
				token = "test-token-stakeholder"
			}
			s, backend := newSteerServer(t, c.profile, token)
			if c.status == http.StatusOK {
				if err := backend.Transition(context.Background(), "T-1", model.StatusDone, state.Note{}); err != nil {
					t.Fatal(err)
				}
			}
			rec := steerPost(t, s, path, c.body, c.remote, c.origin)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d: %.200s", rec.Code, c.status, rec.Body.String())
			}
			got, err := backend.Task(context.Background(), "T-1")
			if err != nil {
				t.Fatal(err)
			}
			if n := len(prompt.ReviewComments(got.Comments)); (n > 0) != (c.status == http.StatusOK) {
				t.Errorf("%d comments written", n)
			}
		})
	}
}

// The desktop says it is the one asking, so its card can say "you"; what it
// allowed a task's agent is recorded without moving the task.
func TestDecisionsSayWhoAsked(t *testing.T) {
	s, backend := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()
	rec := steerPost(t, s, "/api/task/T-1/allowed", `{"rules":["Bash(ffmpeg:*)"],"client":"desktop"}`, "127.0.0.1:50000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed = %d: %s", rec.Code, rec.Body)
	}
	rt, _ := backend.Task(ctx, "T-1")
	last := string(rt.Comments[len(rt.Comments)-1])
	if rt.Status != model.StatusInProgress || !strings.Contains(last, `"via":"desktop"`) || !strings.Contains(last, `"decision":"allowed"`) {
		t.Errorf("T-1 = %s, %s", rt.Status, last)
	}
	if rec := steerPost(t, s, "/api/task/T-1/allowed", `{"rules":["x"]}`, "192.168.1.20:50000", ""); rec.Code != http.StatusForbidden {
		t.Errorf("not loopback = %d, want 403", rec.Code)
	}
}
