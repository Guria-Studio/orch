package dashboard

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
)

// The read endpoints of G5.2(b): everything the trimmed operator SPA fetches
// that is not the tunnel and not the SSE stream.
//
// All four start from one `projectView`, which is two queries. A handler that
// wanted a third would be a handler that has drifted from the others about
// what "the project" currently is.

// readRoutes are appended to the (a) routes in routes().
func (s *Server) readRoutes() []route {
	return []route{
		{pattern: "GET /api/tasks", name: "api_tasks", handler: s.handleTasks},
		{pattern: "GET /api/task/{task_id}", name: "api_task_detail", handler: s.handleTaskDetail},
		{pattern: "GET /api/graph", name: "api_graph", handler: s.handleGraph},
		{pattern: "GET /api/events", name: "api_events", handler: s.handleEvents},
	}
}

// tasksPayload is `/api/tasks`'s body.
//
// `count` is what the filters left; `total` is the project. Both, because a
// page that shows "12 tasks" after a filter and has no way to say "of 143"
// makes an empty filter look like an empty project.
type tasksPayload struct {
	ProjectID   string         `json:"project_id"`
	ProjectRoot string         `json:"project_root"`
	Summary     summaryPayload `json:"summary"`
	Tasks       []taskPayload  `json:"tasks"`
	Count       int            `json:"count"`
	Total       int            `json:"total"`
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	view, err := s.loadView(r.Context())
	if err != nil {
		s.failRead(w, "tasks", err)
		return
	}

	q := r.URL.Query()
	filters := taskFilters{
		Status:         q.Get("status"),
		Model:          q.Get("model"),
		Q:              q.Get("q"),
		Parallelizable: q.Get("parallelizable") == "1",
	}
	// An unparseable `phase` is no filter rather than a 400, matching
	// FastAPI only in effect: there a bad int is a 422 the SPA never sends.
	// Treating it as absent keeps a hand-typed URL useful instead of terse.
	filters.Phase = phaseQuery(r)

	filtered := view.filter(filters)
	rows := make([]taskPayload, 0, len(filtered))
	client := s.clientView(r)
	for _, t := range filtered {
		rows = append(rows, withoutQuestion(view.task(t), client))
	}

	writeJSON(w, http.StatusOK, tasksPayload{
		ProjectID:   s.paths.ID,
		ProjectRoot: s.paths.Root,
		Summary:     toSummaryPayload(view.Summary),
		Tasks:       rows,
		Count:       len(rows),
		Total:       len(view.Tasks),
	})
}

func (s *Server) handleTaskDetail(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("task_id")
	view, err := s.loadView(r.Context())
	if err != nil {
		s.failRead(w, "task", err)
		return
	}
	for _, t := range view.Tasks {
		if t.ID != taskID {
			continue
		}
		payload := withoutQuestion(view.task(t), s.clientView(r))
		// Only this endpoint carries it, because only this one is answering
		// about a single task. On a list it would be a column repeating what
		// the `parallelizable=1` filter already says.
		para := view.Parallelizable[t.ID]
		payload.Parallelizable = &para
		payload.MaxAttempts = s.maxAttempts()
		writeJSON(w, http.StatusOK, payload)
		return
	}
	// A curation (#452) lives in the database only; Curate now links to it.
	if strings.HasPrefix(taskID, knowledge.CurateTaskPrefix) {
		rows, err := project.RuntimeOf(r.Context(), s.state, taskID)
		if err != nil {
			s.failRead(w, "task", err)
			return
		}
		if len(rows) == 1 {
			writeJSON(w, http.StatusOK, view.task(model.Task{ID: taskID, Status: rows[0].Status, Model: rows[0].LastModel,
				Title: "Curate the project's lessons (" + knowledge.Dir + "/)", Files: []string{knowledge.Dir + "/"}}))
			return
		}
	}
	writeJSON(w, http.StatusNotFound, errorPayload{Detail: "task not found: " + taskID})
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	view, err := s.loadView(r.Context())
	if err != nil {
		s.failRead(w, "graph", err)
		return
	}
	writeJSON(w, http.StatusOK, view.graph())
}

// eventsPayload is `/api/events`'s body.
type eventsPayload struct {
	Events []eventPayload `json:"events"`
	Count  int            `json:"count"`
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if s.state == nil {
		s.failRead(w, "events", errNoBackend)
		return
	}
	limit := clampLimit(r.URL.Query().Get("limit"))

	// With a task_id, the last `limit` events OF THAT TASK. Python took the
	// project's last `limit` first and filtered them, so a run that wrote a lot
	// hid a task's own history.
	//
	// The SSE stream (stream.go) still joins on to it: both go by event id and
	// filter by the same task, and the stream starts at the newest id when it
	// opens. So the history followed by the stream is one sequence, with no row
	// missing and none twice. An event written between the two requests is the
	// client's to handle: with the stream opened first it is in both, as one
	// row (raw.id); with the history read first it is in neither.
	var (
		events []project.Event
		err    error
	)
	if taskID := r.URL.Query().Get("task_id"); taskID != "" {
		events, err = s.state.Events(r.Context(), taskID, limit)
	} else {
		events, err = s.state.AllEvents(r.Context(), limit)
	}
	if err != nil {
		s.failRead(w, "events", err)
		return
	}

	rows := make([]eventPayload, 0, len(events))
	prices := s.pricing()
	for _, e := range events {
		rows = append(rows, formatEvent(project.PriceAttempt(e, prices)))
	}
	writeJSON(w, http.StatusOK, eventsPayload{Events: rows, Count: len(rows)})
}

// clampLimit reproduces FastAPI's `Query(200, ge=1, le=1000)` without its 422:
// out of range clamps rather than refuses. A hand-typed `?limit=0` asking for
// nothing is a mistake worth correcting; `?limit=99999` is a browser about to
// be handed a hundred thousand rows.
func clampLimit(raw string) int {
	const (
		def = 200
		lo  = 1
		hi  = 1000
	)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// errorPayload is FastAPI's `HTTPException` body, which the SPA reads as
// `detail`.
type errorPayload struct {
	Detail string `json:"detail"`
}

// failRead answers a read that could not be served.
//
// 500 with the reason, and the reason is logged in full. Python returns the
// exception text to the client; here the client gets a sentence naming what
// failed and the operator gets the wrapped error in the log, because the
// wrapped error carries absolute paths.
func (s *Server) failRead(w http.ResponseWriter, what string, err error) {
	s.log.Error("dashboard read failed", "endpoint", what, "err", err)
	writeJSON(w, http.StatusInternalServerError,
		errorPayload{Detail: "could not read the project's " + what})
}

// phaseQuery is `?phase=` as a phase number, nil when absent. A value that is
// not a number is no filter rather than a 400: a hand-typed URL stays useful.
func phaseQuery(r *http.Request) *int {
	n, err := strconv.Atoi(r.URL.Query().Get("phase"))
	if err != nil {
		return nil
	}
	return &n
}

// inPhase is the tasks of phase, or all of them when phase is nil.
func inPhase(tasks []model.Task, phase *int) []model.Task {
	if phase == nil {
		return tasks
	}
	out := make([]model.Task, 0, len(tasks))
	for _, t := range tasks {
		if t.Phase == *phase {
			out = append(out, t)
		}
	}
	return out
}

// maxAttempts is retry.max_attempts as the engine applies it to a failed
// dispatch (its default, 2, when unset). A failure class or verify can set
// its own cap; this is the one that governs the common case.
func (s *Server) maxAttempts() *int {
	n := config.Defaults().Retry.MaxAttempts
	if loaded, err := config.Load(s.paths.ConfigYAML, s.paths.Root); err == nil && loaded.Config.Retry.MaxAttempts > 0 {
		n = loaded.Config.Retry.MaxAttempts
	}
	return &n
}
