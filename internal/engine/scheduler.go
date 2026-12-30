package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	bundle "github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// Mode is how much the operator is asked. Port of orch.py's `--mode`.
type Mode string

const (
	// ModeAuto dispatches everything that is ready.
	ModeAuto Mode = "auto"
	// ModeSemi offers every critical task to the operator first (FR-C-2).
	ModeSemi Mode = "semi"
)

// BudgetGate is the slice of budget.Gate the scheduler uses. An interface so
// a test can drive the fail-open path without building a spend history, and
// so the scheduler does not care how the window is computed.
type BudgetGate interface {
	CanDispatch(ctx context.Context, provider string) (budget.Decision, error)
}

// ProviderGate lists the providers the operator turned off or back on.
type ProviderGate interface {
	ProviderStates(ctx context.Context) ([]state.ProviderState, error)
}

// InFlight is one dispatched task under supervision, and everything the
// reaper needs to finish it.
type InFlight struct {
	Task    model.Task
	Route   model.RouteEntry
	Attempt int
	Spawned *Spawned
	// Lock is the per-task flock, held for as long as the child runs. Nil
	// when task locks are off. The reaper releases it; see TaskLock.
	Lock *TaskLock
	// StartedAt is when the child was forked, for the spend row's duration.
	StartedAt time.Time
	// LogFrom is the size the task's log had when this attempt started: every
	// attempt appends to the one log, and the agent watch reads only what this
	// one wrote. Negative when not known.
	LogFrom int64
	// Dispatch is what was asked of the provider, kept so the reaper can
	// record the outcome against the same paths and route.
	Dispatch Dispatch
	// Conflict is the merge this attempt was asked to resolve (#438), nil
	// for any other attempt; a resolved one becomes a draft lesson (#451).
	Conflict *prompt.Conflict
	// GuardWarnings is what the pre-PR guard warned about, for the PR body.
	GuardWarnings []string
	// ReviewUnavailable is why the local review did not run, for the PR body
	// (#539).
	ReviewUnavailable string
	// VerifyNote is the verify's verdict in one line, for the closing
	// comment of the task's source issue (#525); "" with no verify.
	VerifyNote string
	// LastFailure is the earlier attempt's note this one's prompt carried.
	LastFailure string
	// Server is the model server's address the attempt ran against, "" when
	// its route has none. The route's may have moved since (pi's models.json).
	Server string
	// Evidence is the verified attempt's evidence manifest (#520), made the
	// task's evidence once the work is pushed; nil with no verify.
	Evidence *bundle.Manifest
	// RunID is the run that dispatched the attempt, when that is not this
	// one: it died while the work was verified, and this run finishes the
	// attempt (#1006). "" for this run's own.
	RunID string
	// cut is set when the watch ended the attempt's agent (F29.6).
	cut *cutMark
}

// SchedulerOptions configures one run.
type SchedulerOptions struct {
	// Mode is auto or semi.
	Mode Mode
	// GlobalMax and PerProvider are config's concurrency block.
	GlobalMax   int
	PerProvider map[string]int
	// TimeoutMultiplier is config's default_timeout_multiplier.
	TimeoutMultiplier float64
	// Cfg is the loaded config, for the retry policy and the budget cap.
	Cfg config.Config
	// BudgetUSD, when non-nil, is passed to providers that take a
	// per-dispatch cap.
	BudgetUSD *float64
	// UseTaskLocks turns on the per-task flock (Python's `--task-locks`).
	UseTaskLocks bool
	// Only narrows the candidate set to task ids matching this glob.
	Only string
	// MaxTasks caps how many distinct tasks one run starts. Retries of a
	// task already started (a failed attempt, a CI failure) do not count.
	// Zero means no cap.
	MaxTasks int
	// OnlySmall starts only the tasks whose route takes small tasks (F31).
	OnlySmall bool
	// StopAfter is how long from the start of the run it starts tasks; zero
	// means no limit.
	StopAfter time.Duration
	// StateDir is where logs and task locks live.
	StateDir string
	// DBDir is the directory holding orch.db, which a sandboxed agent must be
	// able to write to report its task (#387). Empty means StateDir.
	DBDir string
	// Cwd is the project root. Children run in it, or in their worktree
	// when WorktreeMode is on.
	Cwd string
	// ProjectID is the project's id, handed to every child with Cwd as
	// ORCH_PROJECT_ID / ORCH_PROJECT_ROOT: see childEnv.
	ProjectID string
	// ConfigPath is the run's config.yaml, handed to a provider whose child
	// is orch itself (acp) so it reads the file this run did.
	ConfigPath string
	// RunID ties every event and dispatch row to this run.
	RunID string

	// WorktreeMode gives each task its own git worktree and branch (F-2).
	WorktreeMode bool
	// BaseBranch is what a worktree branches from and what a PR targets.
	BaseBranch string
	// AutoPR opens a pull request after a successful push (F-4).
	AutoPR bool
	// LocalMerge squash-merges each finished task into BaseBranch here,
	// with no push and no PR (vcs.provider: local, #455). Needs WorktreeMode.
	LocalMerge bool
	// ConflictRetries caps the agent dispatches that resolve a task whose
	// local merge conflicts with the base (retry.conflict, #438).
	ConflictRetries int
}

// Scheduler decides what to dispatch and starts it. Port of orch.py's
// `_refill` and `_spawn_one`.
//
// It does not reap: Refill starts children and records them in InFlight, and
// the reaper (G3.2) finishes them, releases their slots and their locks, and
// applies the retry policy. Splitting the two keeps the gating order — which
// is the part with the sharp edges — testable on its own.
type Scheduler struct {
	Queue  *TaskQueue
	Routes map[string]model.RouteEntry
	Sems   *Sems
	Opts   SchedulerOptions

	// Gate is consulted in semi mode. Nil means every task is dispatched,
	// which is also what auto mode does.
	Gate Gate
	// Budget is consulted before the semaphores. Nil disables the check.
	Budget BudgetGate
	// Notices is the operator's terminal (the run's stderr): a capped
	// provider is announced there once per capped episode, with its fix.
	// Nil logs it instead.
	Notices io.Writer
	// Providers says which backends the operator turned off (`orch provider
	// disable`); their tasks wait. Nil means every provider is on.
	Providers ProviderGate
	// Notify announces blocked tasks on the operator's webhooks. The zero
	// value is a working no-op, so this is never nil-checked at the call
	// sites — which is the point: a side channel must not become a branch.
	Notify Notifier
	// Backend records dispatches, outcomes and events. Nil skips recording,
	// which is how the concurrency tests run without a database.
	Backend RecordBackend
	// Worktree isolates each task in its own git worktree when the project
	// asks for it. Nil turns the whole thing off, and the task runs in the
	// project root as it did before F-2.
	Worktree WorktreeManager
	// VCS opens the pull request after a successful push. Nil, or AutoPR
	// off, means no PR is opened and the task finishes normally.
	VCS vcs.Provider
	// CIRecorder writes the PR URL, which is also what puts the task into
	// the CI poller's filter. Without it a PR would be opened and never
	// watched, so openPR refuses to leave one in that state.
	CIRecorder PRRecorder
	// PRs reads a dependency's pull request URL, so a dependency whose PR is
	// already merged is not merged into its dependent's worktree again
	// (#345). Nil, or VCS nil, hands every dependency to the worktree.
	PRs TaskPRReader
	// Comments reads a finished dependency's notes for the prompt's
	// "Completed dependencies (context)" block. Nil falls back to whatever
	// tasks.json carried, which since F-12 is nothing — see completedDeps.
	Comments CommentReader
	// Verifier checks a clean exit's work in its worktree before the push
	// (verify.enabled). Nil, or worktree mode off, verifies nothing.
	Verifier Verifier
	// OpenPRs lists the open task PRs a new one is checked against for
	// conflicts (radar, #482). Nil skips that check.
	OpenPRs OpenPRLister
	// Knowledge ranks the project lessons a prompt carries (knowledge.enabled,
	// #451). Nil renders no lessons.
	Knowledge knowledge.Ranker
	// Issues closes the GitHub issue a task came from once its last task
	// lands locally (vcs.provider: local, #525); with a PR the body's
	// `Closes` keyword does it on merge. Nil closes nothing.
	Issues IssueCloser
	// Log receives the operator-facing lines. Nil uses slog's default.
	Log *slog.Logger

	// inFlight is keyed by pid, as Python's is.
	inFlight map[int]*InFlight
	// deferred holds tasks the operator deferred; they are not offered again
	// this run.
	deferred map[string]bool
	// deferReasons explains why a ready task was not dispatched, so
	// `orch status` can tell blocked-by-budget from not-ready-yet. Rewritten
	// every tick, so it is always current.
	deferReasons map[string]string
	// budgetNoticed is, per provider, the reset estimate of the capped
	// episode already announced on Notices: a provider is announced again
	// only once that time has passed or it dispatched in between.
	budgetNoticed map[string]time.Time
	// dispatched counts every successful spawn, retries included.
	dispatched int
	// dispatchedIDs is the tasks this run has started at least once, which
	// is what MaxTasks bounds: a retry of one of them is not a new task.
	dispatchedIDs map[string]bool
	// draining is set when the operator answers "quit": no new dispatches,
	// but the children already running are left to finish.
	draining bool
	// deadline is when StopAfter runs out, zero with none.
	deadline time.Time
	// notSmall are the tasks OnlySmall left alone.
	notSmall map[string]bool

	// done carries finished children from their supervising goroutines to
	// Reap. Buffered to the global ceiling so a supervisor never blocks on a
	// reaper that is mid-tick.
	done chan completion
	// retryQueue holds tasks waiting out a backoff. Drained BEFORE the ready
	// set, so a retry never waits behind a newly-ready peer (FR-D-4).
	retryQueue []RetryItem
	// spentUSD accumulates each task's cost across attempts, for the
	// escalation budget check (FR-D-8).
	spentUSD map[string]float64
	// timeoutScale stretches a task's timeout for the rest of the run: 2 once a
	// timeout found its agent still working (#529).
	timeoutScale map[string]float64
	// ciRetryPR is the PR a CI re-dispatch works on, by task, from the
	// poller's redispatch to the reap that follows it. The retry pushes to
	// that PR's branch; asking the forge for a new PR there fails (#276).
	ciRetryPR map[string]string
	// radarSeen is the running task each waiting task was last reported
	// overlapping, until it dispatches (#482), see overlapHolds.
	radarSeen map[string]string
	// watches and lastWatch are the agent watch's (#487), see WatchAgents.
	watches   map[int]*agentWatch
	lastWatch time.Time
	// sends are the agent watch's messages still going out.
	sends sync.WaitGroup
	// procProbe reads an agent's process group for the watch's liveness
	// (#524); nil is readProcGroup. Tests swap it.
	procProbe func(pgid int) (procStats, error)
	// procList lists the machine's processes for a cut; nil is listProcs.
	procList func() ([]procInfo, error)
	// retryWorktree is the worktree a retry runs in, by task, with the
	// feedback file saying what failed: the one the poller rebuilt for a CI
	// retry, or the one a failed local verify kept.
	retryWorktree map[string]string
	// setAside are the tasks whose failed attempt's work was not carried on:
	// no prompt of theirs names the branch that keeps it.
	setAside map[string]bool
	// conflictRetry is the merge a conflict retry's agent resolves, by task,
	// for its prompt (#438).
	conflictRetry map[string]*prompt.Conflict
	// tries counts each task's failures on its small route, and attemptBase
	// the attempts it had before it was handed over (F29).
	tries       map[string]int
	attemptBase map[string]int
	// handedOver are the tasks this run took off their small routes, one entry
	// per hand-over, and capped that it asked for one too many: it starts
	// nothing more (F29).
	handedOver []string
	capped     bool
	// holdsPR reports a task whose open pull request keeps it off a fresh
	// dispatch; held is its last answers.
	holdsPR func(context.Context, string) bool
	held    map[string]bool
	// onStart is the Started of the retry being spawned.
	onStart func(context.Context)
	// verifyAttempts counts each task's local verify send-backs.
	verifyAttempts map[string]int
	// verifyRejected is what the local verify last rejected, by task, until
	// an attempt passes and it becomes a draft lesson (#451).
	verifyRejected map[string]string
	// verifyFindings are the blocking and minor findings of that rejection,
	// for a draft lesson built from them rather than the reason (#475).
	verifyFindings map[string][]VerifyFinding
	// lastFailure is why a task's last attempt failed, for its retry's prompt
	// (#540): written by queueRetry, read and cleared at the next dispatch.
	lastFailure map[string]string
	// landConflicts counts each task's local-merge conflict retries.
	landConflicts map[string]int
	// exhausted is each provider out of quota, until its reset (#439).
	exhausted map[model.Backend]time.Time
	// stopping holds the children the operator asked to stop, by pid, and
	// whether to hold their task after (#356).
	stopping map[int]bool
	// attempts reads how each attempt ran, for the check of an approved test
	// change; the runner sets it.
	attempts AttemptStore

	// unverified is the finished work a dead run left behind, by task, until
	// the ready set reaches it (#1006).
	unverified map[string]unverifiedWork
	// takenOver counts them once started, for their inFlight keys.
	takenOver int
	// approved are the tasks of a route with a server that the operator said
	// to dispatch, until they are: the server may make them wait a tick more.
	approved map[string]string // by task id, approvalOf what was approved
	// saidRules are the claude rules already reported as left out.
	saidRules map[string]bool
	// waiting is why each held task is held, worktreeHeld the tasks whose
	// worktree was taken away again, warned what was warned about (hold.go).
	waiting      map[string]string
	worktreeHeld map[string]string
	warned       map[string]bool
	// slots numbers the running tasks for ORCH_TASK_SLOT (#343).
	slots *TaskSlots
	// now is the clock, injectable so the backoff tests do not wait.
	now func() time.Time
	// servers is what this run knows of the routes' model servers (pause.go).
	servers serverGate
	// handovers is what was read of each task's hand-over, nil for none.
	handovers map[string]*project.Handover
	// serverDowns is each task's server_down attempts in a row with the server
	// answering. A new run starts over.
	serverDowns map[string]int
	// probe asks one of them; nil is providers.Probe.
	probe func(ctx context.Context, server string) error
	// spawnProbe runs a probe off the loop; nil starts a goroutine. Tests run
	// it inline.
	spawnProbe func(func())
}

// Notifier is the side channel the engine announces bad news on. An
// interface so the engine does not depend on internal/notify's transport, and
// so a test can assert that a block was announced without standing up an HTTP
// server.
//
// No method returns an error, and that is the contract, not an oversight: a
// broken webhook must never be able to reach the dispatch loop.
type Notifier interface {
	Blocked(ctx context.Context, taskID, reason string)
	CIBlocked(ctx context.Context, taskID, prURL string, attempts int)
	// Stalled announces a live run that has made no progress for a while,
	// and what it is waiting on (#255).
	Stalled(ctx context.Context, stalledFor time.Duration, waitingOn string)
	// AgentStuck announces a running attempt that looks stalled or looping,
	// once per episode. Nothing is stopped.
	AgentStuck(ctx context.Context, a notify.AgentStuck)
	// Progress posts a live run's periodic progress report
	// (notifications.progress, #625), and reports whether it got anywhere:
	// false when every channel refused it.
	Progress(ctx context.Context, p notify.Progress) bool
	// ServerDown and ServerBack announce a model server whose routes wait,
	// and its return; server is already redacted.
	ServerDown(ctx context.Context, server string, routes []string, reason string)
	ServerBack(ctx context.Context, server string, waited time.Duration)
	// HandedOver announces a task that goes to another route, and why.
	HandedOver(ctx context.Context, task, from, to, cause string, after time.Duration)
	// HandoverCapped announces the run's cap on hand-overs.
	HandoverCapped(ctx context.Context, task string, count int, handed []string)
}

// PRRecorder writes a task's pull request URL. Separate from RecordBackend
// because only the auto-PR path needs it, and state.Backend's SetTaskPR moves
// ci_status to pending in the same write — the thing that makes the CI poller
// notice the task at all.
type PRRecorder interface {
	SetTaskPR(ctx context.Context, taskID, prURL string) error
}

// RecordBackend is the slice of state.Backend the engine writes through.
//
// A narrow interface rather than state.Backend itself, so the concurrency and
// retry tests run without a database — they are about semaphores and policy,
// not about SQL — and so every write the engine performs is listed in one
// place.
type RecordBackend interface {
	// RecordDispatchAndEvent writes the in-flight row and the dispatch event.
	RecordDispatchAndEvent(ctx context.Context, runID string, d Dispatch, sp *Spawned, attempt int) error
	// RecordExit writes the spend row and the attempt when the agent's
	// process ends, before its work is verified.
	RecordExit(ctx context.Context, runID string, d Dispatch, o Outcome, attempt int) error
	// RecordFinish writes the spend row and the outcome event, and clears
	// the in-flight row.
	RecordFinish(ctx context.Context, runID string, d Dispatch, o Outcome, attempt int) error
	// AppendEngineEvent writes one event of the engine's own (retry,
	// escalate, id_spoof_detected).
	AppendEngineEvent(ctx context.Context, runID, eventType, taskID, backend string, extra map[string]any) error
	// TaskStatus reads a task's current status back, for the guard that
	// respects a sub-agent which finished despite a wrapper failure.
	TaskStatus(ctx context.Context, taskID string) (model.Status, error)
	// Transition moves a task, recording the note.
	Transition(ctx context.Context, taskID string, to model.Status, note string) error
}

// TaskPRReader reads the pull request a task's work went up in; "" when it
// has none.
type TaskPRReader interface {
	TaskPR(ctx context.Context, taskID string) (string, error)
}

// CommentReader reads a finished task's comment trail.
//
// Separate from RecordBackend rather than a method on it: the concurrency
// tests build a RecordBackend double and none of them is about prompts, and
// this is read at one call site for one block of one file.
type CommentReader interface {
	TaskComments(ctx context.Context, taskID string) ([]json.RawMessage, error)
}

// NewScheduler wires a scheduler over a queue and a route table.
func NewScheduler(q *TaskQueue, routes map[string]model.RouteEntry, opts SchedulerOptions) *Scheduler {
	capacity := opts.GlobalMax
	if capacity < 1 {
		capacity = 1
	}
	return &Scheduler{
		Queue:          q,
		Routes:         routes,
		Sems:           NewSems(opts.GlobalMax, opts.PerProvider),
		Opts:           opts,
		inFlight:       make(map[int]*InFlight),
		deferred:       make(map[string]bool),
		deferReasons:   make(map[string]string),
		budgetNoticed:  make(map[string]time.Time),
		dispatchedIDs:  make(map[string]bool),
		done:           make(chan completion, capacity),
		spentUSD:       make(map[string]float64),
		ciRetryPR:      make(map[string]string),
		retryWorktree:  make(map[string]string),
		conflictRetry:  make(map[string]*prompt.Conflict),
		setAside:       make(map[string]bool),
		verifyAttempts: make(map[string]int),
		verifyRejected: make(map[string]string),
		verifyFindings: make(map[string][]VerifyFinding),
		lastFailure:    make(map[string]string),
		landConflicts:  make(map[string]int),
		exhausted:      make(map[model.Backend]time.Time),
		stopping:       make(map[int]bool),
		approved:       make(map[string]string),
		slots:          NewTaskSlots(),
		now:            time.Now,
	}
}

// InFlight returns the live dispatches, keyed by pid. The map is the
// scheduler's own; the reaper mutates it through Reap, not directly.
func (s *Scheduler) InFlight() map[int]*InFlight { return s.inFlight }

// Draining reports whether the operator asked to stop.
func (s *Scheduler) Draining() bool { return s.draining }

// DeferReasons explains, per task id, why a ready task was skipped.
func (s *Scheduler) DeferReasons() map[string]string { return s.deferReasons }

// Dispatched is how many children this run has started.
func (s *Scheduler) Dispatched() int { return s.dispatched }

// Refill dispatches as many ready tasks as capacity allows, and returns how
// many it started this tick.
//
// The ready set is walked ONCE per tick: a task that cannot get a slot is
// skipped rather than waited on, so a project with 300 ready tasks does not
// turn one tick into a stall. The next tick retries it.
func (s *Scheduler) Refill(ctx context.Context) (int, error) {
	if s.closed() {
		return 0, nil
	}

	started := 0
	// Before anything that may dispatch: a server that answered or came back
	// lets its tasks go on this very tick.
	s.pollServers(ctx)
	s.dropStaleApprovals()

	// (1) Retries first. A task marked for retry must not wait behind a
	// newly-ready peer (FR-D-4), and its backoff is checked passively: an
	// item whose time has not come is left in the queue rather than slept
	// on, because the loop already ticks.
	n, err := s.drainRetryQueue(ctx)
	started += n
	if err != nil {
		return started, err
	}

	// (2) Then the ready set, minus anything the retry queue still owns.
	//
	// That exclusion is a fix, not a port. A retry resets the task to todo so
	// the queue will consider it again, which in Python also makes it
	// immediately eligible in this very pass — so the backoff that was just
	// computed is bypassed, and a rate-limited provider gets hammered again
	// at once instead of waiting out its window. Worse, the RetryItem stays
	// queued, so the same task can be dispatched a second time when its
	// backoff finally expires. Bug 15; see the notes.
	for _, task := range s.Queue.Ready(ReadyOpts{
		InFlight: s.inFlightIDs(),
		Only:     s.Opts.Only,
		Deferred: s.deferred,
		Waiting:  s.retryQueueIDs(),
	}) {
		if !s.mayStart(task.ID) {
			continue
		}
		// One whose finished work waits on the verify is not started again.
		if _, unverified := s.unverified[task.ID]; !unverified && s.holdsPR != nil {
			if s.held == nil {
				s.held = map[string]bool{}
			}
			if s.held[task.ID] = s.holdsPR(ctx, task.ID); s.held[task.ID] {
				continue
			}
		}
		if s.closed() {
			break
		}

		// One held by its server can wait for hours, and be accepted then.
		if strings.HasPrefix(s.deferReasons[task.ID], deferServer) && s.finishedElsewhere(ctx, task.ID) {
			continue
		}

		key, route, ok, err := s.currentRoute(ctx, task)
		if err != nil {
			s.logger().Warn("not dispatching until the task's route is known", "task", task.ID, "err", err)
			continue
		}
		if !ok {
			if key != task.Model {
				s.blockAtDispatch(ctx, task, s.Routes[task.Model], noRoute(goneRoute(key)))
				continue
			}
			// Validated at startup (FR-D-6); this is the safety net, and it
			// skips rather than blocks so one bad row cannot end a run.
			s.logger().Error("route missing at dispatch time",
				"task", task.ID, "model", task.Model)
			continue
		}
		if s.left(task.ID, route) {
			s.deferReasons[task.ID] = reasonNotSmall
			continue
		}
		// The gate judges the route the task would run on.
		gated := task
		gated.Model = key

		if s.Opts.Mode == ModeSemi && s.Gate != nil && (s.approved[task.ID] == "" || s.approved[task.ID] != approvalOf(task, route)) && IsCritical(gated, s.Routes, s.Opts.Cfg.Gate.CriticalPaths...) {
			// The operator is not asked about a task that cannot go yet.
			if s.holds(ctx, task, route) || s.serverHolds(ctx, task, route) {
				continue
			}
			stop, dispatch := s.askOperator(gated)
			if stop {
				break
			}
			if !dispatch {
				continue
			}
			if serverOf(route) != "" {
				s.approved[task.ID] = approvalOf(task, route)
			}
		}

		ok, err = s.spawnOne(ctx, task, route, 1)
		if err != nil {
			// Reserved for failures that are about the run rather than one
			// task — an unwritable state directory, say. Anything a single
			// task can be blamed for is handled inside spawnOne, so that one
			// bad row cannot end a run.
			return started, err
		}
		if ok {
			started++
			s.dispatched++
			s.dispatchedIDs[task.ID] = true
		}
	}
	s.keepAnswersFresh(ctx)
	return started, nil
}

// capReached reports whether --max-tasks has been spent on new tasks.
func (s *Scheduler) capReached() bool {
	return s.Opts.MaxTasks > 0 && len(s.dispatchedIDs) >= s.Opts.MaxTasks
}

// mayStart reports whether the ready set may hand taskID to a child: always
// below the cap, and past it only for a task this run already started — one
// a person or a failed write moved back to todo is still this run's work.
// MaxTasks bounds new tasks; a retry is never one (#346).
func (s *Scheduler) mayStart(taskID string) bool {
	return !s.capReached() || s.dispatchedIDs[taskID]
}

// finishedElsewhere reports whether Accept, or a person, finished a task that
// was waiting for an attempt, and then forgets what that attempt would have had.
func (s *Scheduler) finishedElsewhere(ctx context.Context, taskID string) bool {
	if !s.taskStatusIs(ctx, taskID, model.StatusDone) {
		return false
	}
	if err := s.Queue.MarkDone(taskID); err != nil {
		s.logger().Error("marking the finished task done failed", "task", taskID, "err", err)
	}
	delete(s.retryWorktree, taskID)
	delete(s.lastFailure, taskID)
	delete(s.conflictRetry, taskID)
	delete(s.deferReasons, taskID)
	delete(s.tries, taskID)
	delete(s.attemptBase, taskID)
	return true
}

// drainRetryQueue dispatches everything whose backoff has expired, and
// returns how many it started. Items still waiting stay queued.
func (s *Scheduler) drainRetryQueue(ctx context.Context) (int, error) {
	if len(s.retryQueue) == 0 {
		return 0, nil
	}

	started := 0
	now := s.now()
	remaining := s.retryQueue[:0]

	for _, item := range s.retryQueue {
		switch {
		// No --max-tasks check: a retry, CI's included, is another
		// attempt at a task already started, not a new one (#346).
		case s.closed() && !s.capped, item.EarliestAt.After(now), s.left(item.Task.ID, s.routeFor(item.Route)):
			remaining = append(remaining, item)
			continue
		case s.finishedElsewhere(ctx, item.Task.ID):
			continue
		}

		// A hand-over that waited here was never put to the operator.
		if item.Ask && s.Opts.Mode == ModeSemi && s.Gate != nil {
			gated := item.Task
			gated.Model = s.keyOf(ctx, item.Task)
			if IsCritical(gated, s.Routes, s.Opts.Cfg.Gate.CriticalPaths...) {
				if s.holds(ctx, item.Task, s.routeFor(item.Route)) || s.serverHolds(ctx, item.Task, s.routeFor(item.Route)) {
					remaining = append(remaining, item)
					continue
				}
				if _, dispatch := s.askOperator(gated); !dispatch {
					// Deferred, the ready set offers it again; skipped, it
					// is blocked. After a quit it stays where it is.
					if status, _ := s.Queue.Status(item.Task.ID); !s.deferred[item.Task.ID] && status == model.StatusTodo {
						remaining = append(remaining, item)
					}
					continue
				}
				item.Ask = false
			}
		}

		s.onStart = item.Started
		ok, err := s.spawnOne(ctx, item.Task, s.routeFor(item.Route), item.Attempt)
		s.onStart = nil
		if err != nil {
			remaining = append(remaining, item)
			s.retryQueue = remaining
			return started, err
		}
		if ok {
			started++
			s.dispatched++
			s.dispatchedIDs[item.Task.ID] = true
			continue
		}
		// Not dispatched. Requeue only if this was a capacity miss — if
		// spawnOne blocked the task instead, its status has moved and
		// requeuing would re-dispatch something already given up on.
		if status, known := s.Queue.Status(item.Task.ID); known && status == model.StatusTodo {
			remaining = append(remaining, item)
		}
	}

	s.retryQueue = remaining
	return started, nil
}

// askOperator runs the semi-mode gate. It returns (stop, dispatch): stop ends
// the tick and starts draining, dispatch says whether to go ahead.
//
// Blocking and skipping are the caller's side effects in Python too — the
// gate itself only decodes a keystroke — but the bookkeeping differs by
// answer, so it lives here rather than in the Refill loop's body.
func (s *Scheduler) askOperator(task model.Task) (stop, dispatch bool) {
	switch s.Gate.Ask(task, GateReason(task, s.Routes, s.Opts.Cfg.Gate.CriticalPaths...)) {
	case DecisionDispatch:
		return false, true
	case DecisionDefer:
		// Deferred for this run only: not blocked, not dispatched, and
		// offered again the next time orch runs.
		s.deferred[task.ID] = true
		s.deferReasons[task.ID] = "deferred-by-operator"
		return false, false
	case DecisionSkip:
		// Skipping is permanent: the task is blocked, so its dependents stay
		// unready (AS-02).
		if err := s.Queue.MarkBlocked(task.ID); err != nil {
			s.logger().Error("skip: mark blocked failed", "task", task.ID, "err", err)
		}
		s.deferReasons[task.ID] = "skipped-by-operator"
		return false, false
	case DecisionQuit:
		s.draining = true
		return true, false
	default:
		// An implementation that answers with something else gets the
		// conservative reading: do not dispatch, do not stop the run.
		return false, false
	}
}

// dispatchNote begins the note of the move to in progress that a dispatch
// makes; reclaimStranded reads it back.
const dispatchNote = "dispatched to "

// setBack reports whether the operator put id off or skipped it at the
// question: nothing sends it again this run.
func (s *Scheduler) setBack(id string) bool {
	return s.deferred[id] || s.deferReasons[id] == "skipped-by-operator"
}

// spawnOne applies the gating order and starts one child. Port of
// `_spawn_one`, whose ordering is load-bearing and reproduced exactly.
func (s *Scheduler) spawnOne(ctx context.Context, task model.Task, route model.RouteEntry, attempt int) (bool, error) {
	backend := string(route.Backend)

	// (1) Per-task lock, first: a task another orch owns should cost nothing
	// else to discover.
	var lock *TaskLock
	if s.Opts.UseTaskLocks {
		var err error
		lock, err = TryAcquireTaskLock(s.Opts.StateDir, task.ID)
		if err != nil {
			return false, fmt.Errorf("task lock for %s: %w", task.ID, err)
		}
		if lock == nil {
			// Another orch owns it. Silently skip, as Python does.
			return false, nil
		}
	}

	// (1a) An earlier run paid for the work and died before verifying it
	// (#1006). No agent runs, so the provider's switch, its budget, and the
	// room for another agent do not matter.
	if u, ok := s.unverified[task.ID]; ok {
		return s.resumeVerify(ctx, task, route, u, lock), nil
	}

	// (1a') A person approved the tests the last attempt changed: its work is
	// checked again, with no agent.
	if s.verifies() {
		if approval, ok := s.e2eApproval(ctx, task.ID); ok {
			if a, ok := s.lastSuccess(ctx, task.ID); ok {
				delete(s.retryWorktree, task.ID)
				delete(s.verifyAttempts, task.ID)
				return s.resumeApproved(ctx, task, route, approval, a, lock), nil
			}
		}
	}

	// (1b0) Something only the person can do holds the task (hold.go).
	if s.holds(ctx, task, route) {
		lock.Release()
		return false, nil
	}

	// (1b) A provider the operator turned off: the task waits, like a capped
	// budget, and goes once it is back on.
	if s.Providers != nil && s.providerOff(ctx, task, backend) {
		lock.Release()
		return false, nil
	}

	// (1b') A route whose model server does not answer: the task waits, with
	// no attempt spent.
	if s.serverHolds(ctx, task, route) {
		lock.Release()
		return false, nil
	}

	// (1c) The conflict radar (#482): a task whose files overlap a running
	// task's is reported, and with radar: serialize waits for it, like a
	// capped budget, before it costs a slot.
	if s.overlapHolds(ctx, task, backend) {
		lock.Release()
		return false, nil
	}

	// (1d) Too little disk for another worktree (#497), or too little memory
	// for another agent on this machine: the task waits.
	if s.lowDisk(task.ID) || s.lowMemory(task.ID) {
		lock.Release()
		return false, nil
	}

	// (2) Budget gate, BEFORE the semaphores, so a capped provider does not
	// churn a slot it cannot use. Skipping here is equivalent to a full
	// semaphore: the next tick re-checks.
	if s.Budget != nil {
		if !s.checkBudget(ctx, task, backend) {
			lock.Release()
			return false, nil
		}
	}

	// (3) Semaphores: provider first, then global, releasing the provider's
	// if the global refuses. See Sems.TryAcquire on why that order matters.
	if !s.Sems.TryAcquire(backend) {
		lock.Release()
		if !s.Sems.Knows(backend) {
			// A route naming a provider with no configured cap would
			// otherwise be skipped every tick, forever, in silence.
			s.noteSkip(task.ID, "no-concurrency-cap:"+backend,
				"no concurrency cap configured for this backend; the task cannot dispatch")
		}
		return false, nil
	}

	// From here on, every failure path must give back both the slots and the
	// lock, or the run leaks capacity until it deadlocks with nothing
	// running.
	//
	// The slot is taken here, before the worktree, because worktree_setup
	// runs with it too: a setup that starts containers must start the
	// task's own (#343).
	s.slots.Acquire(task.ID)
	release := func() {
		s.Sems.Release(backend)
		s.slots.Release(task.ID)
		lock.Release()
	}

	provider, err := providers.Get(route.Backend)
	if err != nil {
		release()
		// A backend this binary cannot drive is a property of the binary,
		// not a verdict on the task. Skip it with a reason the operator can
		// read, the same way a budget-capped provider is skipped, and let
		// the rest of the ready set through — a half-ported orch must still
		// make progress on the backends it does have. Blocking would write
		// "this task failed" into the project's database because our own
		// rewrite is unfinished, and the next release would have to undo it
		// by hand.
		s.noteSkip(task.ID, "backend-unavailable:"+backend,
			"cannot dispatch: no usable provider", "err", err)
		return false, nil
	}

	// The worktree is created before the prompt is rendered, because the
	// child runs IN it: the prompt's "Working dir:" line has to name the
	// place the agent will actually be. A failure here blocks the task —
	// dispatching into the project root instead would let one task's agent
	// edit another's files, which is the whole thing worktree mode exists to
	// prevent.
	workdir := s.Opts.Cwd
	var salvageBranch string
	var retried bool // it runs in the worktree of an earlier attempt
	if s.Worktree != nil && s.Opts.WorktreeMode {
		_, retried = s.retryWorktree[task.ID]
		s.takeKeptBase(ctx, task.ID)
		created, salvaged, err := s.taskWorktree(ctx, task)
		if err != nil {
			release()
			s.logger().Error("creating the worktree failed", "task", task.ID, "err", err)
			s.blockAtDispatch(ctx, task, route, fmt.Sprintf("worktree create failed: %v", err))
			return false, nil
		}
		workdir = created
		if !s.setAside[task.ID] {
			salvageBranch = salvaged
		}
		if ad, ok := s.Worktree.(worktreeAdopter); ok {
			if err := ad.Define(ctx, task.ID, definitionOf(task)); err != nil {
				s.logger().Warn("noting what the agent is asked failed; if orch dies, the next run starts the task over", "task", task.ID, "err", err)
			}
		}
	}

	if s.Worktree != nil && s.Opts.WorktreeMode && s.worktreeHolds(ctx, task.ID, route, workdir, retried) {
		release()
		if retried {
			s.retryWorktree[task.ID] = workdir
		} else if err := s.Worktree.Remove(ctx, task.ID); err != nil {
			s.logger().Warn("removing the worktree of a held task failed", "task", task.ID, "err", err)
		}
		return false, nil
	}

	// The spec preflight (#341, #342): the prompt is about to tell the agent
	// to READ FIRST a file, so look for it where the agent will be.
	specState, blockReason := s.checkSpec(ctx, task, route, workdir)
	if blockReason != "" {
		release()
		// A retry's worktree can hold work its last attempt left there.
		if s.Worktree != nil && s.Opts.WorktreeMode && (!retried || s.commitWork(ctx, task.ID, workdir) == "") {
			if err := s.Worktree.Remove(ctx, task.ID); err != nil {
				s.logger().Warn("removing the worktree of a task blocked before dispatch failed", "task", task.ID, "err", err)
			}
		}
		s.logger().Error("the task's spec is not in its worktree", "task", task.ID, "reason", blockReason)
		s.blockAtDispatch(ctx, task, route, blockReason)
		return false, nil
	}

	// Render the prompt and write it before forking. The provider pipes this
	// file to the child's stdin, so a dispatch without it is a CLI with no
	// instructions — Python renders it at the same point, for the same
	// reason.
	rules, lessons := s.lessonsFor(ctx, task, workdir)
	trail := s.taskComments(ctx, task.ID)
	// The prompt names the route the task runs on.
	prompted := task
	prompted.Model = s.keyOf(ctx, task)
	promptPath, warnings, err := prompt.Write(prompted, s.completedDeps(ctx, task), task.SpecRef, prompt.Options{
		RunID:       s.Opts.RunID,
		StateDir:    s.Opts.StateDir,
		ProjectRoot: workdir,
		SpecRoot:    s.Opts.Cfg.SpecRoot,
		// The invitation names orch_report_finding, which only files when
		// the project opted in; otherwise it would ask for the impossible.
		ReportFindings: s.Opts.Cfg.ReportFindings.Enabled,
		ComposeProject: s.composeProject(task.ID),
		Spec:           specState,
		OperatorNotes:  prompt.OperatorNotes(trail),
		ReviewComments: prompt.ReviewComments(trail),
		TDD:            s.Opts.Cfg.Dispatch.TDD,
		FeedbackFile:   feedbackFileIn(workdir),
		PackageDiff:    s.packageDiff(ctx, task, workdir),
		LastFailure:    s.lastFailure[task.ID],
		Rejected:       s.lastRejection(ctx, task.ID, salvageBranch, workdir),
		Conflict:       s.conflictRetry[task.ID],
		SalvageBranch:  salvageBranch,
		Knowledge:      lessons,
		Rules:          rules,
		Learn:          s.Opts.Cfg.Knowledge.Enabled,
		// The size of an attempt is that of the route that runs it.
		Small:   route.SmallTasks(),
		Section: s.smallTaskSection(ctx, task, route, specState, workdir),
	})
	conflict, lastFailure := s.conflictRetry[task.ID], s.lastFailure[task.ID]
	delete(s.conflictRetry, task.ID)
	delete(s.lastFailure, task.ID)
	if err != nil {
		release()
		s.logger().Error("rendering the prompt failed", "task", task.ID, "err", err)
		s.blockAtDispatch(ctx, task, route, fmt.Sprintf("prompt render failed: %v", err))
		return false, nil
	}
	for _, w := range warnings {
		s.logger().Warn(w, "task", task.ID)
	}
	s.recordLessonsUsed(ctx, task.ID, route.Backend, append(rules, lessons...))

	pin, runner, err := s.acpHandOver(ctx, route, workdir)
	if err != nil {
		release()
		s.logger().Error("acp dispatch refused", "task", task.ID, "err", err)
		s.blockAtDispatch(ctx, task, route, err.Error())
		return false, nil
	}
	runnerPath, closeRunner := "", func() {}
	if runner != nil {
		runnerPath, closeRunner = runner.Path, runner.Close
	}

	d := Dispatch{
		Provider: provider,
		Req: providers.Request{
			TaskID:    task.ID,
			Route:     route,
			Cwd:       workdir,
			SessionID: providers.NewSessionID(),
			BudgetUSD: s.Opts.BudgetUSD,
			Settings:  s.claudeSettings(ctx, task.ID, workdir, route.Backend),
			// The agent reports its task by writing orch.db, outside its
			// worktree: a sandboxed CLI has to be told it may (#387).
			WritableDirs: []string{s.dbDir()},
			ConfigPath:   s.Opts.ConfigPath,
			ACPPin:       pin,
			ACPRunnerDir: runnerPath,
		},
		PromptPath: promptPath,
		LogPath:    LogPathFor(s.Opts.StateDir, task.ID),
		Cwd:        workdir,
		Env:        withEnv(childEnv(os.Environ(), s.Opts.Cwd, s.Opts.ProjectID), s.taskEnv(task.ID)),
		Timeout:    s.timeoutFor(task),
	}

	sr := SpawnRequest{
		Provider:   d.Provider,
		Req:        d.Req,
		PromptPath: d.PromptPath,
		LogPath:    d.LogPath,
		Cwd:        d.Cwd,
		Env:        d.Env,
	}
	if s.Opts.Cfg.Dispatch.Sandbox {
		gitDir, err := s.sandboxLaunch(workdir, promptPath)
		if err != nil {
			closeRunner()
			release()
			s.logger().Error("sandboxed dispatch refused", "task", task.ID, "err", err)
			s.blockAtDispatch(ctx, task, route, err.Error())
			return false, nil
		}
		sr.Sandbox = s.sandboxPolicy(route.Backend, workdir, gitDir, promptPath, runnerPath)
		// Git's housekeeping writes what the agent may not.
		sr.Env = guard.GitConfig(sr.Env, "gc.auto", "0", "maintenance.auto", "false")
		d.Env = sr.Env
	}
	d.BaseCommit, d.StartCommit = s.dispatchCommits(task.ID) // before the agent can move a ref
	d.DepsCommit = s.depsCommit(task.ID)
	d.OriginID, d.OriginLocal = s.dispatchOrigin()
	logFrom := logSize(d.LogPath) // before the child appends to it
	server := serverOf(route)     // as the child finds it
	sp, err := Spawn(ctx, sr)
	if err != nil {
		closeRunner()
		release()
		// A spawn failure is this task's problem, not the run's: block it
		// and carry on, which is what Python does.
		s.logger().Error("spawn failed", "task", task.ID, "err", err)
		s.blockAtDispatch(ctx, task, route, fmt.Sprintf("spawn failed: %v", err))
		return false, nil
	}

	sp.onClose = closeRunner // the runner's folder goes when the child is reaped
	if err := s.Queue.MarkInFlight(task.ID); err != nil {
		s.logger().Error("mark in-flight failed", "task", task.ID, "err", err)
	}
	// And in the database, which is what `orch status` and the dashboard
	// read. Python does this by shelling `scripts/task-start.sh`, which
	// shells straight back into `orch task-status <id> in-progress`; going
	// to the backend directly is the same write without the round trip, and
	// it is the source of truth since F-12.
	//
	// Without it a running agent shows as `todo` to everyone outside this
	// process, and a crashed run leaves no task-level trace to reconcile.
	if s.Backend != nil {
		if err := s.Backend.Transition(ctx, task.ID, model.StatusInProgress,
			dispatchNote+string(route.Backend)+"/"+route.CLIModel); err != nil {
			s.logger().Error("recording in-progress failed", "task", task.ID, "err", err)
		}
	}

	s.inFlight[sp.PID] = &InFlight{
		Task:      task,
		Route:     route,
		Attempt:   attempt,
		Spawned:   sp,
		Lock:      lock,
		StartedAt: sp.StartedAt,
		LogFrom:   logFrom,
		Dispatch:  d,
		Conflict:  conflict,

		LastFailure: lastFailure,
		Server:      server,
	}
	delete(s.deferReasons, task.ID)
	delete(s.radarSeen, task.ID)
	delete(s.approved, task.ID)

	// One supervisor per child, posting to the reaper when it finishes. It
	// starts at once, so a slow database never delays the task's timeout;
	// recorded only holds back its verify_started, which must not land
	// before its own dispatch.
	// Before the dispatch is recorded: what it writes of "the latest attempt"
	// means the one before.
	if s.onStart != nil {
		s.onStart(ctx)
	}

	recorded := make(chan struct{})
	defer close(recorded)
	go s.supervise(sp.PID, task, d, sp, attempt, server, s.serverDowns[task.ID], logFrom, recorded)

	if s.Backend != nil {
		if err := s.Backend.RecordDispatchAndEvent(ctx, s.Opts.RunID, d, sp, attempt); err != nil {
			// The child is already running. Losing its dispatch row costs
			// observability, not correctness, and killing a live agent to
			// keep the database tidy would be the worse trade.
			s.logger().Error("recording the dispatch failed; the child is running anyway",
				"task", task.ID, "pid", sp.PID, "err", err)
		}
	}

	return true, nil
}

// blockAtDispatch gives up on a task that could not be started, in the live
// view AND in the database.
//
// Both, because they are read by different people: the queue decides what
// this run does next, and the row is what `orch status` shows afterwards.
// Marking only the queue — which is what an earlier version of this did —
// leaves a run that gave up on a task while the database still calls it todo.
func (s *Scheduler) blockAtDispatch(ctx context.Context, task model.Task, route model.RouteEntry, reason string) {
	delete(s.approved, task.ID)
	reason = truncateReason(reason)
	if err := s.Queue.MarkBlocked(task.ID); err != nil {
		s.logger().Error("mark blocked failed", "task", task.ID, "err", err)
	}
	if s.Backend == nil {
		return
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventBlock, task.ID,
		string(route.Backend), map[string]any{"reason": reason}); err != nil {
		s.logger().Error("recording the block failed", "task", task.ID, "err", err)
	}
	if err := s.Backend.Transition(ctx, task.ID, model.StatusBlocked, reason); err != nil {
		s.logger().Error("recording blocked failed", "task", task.ID, "err", err)
	}
}

// depsToMerge are the dependencies whose branches the worktree should merge
// in: all of them, less those whose PR is merged (#345).
//
// A merged PR's work is in the base already. After a squash merge, merging
// its branch again conflicts with the squashed commit that holds the same
// changes, and the dependent blocked on it. Git alone cannot see that while
// the branch is still on the remote; the forge can. A lookup that fails keeps
// the dependency: the worktree still skips a branch the base contains or the
// remote has deleted, and a merge it should not have tried is a clear error,
// where a dependency silently left out is an agent missing code.
func (s *Scheduler) depsToMerge(ctx context.Context, task model.Task) []string {
	if s.PRs == nil || s.VCS == nil || len(task.Dependencies) == 0 {
		return task.Dependencies
	}
	out := make([]string, 0, len(task.Dependencies))
	for _, dep := range task.Dependencies {
		url, err := s.PRs.TaskPR(ctx, dep)
		if err != nil {
			s.logger().Warn("reading a dependency's PR; merging its branch if the base lacks it",
				"task", task.ID, "dep", dep, "err", err)
		}
		if url == "" {
			out = append(out, dep)
			continue
		}
		st, err := s.VCS.PRState(url)
		if err != nil && !errors.Is(err, vcs.ErrPRStateUnsupported) {
			s.logger().Warn("reading a dependency's PR state; merging its branch if the base lacks it",
				"task", task.ID, "dep", dep, "pr", url, "err", err)
		}
		if err == nil && st == vcs.PRMerged {
			s.logger().Info("not merging a dependency's branch: its PR is merged, so its work is in the base",
				"task", task.ID, "dep", dep, "pr", url)
			continue
		}
		out = append(out, dep)
	}
	return out
}

// completedDeps are the task's dependencies that are done, for the prompt's
// "what came before" section.
//
// The comment trail is read from the database here, not taken from the queue's
// copy of tasks.json. Two reasons, and the second is the one that decides it:
//
//   - Since F-12 the trail lives in `tasks_runtime.comments_json`. The queue is
//     built from tasks.json, whose `comments` array is whatever was in the file
//     — empty for every project orch has actually run. That is the other half
//     of bug 24.
//   - The dependency most likely finished during THIS run, minutes ago. A
//     snapshot taken when the queue was built would be empty for exactly the
//     summary that matters most.
//
// A read that fails is logged and the dependency still goes in the block with
// no comment: a prompt without one dependency's sentence is worse than the
// same prompt, and far better than no dispatch.
func (s *Scheduler) completedDeps(ctx context.Context, task model.Task) []model.Task {
	var out []model.Task
	for _, id := range task.Dependencies {
		dep, ok := s.Queue.Task(id)
		if !ok {
			continue
		}
		if st, _ := s.Queue.Status(id); st != model.StatusDone {
			continue
		}
		if s.Comments != nil {
			comments, err := s.Comments.TaskComments(ctx, id)
			if err != nil {
				s.logger().Warn("reading a dependency's notes for the prompt",
					"task", task.ID, "dep", id, "err", err)
			} else {
				dep.Comments = comments
			}
		}
		out = append(out, dep)
	}
	return out
}

// operatorNotes are the notes the operator left for this task's agent
// (#356), read at dispatch time: a note written while the task waited, or
// with the stop that ended its last attempt, reaches the next one. A read
// that fails costs the notes, not the dispatch.
// taskWorktree is where task's agent runs. A retry with feedback runs in the
// worktree that holds its earlier work and the feedback file: the one the
// poller rebuilt from a CI retry's PR branch, or the one a failed local
// verify kept. A CI retry whose worktree an earlier attempt tidied away is
// rebuilt again. Create would branch afresh from the base and delete both,
// sending the agent back in blind to redo the task.
//
// The second return is the salvage branch a fresh Create kept the previous
// attempt's unpushed work under, "" otherwise (#620) — a retried or recreated
// worktree never salvages anything of its own, since it is the salvage
// branch's own successor.
func (s *Scheduler) taskWorktree(ctx context.Context, task model.Task) (string, string, error) {
	path, ok := s.retryWorktree[task.ID]
	delete(s.retryWorktree, task.ID)
	if ok && fileExists(path) {
		s.keepCommentsPR(ctx, task.ID)
		return path, "", nil
	}
	if path, ok, err := s.continueWorktree(ctx, task); ok || err != nil {
		return path, "", err
	}
	if s.ciRetryPR[task.ID] != "" {
		path, err := s.Worktree.Recreate(ctx, task.ID)
		return path, "", err
	}
	if path, ok, err := s.owedWorktree(ctx, task); ok || err != nil {
		return path, "", err
	}
	return s.Worktree.Create(ctx, task.ID, s.baseBranch(), s.taskEnv(task.ID), s.depsToMerge(ctx, task)...)
}

// dbDir is the directory holding orch.db: Opts.DBDir, else the state dir,
// where the database lives unless state.sqlite_path moves it.
func (s *Scheduler) dbDir() string {
	if s.Opts.DBDir != "" {
		return s.Opts.DBDir
	}
	return s.Opts.StateDir
}

// feedbackFileIn names the feedback file when workdir has one.
func feedbackFileIn(workdir string) string {
	if fileExists(filepath.Join(workdir, CIFeedbackFile)) {
		return CIFeedbackFile
	}
	return ""
}

// taskComments is this task's trail, where the operator left what the prompt
// carries to its agent.
func (s *Scheduler) taskComments(ctx context.Context, taskID string) []json.RawMessage {
	if s.Comments == nil {
		return nil
	}
	comments, err := s.Comments.TaskComments(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading the operator's notes for the prompt", "task", taskID, "err", err)
		return nil
	}
	return comments
}

// checkBudget consults the guardrail, and fails OPEN.
//
// A gate that cannot read the spend window must not stop a run: Python
// swallows the database error inside the gate and returns zero rows, which
// reads as zero spend and therefore as "go ahead" — the shape of bug 5. Go's
// gate returns the error instead, and the decision to carry on lives here,
// where it can be logged next to the dispatch it is affecting rather than
// disappearing inside the guardrail.
func (s *Scheduler) checkBudget(ctx context.Context, task model.Task, backend string) bool {
	decision, err := s.Budget.CanDispatch(ctx, backend)
	if err != nil {
		s.logger().Warn("budget check failed, dispatching anyway",
			"task", task.ID, "backend", backend, "err", err)
		return true
	}
	if decision.OK {
		// Clear any stale marker so `orch status` shows the fresh state,
		// and end the provider's capped episode: the next cap is news.
		delete(s.deferReasons, task.ID)
		delete(s.budgetNoticed, backend)
		return true
	}

	s.noticeBudget(backend, decision)
	reason := "blocked-by-budget:" + backend
	if s.deferReasons[task.ID] == reason {
		// Still waiting: the event was written when it started, and the
		// refill loop asks again every tick.
		return false
	}
	s.deferReasons[task.ID] = reason
	// Debug, not Info: the operator reads the provider's notice, once,
	// rather than one line per waiting task.
	s.logger().Debug("deferred: over budget",
		"task", task.ID, "backend", backend,
		"reason", decision.Reason, "resets_at", resetAtText(decision.ResetAt))
	if s.Backend != nil {
		extra := map[string]any{"reset_at": resetAtText(decision.ResetAt), "reason": decision.Reason}
		if decision.Fix != "" {
			extra["fix"] = decision.Fix
		}
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventBudgetSkip, task.ID, backend, extra); err != nil {
			s.logger().Error("recording the budget deferral failed", "task", task.ID, "err", err)
		}
	}
	return false
}

// noticeBudget tells the operator a provider is capped — once per capped
// episode, not per task or tick: what is over, when it frees and the fix
// (budget.Notice). An episode ends when the provider dispatches again or
// its announced reset passes.
func (s *Scheduler) noticeBudget(backend string, decision budget.Decision) {
	now := s.now()
	if until, ok := s.budgetNoticed[backend]; ok && (until.IsZero() || now.Before(until)) {
		return
	}
	s.budgetNoticed[backend] = decision.ResetAt
	line := budget.Notice(backend, decision, now)
	if s.Notices == nil {
		s.logger().Warn(line)
		return
	}
	_, _ = fmt.Fprintln(s.Notices, line)
}

// providerOff reports whether backend is turned off, recording the wait once
// per task (a provider_skip event), and fails OPEN like the budget gate: a
// read error dispatches, with a log line.
func (s *Scheduler) providerOff(ctx context.Context, task model.Task, backend string) bool {
	states, err := s.Providers.ProviderStates(ctx)
	if err != nil {
		s.logger().Warn("reading the disabled providers failed, dispatching anyway", "task", task.ID, "backend", backend, "err", err)
		return false
	}
	reason := "provider-disabled:" + backend
	for _, p := range states {
		if p.Backend != backend || !p.Disabled {
			continue
		}
		if s.deferReasons[task.ID] == reason {
			return true
		}
		s.deferReasons[task.ID] = reason
		s.logger().Info("deferred: provider turned off", "task", task.ID, "backend", backend, "reason", p.Reason)
		if s.Backend != nil {
			if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventProviderSkip, task.ID, backend,
				map[string]any{"reason": p.Reason}); err != nil {
				s.logger().Error("recording the provider deferral failed", "task", task.ID, "err", err)
			}
		}
		return true
	}
	if s.deferReasons[task.ID] == reason {
		delete(s.deferReasons, task.ID)
	}
	return false
}

// noteSkip records why a ready task was not dispatched and logs it, at most
// once per (task, reason) — the refill loop revisits the same task every
// tick, and a line per tick would bury the log it belongs in.
func (s *Scheduler) noteSkip(taskID, reason, msg string, args ...any) {
	if s.deferReasons[taskID] == reason {
		return
	}
	s.deferReasons[taskID] = reason
	s.logger().Warn(msg, append([]any{"task", taskID, "reason", reason}, args...)...)
}

func resetAtText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// retryQueueIDs are the tasks the retry queue owns until their backoff
// expires. The ready set must not race it for them.
func (s *Scheduler) retryQueueIDs() map[string]bool {
	if len(s.retryQueue) == 0 {
		return nil
	}
	ids := make(map[string]bool, len(s.retryQueue))
	for _, item := range s.retryQueue {
		ids[item.Task.ID] = true
	}
	return ids
}

func (s *Scheduler) inFlightIDs() map[string]bool {
	ids := make(map[string]bool, len(s.inFlight))
	for _, e := range s.inFlight {
		ids[e.Task.ID] = true
	}
	return ids
}

// baseBranch is what a worktree branches from and what a PR targets.
// Python's default is "main".
func (s *Scheduler) baseBranch() string {
	if s.Opts.BaseBranch == "" {
		return "main"
	}
	return s.Opts.BaseBranch
}

func (s *Scheduler) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// smallTaskSection is the task's own section of its spec, read where the agent
// will run, for the prompt of an attempt on a route that takes small tasks only
// (F28). "" on any other route, when the preflight did not find the section,
// for a ref without an anchor, which names a whole file, and for one that
// leaves the project: that file's text does not go in a prompt. A spec that
// cannot be read costs the section, never the dispatch.
func (s *Scheduler) smallTaskSection(ctx context.Context, task model.Task, route model.RouteEntry, specState prompt.SpecState, workdir string) string {
	file, anchor, _ := strings.Cut(task.SpecRef, "#")
	if !route.SmallTasks() || specState != prompt.SpecUnchecked || strings.TrimSpace(anchor) == "" || !filepath.IsLocal(file) {
		return ""
	}
	specRoot := s.Opts.Cfg.SpecRoot
	if specRoot == "" {
		specRoot = prompt.DefaultSpecRoot
	}
	section, err := project.SpecSection(workdir, specRoot, task.SpecRef, s.promptCheckout(ctx, task.ID, workdir))
	var no *guard.Refused
	if errors.As(err, &no) {
		s.warnRefused(ctx, task.ID, no)
		return ""
	}
	if err != nil {
		s.logger().Warn("reading the task's section of the spec failed; the prompt names the file instead", "task", task.ID, "err", err)
		return ""
	}
	return section
}

// promptCheckout says whose the files of workdir are for taskID's prompt: the
// person's, but for what an earlier attempt changed, against the commit
// recorded for the task; a ref only when none is, as the agent can move one.
// A path the person wrote that leaves the repository is read as they wrote it.
func (s *Scheduler) promptCheckout(ctx context.Context, taskID, workdir string) guard.Checkout {
	base := s.reviewBase(ctx, taskID)
	if base == "" {
		base = project.BaseRef(workdir, s.baseBranch())
	}
	if base == "" {
		base = s.baseBranch()
	}
	return guard.Checkout{Base: base, Own: s.Opts.Cwd, Outside: true}
}

// warnRefused tells the person, in the run's output, of a file a task's
// prompt goes without.
func (s *Scheduler) warnRefused(ctx context.Context, taskID string, no *guard.Refused) {
	if s.Notices == nil {
		s.logger().WarnContext(ctx, no.Error()+"; the prompt goes without it", "task", taskID)
		return
	}
	_, _ = fmt.Fprintf(s.Notices, "warning: %s: %s; the prompt goes without it\n", taskID, no.Error())
}

// PromptPathFor is where a task's rendered prompt goes:
// `<stateDir>/prompts/<id>.txt`, matching Python's layout.
func PromptPathFor(stateDir, taskID string) string {
	return filepath.Join(stateDir, "prompts", taskID+".txt")
}

// startableReady is the ready set less what --max-tasks holds back.
func (s *Scheduler) startableReady(opts ReadyOpts) []model.Task {
	ready := slices.DeleteFunc(s.Queue.Ready(opts), func(t model.Task) bool { return s.held[t.ID] || s.notSmall[t.ID] })
	if !s.capReached() {
		return ready
	}
	out := ready[:0:0]
	for _, t := range ready {
		if s.dispatchedIDs[t.ID] {
			out = append(out, t)
		}
	}
	return out
}
