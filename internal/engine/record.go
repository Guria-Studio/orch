package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// Event types the dispatch path writes. They are Python's spellings, from
// EVENT_TYPES in orchestrator/state/file_backend.py, and this block is the one
// place the engine names them — a single mapping point, so a future rename is
// one edit and one test.
//
// `success` and `fail`, NOT `exit_ok`/`exit_err`: those two came from the
// superseded FR-STATE-7 list in the plan and no version of orch has ever
// emitted them (#122 aligned the Go set; see bug 9 and bug 11 in
// docs/history/brainstorm/go-migration-notes.md).
const (
	EventDispatch = "dispatch"
	EventSuccess  = "success"
	EventFail     = "fail"
	EventTimeout  = "timeout"
	EventIDSpoof  = "id_spoof_detected"
	EventRetry    = "retry"
	EventEscalate = "escalate"
	// causeAttempt is the cause of the third-attempt escalation.
	causeAttempt = "attempt"
	EventBlock   = "block"
	// EventBudgetPause marks the run parking until a provider window resets.
	EventBudgetPause = "budget_pause"
	// EventBudgetResumed marks the end of that wait, once, with the seconds
	// it lasted. A type of its own because the log's dedup hash does not
	// cover the extra fields. Go only.
	EventBudgetResumed = "budget_resumed"
	// EventBudgetSkip marks a ready task deferred because its provider is
	// over the budget window. Written when the task starts waiting, with the
	// provider and reset estimate, so status and the dashboard can show it.
	EventBudgetSkip = "budget_skip"
	// EventProviderSkip marks a ready task deferred because the operator
	// turned its provider off (`orch provider disable`).
	EventProviderSkip = "provider_skip"
	// EventReconciled marks a dispatch row whose process was gone.
	EventReconciled = "reconciled"
	// EventPRCreated marks a pull request opened for a finished task.
	EventPRCreated = "pr_created"
	// EventMergedLocally marks a finished task squash-merged into the base
	// here, with nothing pushed (vcs.provider: local, #455). Go only.
	EventMergedLocally = project.EventMergedLocally

	// EventSprintDone marks the run whose queue emptied (F4.7). Run-level,
	// so its task_id is empty; the counts ride in `extra`. Go only —
	// Python declares no such type, which internal/state's
	// goOnlyEventTypes explains.
	EventSprintDone = "sprint_done"
	// EventRunEnded says how a run ended: finished, stopped, stuck or failed,
	// with one line of detail. Exactly one per run, so a run whose process is
	// gone without it died. An agent the run did not wait for, or a later
	// run's sweep, can still write under the same run id after it: read it
	// with the backend's RunEnd, not as the newest event. Go only.
	EventRunEnded = "run_ended"

	// EventRunStarted records what a run was started with when it is limited
	// (--small, --stop-after): what is left of it is not the whole project.
	// A plain run writes none. Go only.
	EventRunStarted = "run_started"

	// EventModelMismatch warns that an attempt's CLI ran another model,
	// effort or service tier than its route asked for (#580): which fields,
	// both sides, and a one-line detail. Go only.
	EventModelMismatch = "model_mismatch"

	// EventRoutePaused marks a model server that is down, rejects its key or
	// keeps failing: the routes on it wait. EventRouteResumed marks the end of
	// that wait. Both carry the task that found it. Go only.
	EventRoutePaused  = "route_paused"
	EventRouteResumed = "route_resumed"
	// EventHandoverCapped marks a task not handed to another route because the
	// run reached supervision.max_handovers. Go only.
	EventHandoverCapped = "handover_capped"

	// EventBranchSalvaged marks a push that replaced commits on origin, kept
	// on a salvage branch here. Go only.
	EventBranchSalvaged = "branch_salvaged"
)

// RecordStart writes the `dispatch` event and the in-flight row, in that
// order, before the child is known to be doing anything useful.
//
// Both go through state.Backend rather than SQL, so the single writer stays
// single (checklist rule 17).
func RecordStart(ctx context.Context, b state.Backend, runID string, d Dispatch, sp *Spawned, attempt int) error {
	if err := b.RecordDispatch(ctx, state.Dispatch{
		RunID:      runID,
		TaskID:     d.Req.TaskID,
		Backend:    string(d.Req.Route.Backend),
		PID:        sp.PID,
		SessionID:  d.Req.SessionID,
		StartedAt:  utcSecond(sp.StartedAt),
		PromptPath: d.PromptPath,
		LogPath:    d.LogPath,
		OutputPath: d.Req.OutputPath,
		Attempt:    attempt,
		ProcStart:  project.DispatchProcStart(sp.PID),
	}); err != nil {
		return fmt.Errorf("record dispatch for %s: %w", d.Req.TaskID, err)
	}

	// Python emits backend, pid, cli_model and attempt on this event; the
	// dashboard's in-flight view reads pid, and the dedup hash uses it.
	extra := map[string]any{
		"pid":       sp.PID,
		"cli_model": d.Req.Route.CLIModel,
		"attempt":   attempt,
	}
	// The effort the agent ran at, when the route set one (#388). Without
	// it the CLI's own default applies, which orch cannot know.
	if e := d.Req.Route.Effort; e != nil && *e != "" {
		extra["effort"] = *e
	}
	// Likewise the codex service tier it asked for (#416).
	if t := d.Req.Route.ServiceTier; t != nil && *t != "" {
		extra["service_tier"] = *t
	}
	// What the work is reviewed against, for a run that takes it over.
	if d.OriginID != "" {
		extra["origin_id"], extra["origin_local"] = d.OriginID, d.OriginLocal
	}
	if d.BaseCommit != "" {
		extra["base_commit"] = d.BaseCommit
	}
	if d.StartCommit != "" {
		extra["start_commit"] = d.StartCommit
	}
	if d.DepsCommit != "" {
		extra["deps_commit"] = d.DepsCommit
	}
	if err := b.AppendEvent(ctx, runID, state.Event{
		RunID:     runID,
		EventType: EventDispatch,
		TaskID:    d.Req.TaskID,
		Backend:   string(d.Req.Route.Backend),
		TS:        utcSecond(sp.StartedAt),
		Extra:     extra,
	}); err != nil {
		return fmt.Errorf("append dispatch event for %s: %w", d.Req.TaskID, err)
	}
	return nil
}

// RecordExit writes what an attempt cost and how its agent ended, as soon as
// the process is gone: the local verify that follows takes minutes, and an
// orch that died in it lost both (#1006). Not the outcome event: it says what
// became of the attempt, which nobody knows yet. RecordFinish writes the same
// two rows again, and neither is counted twice.
func RecordExit(ctx context.Context, b state.Backend, runID string, d Dispatch, o Outcome, attempt int) error {
	if err := b.RecordSpend(ctx, spendRow(d, o, attempt)); err != nil {
		return fmt.Errorf("record spend for %s: %w", d.Req.TaskID, err)
	}
	ts := utcSecond(o.StartedAt.Add(o.Duration))
	if err := b.RecordAttempt(ctx, attemptRow(runID, d, o, ts, attempt)); err != nil {
		return fmt.Errorf("record attempt for %s: %w", d.Req.TaskID, err)
	}
	return nil
}

// RecordFinish writes the spend row, the attempt and the outcome event, and
// clears the in-flight row.
//
// Spend is recorded whether or not the dispatch succeeded: a failed run has
// usually already been paid for, and NFR-OBS-2 promises exactly one spend row
// per completed dispatch — including failures — so the cost view never misses
// a silent burn.
//
// The spend row goes first. If the process dies between the two writes, the
// cost is already accounted for; the reverse order would lose real money from
// the budget guardrail's view. The attempt goes before the event, so a sweep
// that finds the in-flight row still there can write the event from it
// (recoverOutcome).
func RecordFinish(ctx context.Context, b state.Backend, runID string, d Dispatch, o Outcome, attempt int) error {
	ts := utcSecond(o.StartedAt.Add(o.Duration))

	if err := RecordExit(ctx, b, runID, d, o, attempt); err != nil {
		return err
	}

	if err := b.AppendEvent(ctx, runID, outcomeEvent(runID, d, o, ts, attempt)); err != nil {
		return fmt.Errorf("append outcome event for %s: %w", d.Req.TaskID, err)
	}

	if ev := mismatchEvent(runID, d, o, ts, attempt); ev != nil {
		if err := b.AppendEvent(ctx, runID, *ev); err != nil {
			return fmt.Errorf("append model_mismatch event for %s: %w", d.Req.TaskID, err)
		}
	}

	if err := b.ClearDispatch(ctx, runID, d.Req.TaskID); err != nil {
		return fmt.Errorf("clear dispatch for %s: %w", d.Req.TaskID, err)
	}
	return nil
}

// spendRow is a finished dispatch's cost row.
//
// A run whose CLI reported no usage at all (gemini without stream-json, a
// silent opencode) gets tokens estimated from the size of its prompt and
// output, still marked Estimated (#543): zero would price it at nothing and
// let the budget gate weigh it only as a typical dispatch.
func spendRow(d Dispatch, o Outcome, attempt int) state.Spend {
	in, out := o.Result.TokensIn, o.Result.TokensOut
	if o.Result.Estimated && in == 0 && out == 0 {
		prompt := int64(len(d.Req.PromptText))
		if fi, err := os.Stat(d.PromptPath); err == nil {
			prompt = fi.Size()
		}
		in, out = estimateTokens(prompt), estimateTokens(int64(len(o.Result.Stdout)))
	}
	return state.Spend{
		TS:                  utcSecond(o.StartedAt.Add(o.Duration)),
		TaskID:              d.Req.TaskID,
		Backend:             string(d.Req.Route.Backend),
		Model:               d.Req.Route.CLIModel,
		TokensIn:            in,
		TokensOut:           out,
		CacheReadTokens:     o.Result.CacheReadTokens,
		CacheCreationTokens: o.Result.CacheCreationTokens,
		ReasoningTokens:     o.Result.ReasoningTokens,
		Attempt:             attempt,
		CostUSD:             o.Result.CostUSD,
		DurationS:           o.Duration.Seconds(),
		Estimated:           o.Result.Estimated,
	}
}

// attemptRow is a finished attempt for `orch metrics` (#538).
func attemptRow(runID string, d Dispatch, o Outcome, ts string, attempt int) state.Attempt {
	a := state.Attempt{
		RunID: runID, TaskID: d.Req.TaskID, Attempt: attempt,
		Backend: string(d.Req.Route.Backend), Model: d.Req.Route.CLIModel, Tier: string(d.Req.Route.Tier),
		EffectiveModel: o.Result.EffectiveModel, EffectiveEffort: o.Result.EffectiveEffort,
		EffectiveServiceTier: o.Result.EffectiveServiceTier,
		Result:               "fail",
		TokensIn:             o.Result.TokensIn, TokensOut: o.Result.TokensOut,
		CostUSD: o.Result.CostUSD, DurationS: o.Duration.Seconds(), FinishedAt: ts,
	}
	if e := d.Req.Route.Effort; e != nil {
		a.Effort = *e
	}
	if t := d.Req.Route.ServiceTier; t != nil {
		a.ServiceTier = *t
	}
	switch {
	case o.Stopped:
		a.Result = "stopped"
	case o.Result.Success:
		a.Result = "success"
	default:
		if o.TimedOut {
			a.Result = "timeout"
		}
		a.FailureClass, a.Reason = string(o.Failure), truncateReason(o.Result.ErrorMessage)
	}
	if v := o.Verify; v != nil {
		a.Verify = "pass"
		if v.Failure != "" {
			a.Verify = "fail"
		}
		if v.Reviewer != "" {
			// The review runs last, only on work the checks passed, so a
			// failure with a reviewer is the review's.
			a.Review, a.Reviewer = "pass", v.Reviewer
			if v.Failure != "" {
				a.Review = "blocks"
			}
		}
		if v.ReviewUnavailable != "" {
			a.Review = "unavailable"
		}
		for _, f := range v.Findings {
			a.Findings = append(a.Findings, state.AttemptFinding{Severity: f.Severity, File: f.File, Line: f.Line, Title: f.Title})
		}
	}
	return a
}

// outcomeEvent builds the event for a finished dispatch.
//
// Python's reap loop picks the type the same way: `success` on success,
// `timeout` when the orchestrator killed it, `fail` otherwise — and
// `id_spoof_detected` is emitted separately by the post-run checks, alongside
// the failure event rather than instead of it, which is why it is a case here
// only for the class and not for the event type.
func outcomeEvent(runID string, d Dispatch, o Outcome, ts string, attempt int) state.Event {
	ev := state.Event{
		RunID:     runID,
		TaskID:    d.Req.TaskID,
		Backend:   string(d.Req.Route.Backend),
		TS:        ts,
		Extra:     map[string]any{"attempt": attempt},
		EventType: EventFail,
	}
	if len(o.Result.PermissionDenials) > 0 {
		ev.Extra["permission_denials"] = o.Result.PermissionDenials
	}
	// The subscription windows the CLI reported (claude's 5-hour and weekly;
	// codex's from its session rollout, readSessionFacts),
	// kept on the outcome so the dashboard reads the latest per backend
	// without a table of its own.
	if len(o.Result.Quota) > 0 {
		ev.Extra["quota"] = o.Result.Quota
	}
	// What the CLI says it ran, beside the dispatch event's cli_model,
	// effort and service_tier (#580); absent when it said nothing.
	for k, v := range map[string]string{
		"effective_model":        o.Result.EffectiveModel,
		"effective_effort":       o.Result.EffectiveEffort,
		"effective_service_tier": o.Result.EffectiveServiceTier,
	} {
		if v != "" {
			ev.Extra[k] = v
		}
	}
	// What the attempt cost, as its spend row has it, on every outcome: the
	// ones that failed are the ones a person must see. cost_usd is what the
	// provider billed; the tokens let a reader price the rest.
	maps.Copy(ev.Extra, costFields(spendRow(d, o, attempt)))
	if o.Stopped {
		// The run's answer to the operator's request, and the attempt's
		// outcome in one row: cancelled, not failed.
		ev.EventType = project.EventOperatorStop
		ev.Extra["stopped"] = "attempt"
		ev.Extra["hold"] = o.Held
		ev.Extra["exit_code"] = o.Result.ExitCode
		ev.Extra["pid"] = o.PID
		return ev
	}

	switch {
	case o.Result.Success:
		ev.EventType = EventSuccess
		// Python's success event carries cost and duration, not exit_code.
		ev.Extra["duration_s"] = o.Duration.Seconds()
		return ev
	case o.TimedOut:
		ev.EventType = EventTimeout
	}

	// Python truncates the reason to 500 characters before it reaches the
	// event row; a CLI traceback is otherwise long enough to bury the row.
	ev.Extra["reason"] = truncateReason(o.Result.ErrorMessage)
	ev.Extra["exit_code"] = o.Result.ExitCode
	if o.Failure != "" {
		ev.Extra["failure_class"] = string(o.Failure)
	}
	return ev
}

// costFields is one spend row as an event carries it.
func costFields(s state.Spend) map[string]any {
	return map[string]any{
		"cli_model": s.Model, "cost_usd": s.CostUSD,
		"tokens_in": s.TokensIn, "tokens_out": s.TokensOut,
		"cache_read_tokens": s.CacheReadTokens, "cache_creation_tokens": s.CacheCreationTokens,
		"reasoning_tokens": s.ReasoningTokens,
	}
}

// reasonLimit is Python's `(result.error_message or "unknown failure")[:500]`.
const reasonLimit = 500

func truncateReason(msg string) string {
	if msg == "" {
		return "unknown failure"
	}
	// Runes, not bytes: Python slices a str by characters, and a CLI error
	// can carry non-ASCII.
	r := []rune(msg)
	if len(r) <= reasonLimit {
		return msg
	}
	return string(r[:reasonLimit])
}

// utcSecond formats a timestamp the way the shell scripts, the Python backend
// and state.SQLite all do: second precision, always UTC, `Z` suffix. Shared
// with `scripts/task-*.sh`, so it is a contract rather than a preference.
func utcSecond(t time.Time) string {
	return state.FormatTS(t)
}

// compile-time reminder that the engine only ever names backends through
// model.Backend, never with a bare string literal.
var _ model.Backend = model.BackendClaude

// StateRecorder adapts a state.Backend to the scheduler's RecordBackend.
//
// The scheduler takes the narrow interface rather than state.Backend so the
// concurrency tests can run without a database — they are about semaphores,
// not about SQL — and so the one place that writes a dispatch row stays
// obvious.
type StateRecorder struct{ Backend state.Backend }

// NewStateRecorder wires a backend into the scheduler.
func NewStateRecorder(b state.Backend) StateRecorder { return StateRecorder{Backend: b} }

// RecordDispatchAndEvent writes the in-flight row and the `dispatch` event.
func (r StateRecorder) RecordDispatchAndEvent(ctx context.Context, runID string, d Dispatch, sp *Spawned, attempt int) error {
	return RecordStart(ctx, r.Backend, runID, d, sp, attempt)
}

// RecordExit on the adapter writes the spend row and the attempt.
func (r StateRecorder) RecordExit(ctx context.Context, runID string, d Dispatch, o Outcome, attempt int) error {
	return RecordExit(ctx, r.Backend, runID, d, o, attempt)
}

// RecordFinish on the adapter writes the spend row, the outcome event and
// clears the in-flight row.
func (r StateRecorder) RecordFinish(ctx context.Context, runID string, d Dispatch, o Outcome, attempt int) error {
	return RecordFinish(ctx, r.Backend, runID, d, o, attempt)
}

// AppendEngineEvent writes one of the engine's own events.
func (r StateRecorder) AppendEngineEvent(ctx context.Context, runID, eventType, taskID, backend string, extra map[string]any) error {
	return r.Backend.AppendEvent(ctx, runID, state.Event{
		RunID:     runID,
		EventType: eventType,
		TaskID:    taskID,
		Backend:   backend,
		TS:        utcSecond(time.Now()),
		Extra:     extra,
	})
}

// TaskStatus reads a task's current status back.
func (r StateRecorder) TaskStatus(ctx context.Context, taskID string) (model.Status, error) {
	t, err := r.Backend.Task(ctx, taskID)
	if err != nil {
		return "", err
	}
	return t.Status, nil
}

// HoldDispatch records a task as at work with no agent: the in-flight row and
// the status, and no dispatch event, since no agent was dispatched.
func (r StateRecorder) HoldDispatch(ctx context.Context, row state.Dispatch) error {
	if err := r.Backend.RecordDispatch(ctx, row); err != nil {
		return err
	}
	return r.Backend.Transition(ctx, row.TaskID, model.StatusInProgress,
		state.Note{Author: "orch", Body: "checking the approved test change", KeepPR: true})
}

// TaskComments reads a task's comment trail, for the prompt's dependency
// block. The rows are passed through as the JSON they already are: Python
// types a comment `list[dict]` with no fixed shape, and the renderer only
// needs two of its keys.
func (r StateRecorder) TaskComments(ctx context.Context, taskID string) ([]json.RawMessage, error) {
	t, err := r.Backend.Task(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return t.Comments, nil
}

// TaskEvents reads a task's events, oldest first, for its hand-over and for
// the mark a failed E2E test leaves.
func (r StateRecorder) TaskEvents(ctx context.Context, taskID string) ([]project.Event, error) {
	return r.Backend.Events(ctx, taskID, 0)
}

// AddNote writes a note on a task without moving it.
func (r StateRecorder) AddNote(ctx context.Context, taskID string, note state.Note) error {
	return r.Backend.AddNote(ctx, taskID, note)
}

// AllSpend reads the spend rows since a time, for a verify event's reviews.
func (r StateRecorder) AllSpend(ctx context.Context, since time.Time) ([]state.Spend, error) {
	return r.Backend.AllSpend(ctx, since)
}

// TaskPR reads the pull request URL recorded for a task; "" when it has none.
func (r StateRecorder) TaskPR(ctx context.Context, taskID string) (string, error) {
	t, err := r.Backend.Task(ctx, taskID)
	if err != nil {
		return "", err
	}
	return t.PRURL, nil
}

// Transition moves a task, recording who moved it and why.
func (r StateRecorder) Transition(ctx context.Context, taskID string, to model.Status, note string) error {
	// KeepPR: the engine's only move to todo is the CI retry, which works on
	// the PR the task already has (#276).
	return r.Backend.Transition(ctx, taskID, to, state.Note{Author: "orch", Body: note, KeepPR: true})
}

// RecordSpend on the adapter writes a spend row that is no dispatch's: the
// judge's.
func (r StateRecorder) RecordSpend(ctx context.Context, s state.Spend) error {
	return r.Backend.RecordSpend(ctx, s)
}
