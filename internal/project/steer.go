package project

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// RunLockFile is the file under a project's state directory that one `orch
// run` holds while it runs (engine.AcquireRunLock, #344).
const RunLockFile = "run.lock"

// OperatorAuthor is the author of everything the operator writes through
// Steer.
const OperatorAuthor = "operator"

// HeldReason is the note on a task the operator stopped and held.
const HeldReason = "held by the operator"

// EventOperatorStop is the event a stop request is written as, and the event
// the run that acted on it writes back (with `stopped` in its extra).
const EventOperatorStop = "operator_stop"

// Steer is how the operator steers a task (#356): a note for its agent, or a
// stop. The CLI, the MCP server and the dashboard all go through it, so every
// source writes the same request and only `orch run` touches processes.
type Steer struct {
	Backend  state.Backend
	StateDir string
	// Source names who asked, in the request's extra: cli, mcp, dashboard.
	Source string
	// Via, when set, names who asked on a decision's note instead of Source:
	// the desktop app, which asks through the dashboard.
	Via string
	// VCS is vcs.provider and vcs.host: which merge Accept makes.
	VCS vcs.Config
	// Provider, when set, is used instead of the one VCS names (tests).
	Provider vcs.Provider
	// Root, BaseBranch and TasksJSON are what Accept lands a task with in
	// local mode: the project's repository, dispatch.base_branch ("" is
	// main), and where the squash message's title and spec come from.
	Root, BaseBranch, TasksJSON string
	// Guard is config.yaml's guard section: what Accept refuses to merge in
	// local mode, as `orch task salvage --accept` does, and what it will not
	// tell the operator to push.
	Guard config.Guard
	// Sandboxed is dispatch.sandbox: git in a task's worktree runs as
	// worktree.Confine says.
	Sandboxed bool
}

// worktrees is the manager of the tasks' worktrees of s.Root.
func (s Steer) worktrees() *worktree.Manager {
	m := worktree.NewManager(s.Root, false)
	m.Sandboxed = s.Sandboxed
	return m
}

// Providers are the backends orch has an adapter for, the names
// SetProvider accepts.
var Providers = model.Backends

// SetProvider turns dispatching to backend off (with the operator's reason)
// or back on for this project: `orch run` leaves the tasks routed to a
// disabled backend waiting, as it does for a capped budget. The one function
// behind `orch provider disable|enable` and the dashboard's switch.
func (s Steer) SetProvider(ctx context.Context, backend string, disabled bool, reason string) error {
	if !slices.Contains(Providers, model.Backend(backend)) {
		return fmt.Errorf("unknown provider %q: one of %v", backend, Providers)
	}
	if !disabled {
		reason = ""
	}
	return s.Backend.SetProviderState(ctx, backend, disabled, strings.TrimSpace(reason), time.Now())
}

// Note records a note for the task's agent. It reaches the prompt of the
// task's next attempt, not the one running now.
func (s Steer) Note(ctx context.Context, taskID, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("the note is empty")
	}
	return s.addNote(ctx, taskID, state.Note{Author: OperatorAuthor, Body: body, Kind: state.NoteKindOperator})
}

// The limits of a record of allowed rules.
const (
	maxAllowedRules = 50
	maxAllowedRule  = 200
)

// Allowed records the permission rules a person has just added for the task's
// agents. It writes the record only: the rules themselves are already in the
// project's settings, and nothing moves.
func (s Steer) Allowed(ctx context.Context, taskID string, rules []string) error {
	if len(rules) == 0 || len(rules) > maxAllowedRules {
		return fmt.Errorf("record 1 to %d rules, not %d", maxAllowedRules, len(rules))
	}
	for _, r := range rules {
		if strings.TrimSpace(r) == "" || utf8.RuneCountInString(r) > maxAllowedRule || strings.ContainsFunc(r, unicode.IsControl) {
			return errors.New("that is not a permission rule")
		}
	}
	body := strings.Join(rules, "\n")
	if what := guard.Secret(body); what != "" {
		return fmt.Errorf("a rule holds %s: it was not recorded", what)
	}
	return s.addNote(ctx, taskID, state.Note{Author: OperatorAuthor, Kind: state.NoteKindAllowed, Body: body, Decision: "allowed", Via: s.via()})
}

func (s Steer) via() string {
	if s.Via != "" {
		return s.Via
	}
	return s.Source
}

// addNote writes a note, on a task that has no runtime row yet too.
func (s Steer) addNote(ctx context.Context, taskID string, note state.Note) error {
	err := s.Backend.AddNote(ctx, taskID, note)
	if errors.Is(err, state.ErrTaskNotFound) && s.TasksJSON != "" {
		// A task that has never run has no runtime row yet: seed the
		// database from tasks.json (idempotent, as `orch run` does at
		// start, and as orch_set_status does for the same miss) and retry.
		// A task tasks.json does not have either stays not found.
		tf, loadErr := Definitions(s.TasksJSON)
		if loadErr != nil {
			return fmt.Errorf("read %s while looking up %q: %w", s.TasksJSON, taskID, loadErr)
		}
		if !slices.ContainsFunc(tf.Tasks, func(t model.Task) bool { return t.ID == taskID }) {
			return err
		}
		if bootErr := s.Backend.Bootstrap(ctx, tf.Tasks); bootErr != nil {
			return fmt.Errorf("seed the project from %s: %w", s.TasksJSON, bootErr)
		}
		err = s.Backend.AddNote(ctx, taskID, note)
	}
	return err
}

// StopResult is what Stop did.
type StopResult struct {
	TaskID string `json:"task_id"`
	// Requested is true when a running `orch run` was asked to stop the
	// task; it acts on its next tick. RequestID is the event row after which
	// its answer lands (see WaitStopped).
	Requested bool  `json:"requested"`
	RequestID int64 `json:"-"`
	Hold      bool  `json:"hold"`
	// From and To are the plain status change made when no run is running;
	// equal when there was nothing to change.
	From    model.Status `json:"from,omitempty"`
	To      model.Status `json:"to,omitempty"`
	Message string       `json:"message"`
}

// Stop ends the task's running attempt. hold keeps it from being dispatched
// again (blocked, HeldReason; Unblock is `orch task set --status todo`);
// without it the task is dispatched again, with note — when there is one —
// in its prompt.
//
// With an `orch run` running it writes a request that run acts on. With none,
// nothing is running, so it is a plain status change, and says so.
func (s Steer) Stop(ctx context.Context, taskID string, hold bool, note string) (StopResult, error) {
	return s.stop(ctx, taskID, hold, note, "", "")
}

// stop is Stop with the decision to record, and the words to record it with;
// "" for either reads them off the stop itself.
func (s Steer) stop(ctx context.Context, taskID string, hold bool, note, decision, said string) (StopResult, error) {
	stopped := "stopped"
	if hold {
		stopped = "held"
	}
	decision = cmp.Or(decision, stopped)
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return StopResult{}, fmt.Errorf("reading %s: %w", taskID, err)
	}
	if strings.TrimSpace(note) != "" {
		if err := s.Note(ctx, taskID, note); err != nil {
			return StopResult{}, fmt.Errorf("adding the note to %s: %w", taskID, err)
		}
	}
	res := StopResult{TaskID: taskID, Hold: hold, From: t.Status, To: t.Status}

	live, err := s.runLive(ctx, taskID)
	if err != nil {
		return StopResult{}, err
	}
	if live {
		after, err := s.Backend.LatestEventID(ctx)
		if err != nil {
			return StopResult{}, fmt.Errorf("reading the event log: %w", err)
		}
		// No run id: the request comes from outside any run. That also
		// keeps the event dedup hash of the run's answer — written in the
		// same second, for the same task and type, under the run's id —
		// apart from this row's.
		if err := s.Backend.AppendEvent(ctx, "", state.Event{
			EventType: EventOperatorStop,
			TaskID:    taskID,
			TS:        state.FormatTS(time.Now()),
			// pid is the requester's, so two requests in one second both
			// land.
			Extra: map[string]any{"hold": hold, "requested_by": s.Source, "pid": os.Getpid()},
		}); err != nil {
			return StopResult{}, fmt.Errorf("writing the stop request for %s: %w", taskID, err)
		}
		res.Requested, res.RequestID = true, after
		then := "dispatches it again"
		if hold {
			then = "holds it (blocked, \"" + HeldReason + "\")"
		}
		res.Message = fmt.Sprintf("stop requested: the running orch run ends %s's attempt and %s", taskID, then)
		// The run's own note of the stop says nothing of who decided it. The
		// request is written either way, so a record that fails only says so.
		// Without a hold, a task that is not running is answered not_running:
		// nothing was decided about it. t is the database's row.
		if hold || t.Status == model.StatusInProgress {
			record := state.Note{Author: OperatorAuthor, Kind: state.NoteKindDecision,
				Body: cmp.Or(strings.TrimSpace(said), strings.TrimSpace(note), decision), Decision: decision, Via: s.via()}
			if err := s.addNote(ctx, taskID, record); err != nil {
				res.Message += fmt.Sprintf(" (the task does not say who asked: %v)", err)
			}
		}
		return res, nil
	}

	switch {
	case hold:
		res.To = model.StatusBlocked
	case t.Status == model.StatusInProgress:
		res.To = model.StatusTodo
	default:
		res.Message = fmt.Sprintf("no orch run is running and %s is %s: nothing to stop", taskID, t.Status)
		return res, nil
	}
	body := HeldReason
	if !hold {
		body = "stopped by the operator"
	}
	if err := s.Backend.Transition(ctx, taskID, res.To, state.Note{Author: OperatorAuthor, Body: body, Decision: decision, Via: s.via()}); err != nil {
		return StopResult{}, fmt.Errorf("moving %s to %s: %w", taskID, res.To, err)
	}
	res.Message = fmt.Sprintf("no orch run is running: %s %s -> %s", taskID, res.From, res.To)
	return res, nil
}

// ErrRunOwnsTask is a move only `orch run` makes: starting a task, or
// finishing one that is running. 409 on the dashboard.
var ErrRunOwnsTask = errors.New("only orch run starts or finishes a running task")

// Move puts a task in another column of the board (v0.22): the dashboard's
// drag and its status picker. Blocking needs a reason, which becomes the
// task's note. A running task is not moved behind its run's back: to todo or
// blocked it is a Stop (redirect or hold), and nothing moves a task into
// in-progress or a running one to done but `orch run`.
func (s Steer) Move(ctx context.Context, taskID string, to model.Status, note string) (StopResult, error) {
	return s.move(ctx, taskID, to, note, "", "")
}

// move is Move with the decision to record and, for a running task, the words
// to record it with; "" reads either off the move itself.
func (s Steer) move(ctx context.Context, taskID string, to model.Status, note, decision, said string) (StopResult, error) {
	note = strings.TrimSpace(note)
	if to == model.StatusBlocked && note == "" {
		return StopResult{}, errors.New("blocking a task needs a reason")
	}
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return StopResult{}, fmt.Errorf("reading %s: %w", taskID, err)
	}
	if to == model.StatusInProgress && t.Status != to {
		return StopResult{}, fmt.Errorf("%s: %w", taskID, ErrRunOwnsTask)
	}
	if t.Status == model.StatusInProgress && to != model.StatusInProgress {
		if to != model.StatusTodo && to != model.StatusBlocked {
			return StopResult{}, fmt.Errorf("%s is running: %w; stop it first", taskID, ErrRunOwnsTask)
		}
		return s.stop(ctx, taskID, to == model.StatusBlocked, note, decision, said)
	}
	// Blocking finished work (the Changes tab's Block, #454): done only
	// reopens to todo, so it goes through there.
	if t.Status == model.StatusDone && to == model.StatusBlocked {
		if err := s.Backend.Transition(ctx, taskID, model.StatusTodo, state.Note{Author: OperatorAuthor, Body: "reopened to block it"}); err != nil {
			return StopResult{}, fmt.Errorf("reopening %s: %w", taskID, err)
		}
	}
	if decision == "" {
		decision = string(to)
		if to == model.StatusTodo && t.Status == model.StatusBlocked {
			decision = "unblocked"
		}
	}
	if err := s.Backend.Transition(ctx, taskID, to, state.Note{Author: OperatorAuthor, Body: note, Decision: decision, Via: s.via()}); err != nil {
		return StopResult{}, fmt.Errorf("moving %s to %s: %w", taskID, to, err)
	}
	return StopResult{TaskID: taskID, From: t.Status, To: to,
		Message: fmt.Sprintf("%s %s -> %s", taskID, t.Status, to)}, nil
}

// WaitStopped waits up to timeout for the run's answer to a request Stop
// made, and returns it. ok is false when the run has not answered in time.
func (s Steer) WaitStopped(ctx context.Context, res StopResult, timeout time.Duration) (state.Event, bool, error) {
	deadline := time.Now().Add(timeout)
	for after := res.RequestID; ; {
		events, err := s.Backend.EventsSince(ctx, after, 200)
		if err != nil {
			return state.Event{}, false, fmt.Errorf("reading the run's answer: %w", err)
		}
		for _, e := range events {
			after = e.ID
			if e.EventType == EventOperatorStop && e.TaskID == res.TaskID && e.Extra["stopped"] != nil {
				return e, true, nil
			}
		}
		if time.Now().After(deadline) {
			return state.Event{}, false, nil
		}
		select {
		case <-ctx.Done():
			return state.Event{}, false, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// runLive reports whether an `orch run` may be acting on this project: one
// holds the run lock, or (with --task-locks, which takes none) the task has a
// dispatch whose process is alive. An unreadable dispatch table is an error:
// guessing "no run" would change the status behind a run's back.
func (s Steer) runLive(ctx context.Context, taskID string) (bool, error) {
	if RunLockHeld(s.StateDir) {
		return true, nil
	}
	rows, err := s.Backend.InFlightDispatches(ctx)
	if err != nil {
		return false, fmt.Errorf("reading the running dispatches: %w", err)
	}
	for _, d := range rows {
		if d.TaskID == taskID && DispatchAlive(d) {
			return true, nil
		}
	}
	return false, nil
}

// RunLockHeld reports whether an `orch run` holds the project's run lock
// right now. The kernel drops the flock when the run dies however it dies,
// so this is the run's liveness, which a run row saying "live" is not.
func RunLockHeld(stateDir string) bool {
	f, err := os.Open(filepath.Join(stateDir, RunLockFile)) // #nosec G304 -- the project's own state dir
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	// A shared, non-blocking flock fails only while a run holds its
	// exclusive one.
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) // #nosec G115 -- a file descriptor fits in an int
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true
	}
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) // #nosec G115 -- as above
	}
	return false
}

// PIDAlive reports whether a process with this pid exists. 0 and below,
// what a dispatch row holds before its pid is known, are never alive.
func PIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
