package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
)

// projectView is what every task-shaped endpoint starts from: the DAG as
// tasks.json declares it, the statuses the database actually holds, and the
// figures derived from both. Ported from `_load_project_view`.
//
// Built per request. Python caches it on the app for the life of a page load;
// here every handler is its own request and the cost is two queries, so a
// cache would buy the time back and owe a whole invalidation problem. If a
// profile ever says otherwise, the place to put one is here, not in each
// handler.
// errNoBackend is what a read endpoint hits when the server was built without
// a state backend. Possible only in a test or a caller that skipped Options —
// New takes State as optional because (a) shipped before any endpoint needed
// it — so it is an error rather than an empty payload, which would read as
// "this project has no tasks".
var errNoBackend = errors.New("dashboard: no state backend")

// errNoTunnelManager is `tunnel.enabled: true` with no manager wired — a
// wiring bug rather than a config state, which is why it is a 500 and not the
// 404 a disabled tunnel gets.
var errNoTunnelManager = errors.New("dashboard: tunnel enabled but no manager")

type projectView struct {
	// ProjectName is tasks.json's `meta.project`, empty when the file names
	// none. The portfolio row needs a human name to show beside the id; every
	// other consumer ignores it.
	ProjectName string
	// Phases is tasks.json's `meta.phases`, which is where a phase's NAME
	// comes from — the ids are on the tasks, the names only here.
	Phases           []model.Phase
	Tasks            []model.Task
	Summary          graph.Summary
	Parallelizable   map[string]bool
	DownstreamImpact map[string]int
	CriticalPath     map[string]bool
	HumanHours       map[string]float64
	LastUpdated      map[string]string
	// PRs is each task's pull request and CI state, by id, for the tasks
	// that have one.
	PRs map[string]project.TaskRuntime
	// MergedLocally is the tasks squash-merged into the base here, with no
	// PR (vcs.provider: local, #455).
	MergedLocally map[string]bool
	// Stalled is the running tasks whose last event is agent_stalled: the
	// watch saw their log go silent and nothing has happened since (#533).
	Stalled map[string]bool
	// Looping is the running tasks whose last event is a sure loop: the
	// watch saw their agent make the same call over and over.
	Looping map[string]bool
	// Waiting is the running tasks whose last event is agent_waiting: silent,
	// but their processes or files show work (#524).
	Waiting map[string]*waitingPayload
	// Denied is the tool calls each task's latest attempt was refused
	// without asking, for the tasks whose latest attempt was refused any.
	Denied map[string]*deniedPayload
	// Small is the tasks whose route takes small tasks only, and Advice what
	// graph.Advise says of each task (F28).
	Small  map[string]bool
	Advice map[string][]advicePayload
	// Handovers is the tasks another route has now (F29).
	Handovers map[string]*handoverPayload
}

// loadTasks is the part of the view that does not come from the events:
// ProjectName, Phases, Tasks and Summary. The portfolio row needs no more.
func (s *Server) loadTasks(ctx context.Context) (projectView, error) {
	var v projectView
	if s.state == nil {
		return v, errNoBackend
	}

	f, err := project.Definitions(s.paths.TasksJSON())
	if err != nil {
		return v, fmt.Errorf("reading %s: %w", s.paths.TasksJSON(), err)
	}
	tasks, err := project.Hydrate(ctx, s.state, f.Tasks)
	if err != nil {
		return v, err
	}
	v.ProjectName = f.Meta.Project
	v.Phases = f.Phases
	v.Tasks = tasks
	v.Summary = graph.Summarize(tasks)
	return v, nil
}

func (s *Server) loadView(ctx context.Context) (projectView, error) {
	v, err := s.loadTasks(ctx)
	if err != nil {
		return v, err
	}
	tasks := v.Tasks
	rows, err := project.Runtime(ctx, s.state)
	if err != nil {
		return v, fmt.Errorf("reading the tasks' PR and CI state: %w", err)
	}
	v.PRs = map[string]project.TaskRuntime{}
	for _, r := range rows {
		if r.PRURL != "" {
			v.PRs[r.ID] = r
		}
	}
	events, err := s.state.AllEvents(ctx, 0)
	if err != nil {
		return v, fmt.Errorf("reading the event log: %w", err)
	}

	v.DownstreamImpact = graph.DownstreamImpact(tasks)
	v.CriticalPath = graph.CriticalPath(tasks)
	v.HumanHours = project.HumanHoursByTask(events)
	v.LastUpdated = project.LastUpdatedByTask(events)
	v.MergedLocally = map[string]bool{}
	for _, e := range events {
		if e.EventType == "merged_locally" {
			v.MergedLocally[e.TaskID] = true
		}
	}
	v.Stalled, v.Looping, v.Waiting = agentWatchStates(tasks, events)
	v.Denied = permissionDenials(events)
	v.Small, v.Advice = s.sizes(tasks)
	v.Handovers = handovers(tasks, events)

	v.Parallelizable = map[string]bool{}
	for _, t := range graph.Parallelizable(tasks) {
		v.Parallelizable[t.ID] = true
	}
	return v, nil
}

// handoverPayload is the route that has a task now, when it is not the one
// tasks.json names.
type handoverPayload struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Cause string `json:"cause"`
	At    string `json:"at"`
	// AfterS is the seconds from the dispatch of the attempt that ended it.
	AfterS int `json:"after_s"`
}

// handovers is, by task id, the hand-over each task is on
// (project.CurrentHandover), from the log loadView has read. events come
// oldest first.
func handovers(tasks []model.Task, events []project.Event) map[string]*handoverPayload {
	// The two types it reads: a hand-over, and the edit that ends one.
	moves := map[string][]project.Event{}
	for _, e := range events {
		if e.EventType == "escalate" || e.EventType == project.EventTaskEdited {
			moves[e.TaskID] = append(moves[e.TaskID], e)
		}
	}
	out := map[string]*handoverPayload{}
	for _, t := range tasks {
		if h, ok := project.CurrentHandover(t, moves[t.ID]); ok {
			out[t.ID] = &handoverPayload{From: h.From, To: h.To, Cause: h.Cause, At: h.At, AfterS: h.AfterS}
		}
	}
	return out
}

// sizes is, by task id, which tasks run on a small route and the advice on
// each. tasks must be hydrated: a done task gets none. A router that does not
// load is skipped on purpose, so the page still opens: no task is small then,
// and only the advice that holds on any route is left.
func (s *Server) sizes(tasks []model.Task) (map[string]bool, map[string][]advicePayload) {
	rtr, _ := router.Load(s.paths.RouterYAML())
	small := map[string]bool{}
	for _, t := range tasks {
		if rtr.SmallTasks(t.Model) {
			small[t.ID] = true
		}
	}
	advice := map[string][]advicePayload{}
	for _, a := range graph.Advise(tasks, rtr.SmallTasks) {
		advice[a.TaskID] = append(advice[a.TaskID], advicePayload{Kind: a.Kind, Value: a.Value, Limit: a.Limit})
	}
	return small, advice
}

// taskPayload is one task as the SPA reads it. Field order is Python's
// `_task_to_dict`, which is also the order its `json.dumps` emits.
type taskPayload struct {
	ID            string            `json:"id"`
	Phase         int               `json:"phase"`
	Title         string            `json:"title"`
	Description   string            `json:"description"`
	Model         string            `json:"model"`
	Reason        string            `json:"reason"`
	Status        string            `json:"status"`
	Dependencies  []string          `json:"dependencies"`
	DepCount      int               `json:"dep_count"`
	EstimateHours float64           `json:"estimate_hours"`
	Files         []string          `json:"files"`
	SpecRef       string            `json:"spec_ref"`
	Comments      []json.RawMessage `json:"comments"`
	HumanHours    float64           `json:"human_hours"`
	LastUpdated   string            `json:"last_updated"`
	Downstream    int               `json:"downstream_impact"`
	OnCritical    bool              `json:"on_critical_path"`
	// The task's pull request and its CI, absent until orch opens one — so
	// a project without auto_pr reads exactly as before.
	PRURL      string `json:"pr_url,omitempty"`
	CIStatus   string `json:"ci_status,omitempty"`
	CIAttempts int    `json:"ci_attempts,omitempty"`
	// MergedLocally: the task's work was squash-merged into the base here,
	// in place of a PR (vcs.provider: local, #455).
	MergedLocally bool `json:"merged_locally,omitempty"`
	// Stalled: running, and its agent has been silent since the watch said so
	// (#533).
	Stalled bool `json:"stalled,omitempty"`
	// Looping: running, and its agent keeps making the same call.
	Looping bool `json:"looping,omitempty"`
	// Question is what the task's agent asked the operator with orch_ask,
	// while the task is blocked on it.
	Question *project.Question `json:"question,omitempty"`
	// PermissionDenials are the tool calls the CLI refused the task's latest
	// attempt without asking (the outcome event's permission_denials), absent
	// when it refused none. The run only logged them before.
	PermissionDenials *deniedPayload `json:"permission_denials,omitempty"`
	// Parallelizable is only present on the single-task endpoint, which is
	// where Python adds it.
	Parallelizable *bool `json:"parallelizable,omitempty"`
	// MaxAttempts is the retry policy's cap (retry.max_attempts), the M of
	// the task page's "attempt N of M"; single-task endpoint only.
	MaxAttempts *int `json:"max_attempts,omitempty"`
	// TaskSize is "small" when the task's route takes small tasks only, and
	// Advice what is worth a look before a run; both absent otherwise.
	TaskSize string          `json:"task_size,omitempty"`
	Advice   []advicePayload `json:"advice,omitempty"`
	// Handover is absent for a task on the route Model names.
	Handover *handoverPayload `json:"handover,omitempty"`
}

// advicePayload is one graph.Advice of the task it sits in.
type advicePayload struct {
	Kind  string  `json:"kind"`
	Value float64 `json:"value"`
	Limit float64 `json:"limit"`
}

func (v projectView) task(t model.Task) taskPayload {
	p := taskPayload{
		ID:            t.ID,
		Phase:         t.Phase,
		Title:         t.Title,
		Description:   t.Description,
		Model:         t.Model,
		Reason:        t.Reason,
		Status:        string(t.Status),
		Dependencies:  nonNilStrings(t.Dependencies),
		DepCount:      len(t.Dependencies),
		EstimateHours: t.EstimateHours,
		Files:         nonNilStrings(t.Files),
		SpecRef:       t.SpecRef,
		Comments:      rawComments(t),
		HumanHours:    v.HumanHours[t.ID],
		LastUpdated:   v.LastUpdated[t.ID],
		Downstream:    v.DownstreamImpact[t.ID],
		OnCritical:    v.CriticalPath[t.ID],
		PRURL:         v.PRs[t.ID].PRURL,
		CIStatus:      v.PRs[t.ID].CIStatus,
		CIAttempts:    v.PRs[t.ID].CIAttempts,
		MergedLocally: v.MergedLocally[t.ID],
		Stalled:       v.Stalled[t.ID],
		Looping:       v.Looping[t.ID],
	}
	p.PermissionDenials = v.Denied[t.ID]
	if v.Small[t.ID] {
		p.TaskSize = model.TaskSizeSmall
	}
	p.Advice = v.Advice[t.ID]
	p.Handover = v.Handovers[t.ID]
	if q, ok := project.OpenQuestion(t.Status, t.Comments); ok {
		p.Question = &q
	}
	return p
}

// summaryPayload is the header bar. Both floats are rounded to one decimal,
// like `ProjectSummary.as_dict`.
type summaryPayload struct {
	Total              int     `json:"total"`
	Done               int     `json:"done"`
	InProgress         int     `json:"in_progress"`
	Blocked            int     `json:"blocked"`
	Backlog            int     `json:"backlog"`
	PercentDone        float64 `json:"percent_done"`
	EstimateHoursTotal float64 `json:"estimate_hours_total"`
}

func toSummaryPayload(s graph.Summary) summaryPayload {
	return summaryPayload{
		Total:              s.Total,
		Done:               s.Done,
		InProgress:         s.InProgress,
		Blocked:            s.Blocked,
		Backlog:            s.Backlog,
		PercentDone:        round1(s.PercentDone),
		EstimateHoursTotal: round1(s.EstimateHoursTotal),
	}
}

// round1 is Python's `round(x, 1)`.
func round1(v float64) float64 { return roundDecimals(v, 1) }

// roundDecimals is Python's `round(x, n)` — correctly rounded, half to even,
// on the exact binary value.
//
// Not `math.Round(x*10^n)/10^n`: that rounds half AWAY from zero, and rounds
// an already-scaled value, so it disagrees with CPython twice over. Formatting
// to n decimals and reading back is what CPython's round actually does.
func roundDecimals(v float64, n int) float64 {
	f, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', n, 64), 64)
	if err != nil {
		return v
	}
	return f
}

// nonNilStrings turns a nil slice into an empty one so the JSON says `[]`
// rather than `null`. Python's lists are never nil and the SPA maps over
// these without checking.
func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// rawComments passes each comment through as the JSON it already is.
// orchestrator/models.py types them `list[dict]` with no fixed shape, so
// understanding them here would only be a way to lose fields.
func rawComments(t model.Task) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(t.Comments))
	out = append(out, t.Comments...)
	return out
}

// filterTasks applies the query-parameter filters in memory, in Python's
// order. Ported from `_apply_filters`, minus the four parameters no endpoint
// in this phase passes (has_comments, has_spec, blocked_since_days and the
// multi-phase form) — they arrive with the endpoint that needs them rather
// than as dead parameters nothing can reach.
type taskFilters struct {
	Phase          *int
	Status         string
	Model          string
	Q              string
	Parallelizable bool
}

func (v projectView) filter(f taskFilters) []model.Task {
	out := make([]model.Task, 0, len(v.Tasks))
	for _, t := range v.Tasks {
		if f.Phase != nil && t.Phase != *f.Phase {
			continue
		}
		if f.Status != "" && string(t.Status) != f.Status {
			continue
		}
		if f.Model != "" && t.Model != f.Model {
			continue
		}
		if f.Q != "" && !matchesQuery(t, f.Q) {
			continue
		}
		if f.Parallelizable && !v.Parallelizable[t.ID] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// matchesQuery is Python's case-insensitive substring over id, title and
// description. Note what it does NOT search: the model, the spec ref, the
// files. Widening it here would make the Go dashboard answer a search the
// Python one does not.
func matchesQuery(t model.Task, q string) bool {
	q = strings.ToLower(q)
	return strings.Contains(strings.ToLower(t.ID), q) ||
		strings.Contains(strings.ToLower(t.Title), q) ||
		strings.Contains(strings.ToLower(t.Description), q)
}

// graphPayload is the DAG as the Graph page draws it.
type graphPayload struct {
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

type graphNode struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Phase  int    `json:"phase"`
	OnPath bool   `json:"on_critical_path"`
	// Model is the task's route ("claude/sonnet"), which the node card shows.
	Model string `json:"model"`
}

type graphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

func (v projectView) graph() graphPayload {
	out := graphPayload{
		Nodes: make([]graphNode, 0, len(v.Tasks)),
		Edges: []graphEdge{},
	}
	for _, t := range v.Tasks {
		label := t.Title
		if label == "" {
			label = t.ID
		}
		out.Nodes = append(out.Nodes, graphNode{
			ID: t.ID, Label: label, Status: string(t.Status),
			Phase: t.Phase, OnPath: v.CriticalPath[t.ID], Model: t.Model,
		})
		for _, dep := range t.Dependencies {
			// Direction is dep → task: the edge points at what waits.
			out.Edges = append(out.Edges, graphEdge{Source: dep, Target: t.ID})
		}
	}
	return out
}

// waitingPayload is an agent silent but working (#524), as the watch's
// agent_waiting event recorded it: what it is doing in one word, the figures,
// and the evidence as one English line for whatever does not translate it.
type waitingPayload struct {
	// Activity is download | write | read | compute | edit.
	Activity   string `json:"activity"`
	FilesBytes int    `json:"files_bytes"`
	ReadBytes  int    `json:"read_bytes"`
	CPUS       int    `json:"cpu_s"`
	WindowS    int    `json:"window_s"`
	Evidence   string `json:"evidence"`
	Since      string `json:"since"`
}

// agentWatchStates is the running tasks whose last event is agent_stalled,
// those whose last is a loop (project.IsLoop) and those whose last is
// agent_waiting. The watch records agent_resumed when the log grows again or
// the loop ends, and any other event (a retry, a stop, a finish) moves the task
// on, so the last event is the answer.
// events come in timeline order.
func agentWatchStates(tasks []model.Task, events []project.Event) (stalled, looping map[string]bool, waiting map[string]*waitingPayload) {
	last := map[string]project.Event{}
	for _, e := range events {
		last[e.TaskID] = e
	}
	stalled, looping, waiting = map[string]bool{}, map[string]bool{}, map[string]*waitingPayload{}
	for _, t := range tasks {
		if t.Status != model.StatusInProgress {
			continue
		}
		switch e := last[t.ID]; {
		case e.EventType == "agent_stalled":
			stalled[t.ID] = true
		case project.IsLoop(e):
			looping[t.ID] = true
		case e.EventType == "agent_waiting":
			w := &waitingPayload{Activity: extraString(e.Extra, "activity"), Evidence: extraString(e.Extra, "reason"), Since: e.TS}
			w.FilesBytes, _ = extraInt(e.Extra, "files_bytes")
			w.ReadBytes, _ = extraInt(e.Extra, "read_bytes")
			w.CPUS, _ = extraInt(e.Extra, "cpu_s")
			w.WindowS, _ = extraInt(e.Extra, "window_s")
			waiting[t.ID] = w
		}
	}
	return stalled, looping, waiting
}

// clientView is whether r is a client's session: the stakeholder profile,
// `both` under /stakeholder/, or the portal.
func (s *Server) clientView(r *http.Request) bool {
	return s.cfg.stakeholderContext(r.URL.Path) || r.Context().Value(portalViewKey{}) != nil
}

// withoutQuestion keeps an agent's question to the operator (orch_ask): a
// client's session gets neither the question nor its comment.
func withoutQuestion(p taskPayload, client bool) taskPayload {
	if !client {
		return p
	}
	p.Question = nil
	p.Comments = project.WithoutQuestions(p.Comments)
	// The refused calls are command lines from the operator's machine, not
	// the client's business either.
	p.PermissionDenials = nil
	// The size, the advice and who took over are about the operator's plan.
	p.TaskSize, p.Advice, p.Handover = "", nil, nil
	return p
}

// deniedPayload is what the CLI refused a task's latest attempt: the
// backend, each call as the provider read it (a Bash call with its command,
// `Bash(cd x && cat y)`; any other tool by name), and when it was recorded.
type deniedPayload struct {
	Backend string   `json:"backend"`
	Calls   []string `json:"calls"`
	At      string   `json:"at"`
}

// attemptEvents open (dispatch) or close an attempt; an outcome carries the
// calls the CLI refused in extra.permission_denials (engine/record.go).
var attemptEvents = map[string]bool{"dispatch": true, "success": true, "fail": true, "timeout": true, "operator_stop": true}

// permissionDenials is, per task, the refused calls of its latest attempt:
// read off the last of its attempt events, so a new dispatch, or an outcome
// with nothing refused, clears what an earlier attempt was refused.
func permissionDenials(events []project.Event) map[string]*deniedPayload {
	last := map[string]project.Event{}
	for _, e := range events {
		if attemptEvents[e.EventType] {
			last[e.TaskID] = e
		}
	}
	out := map[string]*deniedPayload{}
	for id, e := range last {
		var calls []string
		switch v := e.Extra["permission_denials"].(type) {
		case []string:
			calls = v
		case []any:
			for _, c := range v {
				if s, ok := c.(string); ok && s != "" {
					calls = append(calls, s)
				}
			}
		}
		if len(calls) > 0 {
			out[id] = &deniedPayload{Backend: e.Backend, Calls: calls, At: e.TS}
		}
	}
	return out
}
