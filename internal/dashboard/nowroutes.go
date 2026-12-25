package dashboard

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
)

// /api/now is the operator's first screen: what is running this minute, what
// needs a person, and how the project is pacing. Every figure on it is one the
// dashboard already serves somewhere else — the pace is /api/sprint's, the
// budget waits are /api/budget/summary's — gathered into one read so the page
// that answers "is anything wrong right now" does not need five.
//
// This route only reads (CHECKLIST rule 13: the dashboard never drives the
// engine): the attention list names what to do and the page shows the
// command, it does not do it. The package's writes — task edits, steering,
// review, config, budgets, knowledge, findings, the tunnel — are separate
// routes for the local operator, through the functions the CLI uses.

func (s *Server) nowRoutes() []route {
	return []route{
		{pattern: "GET /api/now", name: "api_now", handler: s.handleNow},
	}
}

type nowPayload struct {
	// Project is tasks.json's meta.project.
	Project string `json:"project"`
	// Run is the most recent run, live or ended; null when the project has
	// never run.
	Run     *nowRun        `json:"run"`
	Working []nowDispatch  `json:"working"`
	Slots   nowSlots       `json:"slots"`
	Summary summaryPayload `json:"summary"`
	Pace    sprintPayload  `json:"pace"`
	// Attention is the blocked tasks with their reason, /api/sprint's blockers.
	Attention        []blockerRow     `json:"attention"`
	WaitingForBudget []budget.Waiting `json:"waiting_for_budget"`
	// NeedsAttention is what needs a person, the most urgent first
	// (project.Attention). Absent when it could not be read.
	NeedsAttention *project.NeedsAttention `json:"needs_attention,omitempty"`
}

// nowRun is a run on the wire, here and in a portfolio row.
type nowRun struct {
	RunID     string `json:"run_id"`
	StartedAt string `json:"started_at"`
	UpdatedAt string `json:"updated_at"`
	Mode      string `json:"mode"`
	// Status is live or ended. A run row says live until the next run rewrites
	// it, so this is project.ReadRun's judgement: a run that crashed reads
	// ended (#533).
	Status string `json:"status"`
	// How the run ended, each absent when nothing says it, and all three while
	// Status is live. EndReason is finished, stopped, stuck, failed or died.
	EndReason string `json:"end_reason,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	EndDetail string `json:"end_detail,omitempty"`
	// SpentUSD is what the run cost so far (runSpend), in /api/now only; absent
	// when it could not be read.
	SpentUSD *float64 `json:"spent_usd,omitempty"`
}

// nowDispatch is one agent at work: the dispatch row joined with its task.
type nowDispatch struct {
	TaskID   string `json:"task_id"`
	Title    string `json:"title"`
	Phase    int    `json:"phase"`
	Provider string `json:"provider"`
	// Model is the task's route in tasks.json; the dispatch row keeps only the
	// backend.
	Model   string `json:"model"`
	Attempt int    `json:"attempt"`
	// MaxAttempts is config.yaml's retry.max_attempts; 0 when unset.
	MaxAttempts int    `json:"max_attempts"`
	StartedAt   string `json:"started_at"`
	// Stalled: the watch saw the agent's log go silent and it has not
	// written since (#533). The page counts it as needing attention.
	Stalled bool `json:"stalled"`
	// Looping: the watch saw the agent make the same call over and over, and
	// nothing has happened since.
	Looping bool `json:"looping"`
	// Waiting: the agent is silent but its processes or files show work, and
	// what (#524). Absent otherwise. Not attention: it is working.
	Waiting *waitingPayload `json:"waiting,omitempty"`
}

// nowSlots is in-flight dispatches against concurrency.global_max as `orch
// run` resolves it (defaults included); Max is 0 only when config.yaml does
// not load.
type nowSlots struct {
	Used int `json:"used"`
	Max  int `json:"max"`
}

func (s *Server) handleNow(w http.ResponseWriter, r *http.Request) {
	if s.state == nil {
		s.failRead(w, "now", errNoBackend)
		return
	}
	ctx := r.Context()
	view, err := s.loadView(ctx)
	if err != nil {
		s.failRead(w, "now", err)
		return
	}

	out := nowPayload{
		Project:          view.ProjectName,
		Working:          []nowDispatch{},
		Summary:          toSummaryPayload(view.Summary),
		WaitingForBudget: []budget.Waiting{},
	}

	run, err := project.ReadRun(ctx, s.state, s.paths.StateDir())
	if err != nil {
		s.failRead(w, "now", err)
		return
	}
	if out.Run = runOnTheWire(run); run != nil {
		out.Run.SpentUSD = s.runSpend(ctx, *run)
	}

	dispatches, err := s.state.InFlightDispatches(ctx)
	if err != nil {
		s.failRead(w, "now", err)
		return
	}
	// A config.yaml that does not load leaves the caps at 0 ("not set"): they
	// are denominators on a status page, and orch run names the broken file.
	var limits config.Config
	if loaded, lErr := config.Load(s.paths.ConfigYAML, s.paths.Root); lErr == nil {
		limits = loaded.Config
	}
	byID := make(map[string]model.Task, len(view.Tasks))
	for _, t := range view.Tasks {
		byID[t.ID] = t
	}
	for _, d := range dispatches {
		t, ok := byID[d.TaskID]
		if !ok {
			t = model.Task{ID: d.TaskID}
		}
		out.Working = append(out.Working, nowDispatch{
			TaskID: d.TaskID, Title: titleOr(t), Phase: t.Phase,
			Provider: d.Backend, Model: t.Model,
			Attempt: d.Attempt, MaxAttempts: limits.Retry.MaxAttempts,
			StartedAt: d.StartedAt, Stalled: view.Stalled[d.TaskID], Looping: view.Looping[d.TaskID],
			Waiting: view.Waiting[d.TaskID],
		})
	}
	out.Slots = nowSlots{Used: len(dispatches), Max: limits.Concurrency.GlobalMax}

	done7d, err := s.state.CountDoneLastNDays(ctx, velocityWindowDays)
	if err != nil {
		s.failRead(w, "now", err)
		return
	}
	last := s.readNewestEvents(ctx, view.Tasks)
	if last.err != nil {
		s.failRead(w, "now", last.err)
		return
	}
	now := time.Now()
	out.Pace = sprintHealth(view.Tasks, done7d, last.events, now)
	out.Attention = out.Pace.Blockers
	out.NeedsAttention = s.needsAttention(ctx, view.Tasks, run, last, now)

	if out.WaitingForBudget, err = s.waitingForBudget(r); err != nil {
		s.failRead(w, "now", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// The statuses of a run on the wire.
const (
	runStatusLive  = "live"
	runStatusEnded = "ended"
)

// runOnTheWire is run as a client reads it, nil for a project that never ran.
// It is live while an agent of another run works: with --task-locks the newest
// run may end first.
func runOnTheWire(run *project.RunInfo) *nowRun {
	if run == nil {
		return nil
	}
	out := &nowRun{RunID: run.RunID, StartedAt: run.StartedAt, UpdatedAt: run.UpdatedAt, Mode: run.Mode, Status: runStatusLive}
	if run.State == project.RunLive || run.OthersLive {
		return out
	}
	out.Status, out.EndedAt, out.EndDetail = runStatusEnded, run.EndedAt, run.Detail
	if run.State != project.RunEnded {
		out.EndReason = run.State
	}
	return out
}

// runSpend is what run cost: the spend rows dated from its start to its end,
// or to now while it is live. They include what no event says, the cost of a
// failed attempt and of a local review. nil when it cannot be read, or when
// nothing says since or until when.
//
// The end is the run receipt's (internal/receipt), so the two give one cost
// (TestNowAndTheReceiptGiveARunOneCost): when a finished run finished, and any
// other run's last event, which may be an agent it did not wait for. The limit
// is the receipt's too: a spend row carries no run id, so runs that overlap
// with --task-locks share their rows.
func (s *Server) runSpend(ctx context.Context, run project.RunInfo) *float64 {
	unavailable := func(err error) *float64 {
		s.log.Error("dashboard: what the run spent is unavailable", "project", s.paths.ID, "err", err)
		return nil
	}
	start, ok := project.ParseTS(run.StartedAt)
	if !ok {
		return nil
	}
	live := run.State == project.RunLive
	var end time.Time
	if !live {
		endedAt := run.EndedAt
		if run.State != project.RunFinished {
			last, err := s.state.RunEnd(ctx, run.RunID)
			if err != nil {
				return unavailable(err)
			}
			endedAt = last.LastTS
		}
		if end, ok = project.ParseTS(endedAt); !ok {
			return nil
		}
	}
	spends, err := s.state.AllSpend(ctx, start)
	if err != nil {
		return unavailable(err)
	}
	if !live {
		spends = slices.DeleteFunc(spends, func(row project.Spend) bool {
			at, _ := project.ParseTS(row.TS) // AllSpend gives only dated rows
			return at.After(end)
		})
	}
	total := totalCost(spends, s.pricing())
	return &total
}

// newestEvents is the newest event of each task that is not done, or why it
// could not be read. As a project.AttentionReader it gives that answer again,
// so a page that needs it for more than the attention asks for it once.
type newestEvents struct {
	project.StatusReader
	events map[string]project.Event
	err    error
}

func (n newestEvents) LastEventByTask(context.Context, []string) (map[string]project.Event, error) {
	return n.events, n.err
}

func (s *Server) readNewestEvents(ctx context.Context, tasks []model.Task) newestEvents {
	open := []string{} // not nil, which would ask for every task's
	for _, t := range tasks {
		if t.Status != model.StatusDone {
			open = append(open, t.ID)
		}
	}
	events, err := s.state.LastEventByTask(ctx, open)
	return newestEvents{StatusReader: s.state, events: events, err: err}
}

// needsAttention is what needs a person, as it goes on the wire. nil when it
// cannot be read: the key is then left out, as an older server does, because
// an empty list says that nothing needs anyone.
func (s *Server) needsAttention(ctx context.Context, tasks []model.Task, run *project.RunInfo, last newestEvents, now time.Time) *project.NeedsAttention {
	items, err := project.ReadAttention(ctx, last, tasks, run, now)
	if err != nil {
		s.log.Error("dashboard: what needs attention is unavailable", "project", s.paths.ID, "err", err)
		return nil
	}
	list := project.CapAttention(items)
	return &list
}
