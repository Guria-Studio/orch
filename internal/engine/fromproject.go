package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/verify"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// ErrNoTasks: the project has no task to run. The CLI words it with the
// planning steps that make some.
var ErrNoTasks = errors.New("no tasks")

// The other reasons a run cannot start that a caller tells apart.
var (
	ErrBootstrap           = errors.New("bootstrap")
	ErrStartRun            = errors.New("starting the run")
	ErrAutoPRNeedsWorktree = errors.New("vcs.auto_pr needs dispatch.worktree_mode: there is no branch to open a PR from")
)

// BaseProblemError is a base branch task worktrees cannot be made from.
type BaseProblemError struct{ Problem string }

func (e *BaseProblemError) Error() string { return "cannot start: " + e.Problem }

// RunOptions is what one run asks for on top of the project's config: `orch
// run`'s flags, and what `orch bench` and `orch knowledge curate` change.
type RunOptions struct {
	Mode Mode
	// MaxTasks starts at most this many tasks; 0 means no limit.
	MaxTasks int
	// Only dispatches only the tasks whose id matches this glob.
	Only string
	// OnlySmall and StopAfter are SchedulerOptions'.
	OnlySmall bool
	StopAfter time.Duration
	// TaskLocks takes a per-task lock, for several instances on one project.
	TaskLocks bool
	// WorktreeMode turns on dispatch.worktree_mode for this run.
	WorktreeMode bool
	// NoPush skips pushing task branches.
	NoPush bool
	// RunID names the run; empty means a fresh session id.
	RunID string
	// Isolated is `orch bench`'s run: no worktrees, no pushes, no PRs, no
	// CI polling and no notifications, whatever the project's config says.
	Isolated bool
	// Tasks, when set, is the whole DAG instead of tasks.json, which is then
	// neither read nor reloaded: `orch knowledge curate`'s one task (#452).
	Tasks []model.Task
	// Verifier, when set, is the only gate a task's work passes before it is
	// published, whatever verify.enabled says: curate's scope check.
	Verifier Verifier
	// In and Out are the terminal the semi-mode gate asks on.
	In  io.Reader
	Out io.Writer
	// Stderr takes the run's notes and warnings; nil is os.Stderr.
	Stderr io.Writer
}

// ProjectRun is a run wired from an opened project (#550): FromProject builds
// it, the caller may print what it likes about it, and Start runs it.
type ProjectRun struct {
	Project *project.Project
	// Tasks is the DAG the run walks, as defined (statuses are the Queue's).
	Tasks []model.Task
	// Queue starts from the database's statuses.
	Queue *TaskQueue
	// Router is model_router.yaml, empty when it does not load.
	Router router.Router
	RunID  string
	// Notifier posts to the configured webhooks: a no-op without any, and
	// always on an isolated run.
	Notifier *notify.Notifier
	// Wrap, when set before Start, gives what the scheduler announces to in
	// place of the Notifier it is given.
	Wrap func(Notifier) Notifier

	opts         RunOptions
	stderr       io.Writer
	notifyCfg    config.Config
	worktreeMode bool
	autoPR       bool
	localMerge   bool
	noPush       bool

	// now and sleep replace the loop's clock in tests; nil is the real one.
	now   func() time.Time
	sleep func(time.Duration)
}

// FromProject wires a run of p: it seeds the database with the DAG, starts
// the queue from the database's statuses, and settles how the work is
// isolated and published (worktrees, pushes, PRs) from the config and opts.
// It refuses a worktree run whose base branch has no commit to branch from.
// Nothing is dispatched and no run is recorded until Start.
func FromProject(ctx context.Context, p *project.Project, opts RunOptions) (*ProjectRun, error) {
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	paths, cfg := p.Paths, p.Config

	tasks := opts.Tasks
	if tasks == nil {
		// Tolerant, as `orch status` is: a tasks.json that does not load
		// has no tasks to run.
		if tf, err := project.Definitions(paths.TasksJSON()); err == nil {
			tasks = tf.Tasks
		}
	}
	if len(tasks) == 0 {
		return nil, ErrNoTasks
	}
	if err := p.Backend.Bootstrap(ctx, tasks); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBootstrap, err)
	}

	queue, err := NewTaskQueue(tasks)
	if err != nil {
		return nil, err
	}
	// The database owns runtime status since F-12, so the queue starts from
	// what it says rather than from tasks.json's seed.
	if runtime, rerr := project.Statuses(ctx, p.Backend); rerr != nil {
		_, _ = fmt.Fprintf(stderr, "reading task status; starting from tasks.json: %v\n", rerr)
	} else {
		queue.Hydrate(runtime)
	}

	r := &ProjectRun{Project: p, Tasks: tasks, Queue: queue, opts: opts, stderr: stderr, noPush: opts.NoPush}
	r.worktreeMode = (opts.WorktreeMode || cfg.Dispatch.WorktreeMode) && !opts.Isolated
	r.autoPR = cfg.VCS.AutoPR && !opts.Isolated
	// vcs.provider: local (#455): each finished task is squash-merged into
	// the base here; nothing is pushed and no PR is opened.
	r.localMerge = r.worktreeMode && cfg.VCS.Provider == config.VCSProviderLocal
	if r.worktreeMode {
		if problem := worktree.BaseProblem(paths.Root, cfg.Dispatch.BaseBranch); problem != "" {
			return nil, &BaseProblemError{problem}
		}
		if r.localMerge {
			r.noPush, r.autoPR = true, false
		}
		// A repository with no remote has nowhere to push or open a PR
		// (#376): the work stays on local branches, as doctor's vcs.remote
		// says, instead of every task blocking on a push that cannot work.
		if !worktree.HasRemote(paths.Root) {
			r.noPush = true
			if r.autoPR {
				r.autoPR = false
				_, _ = fmt.Fprintln(stderr, "note: this repository has no git remote — each task's work stays on its local orch/<task-id> branch, with no push and no pull request.")
			}
		}
	}

	// A broken or missing router degrades to no routes, as `orch status`
	// does, rather than stopping the run here.
	r.Router = router.Router{}
	if rtr, err := router.Load(paths.RouterYAML()); err == nil {
		r.Router = rtr
	}
	r.RunID = opts.RunID
	if r.RunID == "" {
		r.RunID = providers.NewSessionID()
	}
	// Built unconditionally: with no webhook configured it is a working
	// no-op, so the engine never has to ask whether the operator wanted
	// notifications.
	r.notifyCfg = cfg
	if opts.Isolated {
		r.notifyCfg.Notifications.SlackWebhook, r.notifyCfg.Notifications.DiscordWebhook = "", ""
	}
	r.Notifier = NewNotifier(r.notifyCfg)
	return r, nil
}

// Start records the run, wires its scheduler and loop over the project's
// backend, and walks the DAG to the end. code is the loop's exit code.
func (r *ProjectRun) Start(ctx context.Context) (code int, err error) {
	opts := r.opts
	paths, cfg, backend := r.Project.Paths, r.Project.Config, r.Project.Backend
	// Before the run is recorded, whose row would never end. Python's main()
	// builds the provider only when BOTH are on, for the good reason that
	// there is no branch to open a PR from without a worktree.
	if r.autoPR && !r.worktreeMode {
		return 0, ErrAutoPRNeedsWorktree
	}
	if err := backend.StartRun(ctx, r.RunID, string(opts.Mode)); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrStartRun, err)
	}
	// Best effort: without it the run panel counts the whole project.
	if opts.OnlySmall || opts.StopAfter > 0 {
		if err := NewStateRecorder(backend).AppendEngineEvent(ctx, r.RunID, EventRunStarted, "", "",
			map[string]any{"only_small": opts.OnlySmall, "stop_after_s": int(opts.StopAfter.Seconds())}); err != nil {
			slog.Warn("could not record the run_started event", "err", err)
		}
	}

	scheduler := NewScheduler(r.Queue, r.Router, SchedulerOptions{
		Mode:              opts.Mode,
		GlobalMax:         cfg.Concurrency.GlobalMax,
		PerProvider:       cfg.Concurrency.PerProvider,
		TimeoutMultiplier: cfg.DefaultTimeoutMult,
		Cfg:               cfg,
		UseTaskLocks:      opts.TaskLocks,
		WorktreeMode:      r.worktreeMode,
		BaseBranch:        cfg.Dispatch.BaseBranch,
		AutoPR:            r.autoPR,
		LocalMerge:        r.localMerge,
		ConflictRetries:   conflictRetries(cfg),
		Only:              opts.Only,
		MaxTasks:          opts.MaxTasks,
		OnlySmall:         opts.OnlySmall,
		StopAfter:         opts.StopAfter,
		StateDir:          paths.StateDir(),
		DBDir:             filepath.Dir(paths.SQLitePath(cfg)),
		Cwd:               paths.Root,
		ProjectID:         paths.ID,
		ConfigPath:        paths.ConfigYAML,
		RunID:             r.RunID,
		BudgetUSD:         perDispatchCap(cfg),
	})
	scheduler.Backend = NewStateRecorder(backend)
	// The same adapter, named separately because it answers a different
	// question: what a finished dependency reported, for the prompt's
	// context block.
	scheduler.Comments = NewStateRecorder(backend)
	// And a dependency's PR, so one already merged is not merged into its
	// dependent's worktree a second time (#345).
	scheduler.PRs = NewStateRecorder(backend)
	// What `orch provider disable` turned off, read every tick so a switch
	// flipped mid-run takes effect without a restart.
	scheduler.Providers = backend
	// The search index the prompt's project knowledge is ranked with (#451).
	if kr, ok := backend.(knowledge.Ranker); ok && cfg.Knowledge.Enabled {
		scheduler.Knowledge = kr
	}
	scheduler.Notify = r.Notifier
	if r.Wrap != nil {
		scheduler.Notify = r.Wrap(r.Notifier)
	}
	if opts.Mode == ModeSemi {
		scheduler.Gate = TerminalGate{In: opts.In, Out: opts.Out}
	}
	// One gate, shared: the scheduler asks it per dispatch, the loop whether
	// every provider is capped, and the verify's review whether its reviewer
	// may run (#470). Building two would read the same window twice and let
	// them disagree inside a single tick.
	budgetGate := NewBudgetGate(paths, cfg, backend, r.stderr)
	// Worktree isolation, and the auto-PR + CI chain that rides on it. All
	// three are off unless the project asked: a project with worktree_mode
	// off runs exactly as it did before, in its own root.
	var wtManager WorktreeManager
	if r.worktreeMode {
		wm := worktree.NewManager(paths.Root, !r.noPush)
		wm.Setup = cfg.Dispatch.WorktreeSetup
		wm.Sandboxed = cfg.Dispatch.Sandbox
		wm.ApprovedOrigin = approvedOrigin(paths.Root)
		wtManager = NewWorktreeManager(wm)
		scheduler.Worktree = wtManager
		if opts.Verifier != nil {
			scheduler.Verifier = opts.Verifier
		} else if cfg.Verify.Enabled {
			scheduler.Verifier = verify.Verifier{Sandboxed: cfg.Dispatch.Sandbox, Root: paths.Root, Cfg: cfg.Verify, Base: cfg.Dispatch.BaseBranch, E2EVideo: cfg.Evidence.Video, RequireTests: cfg.Dispatch.TDD, Rules: cfg.Knowledge.Enabled, SpecRoot: cfg.SpecRoot,
				Once: OneShot{State: backend, Gate: budgetGate}, Off: providerTurnedOff(backend),
				Protected: cfg.Guard.ProtectedPaths, Approved: ocrApproval(paths.Root, r.stderr),
				Judge: judgeSetup(paths.Root, cfg.Verify.Judge, budgetGate, r.stderr)}
		}
	} else if cfg.Verify.Enabled {
		_, _ = fmt.Fprintln(r.stderr, "note: verify.enabled needs dispatch.worktree_mode; the work is not verified before it is published")
	}

	// With no PR, nothing carries a `Closes` keyword to GitHub: the last
	// task of an imported issue to land closes it through gh (#525).
	if r.localMerge {
		scheduler.Issues = vcs.NewGitHubProvider()
	}

	var provider vcs.Provider
	if r.autoPR {
		provider = vcs.NewProvider(vcs.Config{
			Provider: cfg.VCS.Provider,
			Host:     cfg.VCS.Host,
		})
		scheduler.VCS = provider
		scheduler.CIRecorder = backend
		scheduler.OpenPRs = backend
	}

	runner := NewRunner(scheduler)
	if r.now != nil {
		runner.now, runner.sleep, scheduler.now = r.now, r.sleep, r.now
	}
	// Resume: the same backend answers which dispatches a previous run left
	// behind, so a crashed orch's rows do not hold tasks in-progress forever.
	runner.Dispatches = backend
	runner.Attempts = backend
	// And adopts statuses a person or a failed write changed in the
	// database while this run held another view (#255).
	runner.Statuses = StateRecorder{Backend: backend}
	// And acts on the operator's stop requests (#356).
	runner.Requests = backend
	// And takes tasks.json again when it changes (v0.22): a task added or
	// edited — by `orch task add|edit`, the dashboard or a hand edit — joins
	// this run. Checked by modification time, so an unchanged file costs a
	// stat per tick.
	if opts.Tasks == nil {
		runner.ReloadTasks = reloadTasks(paths.TasksJSON(), backend)
	}

	// The CI poller only has something to watch when a PR can exist.
	if provider != nil {
		runner.CI = &CIPoller{
			Provider:        provider,
			Backend:         backend,
			Worktree:        wtManager,
			PollInterval:    time.Duration(cfg.VCS.CIPollIntervalS) * time.Second,
			MaxRetries:      cfg.VCS.CIMaxRetries,
			CIMaxAttempts:   cfg.Retry.CIFailed.MaxAttempts,
			CIBackoff:       time.Duration(cfg.Retry.CIFailed.Backoff(0) * float64(time.Second)),
			ConflictRetries: conflictRetries(cfg),
			AutoMerge:       cfg.GitHub.AutoMerge,
			// Python's `gh pr merge --squash --auto`. Without a method gh
			// refuses to merge non-interactively (#232).
			Squash:           true,
			MergeWhenPassing: true,
			MergeQueue:       cfg.MergeQueue.Enabled,
			Reverify:         cfg.MergeQueue.Reverify,
		}
		if q, ok := backend.(MergeQueueStore); ok {
			runner.CI.Queue = q
		}
		if cfg.MergeQueue.Enabled && !cfg.GitHub.AutoMerge {
			slog.Warn("merge_queue.enabled is on but github.auto_merge is off: orch merges nothing, so there is no queue")
		}
	}
	if budgetGate != nil {
		scheduler.Budget = budgetGate
		scheduler.Notices = r.stderr
		runner.Budget = budgetGate
		runner.Alerts = newBudgetAlerts(r.notifyCfg, r.Notifier, budgetGate, backend, r.RunID)
	}
	runner.Progress = r.progressReporter(scheduler, budgetGate)
	return runner.Run(ctx)
}

// progressReporter is the periodic progress report (#625), nil on a run that
// is not the project's own: `orch bench`'s isolated copy and curate's one
// task. Built whatever notifications.progress says, off included, so turning
// it on in config.yaml reaches a run that started with it off. Its reads go
// through the run's own project, on the loop's goroutine.
func (r *ProjectRun) progressReporter(s *Scheduler, gate *budget.Gate) *ProgressReporter {
	if r.opts.Isolated || r.opts.Tasks != nil {
		return nil
	}
	paths := r.Project.Paths
	var usage BudgetUsage
	if gate != nil {
		usage = gate
	}
	out := r.opts.Out
	if out == nil {
		out = os.Stdout
	}
	return &ProgressReporter{
		Settings: r.Project.Config.Notifications.Progress,
		Reload:   reloadProgress(paths.ConfigYAML, paths.Root),
		Build: func(ctx context.Context, now time.Time) (notify.Progress, error) {
			// The queue's tasks: tasks.json as this run last took it.
			scope := ProgressScope{Only: r.opts.Only, MaxTasks: r.opts.MaxTasks, OnlySmall: r.opts.OnlySmall, Started: s.dispatchedIDs}
			p, err := ProgressOf(ctx, r.Project, s.Queue.AllTasks(), scope, usage, now)
			if r.opts.TaskLocks {
				// Other instances report on the same project; the ETA is this one's.
				p.Run = r.RunID[:min(8, len(r.RunID))]
			}
			return p, err
		},
		Notify: r.Notifier,
		Out:    out,
	}
}

// tasksSeeder is the slice of the backend a reload needs.
type tasksSeeder interface {
	Bootstrap(ctx context.Context, tasks []model.Task) error
}

// reloadTasks is the loop's ReloadTasks over tasksJSON: nothing while the
// file's modification time stands still; its tasks, seeded into the
// database, once it moves. The clock starts when it is built.
func reloadTasks(tasksJSON string, backend tasksSeeder) func(ctx context.Context) ([]model.Task, bool, error) {
	tasksMod := fileModTime(tasksJSON)
	return func(ctx context.Context) ([]model.Task, bool, error) {
		mod := fileModTime(tasksJSON)
		if mod.Equal(tasksMod) {
			return nil, false, nil
		}
		// Before reading: a file broken mid-edit is reported once, and read
		// again when it next changes.
		tasksMod = mod
		tf, err := project.Definitions(tasksJSON)
		if err != nil {
			return nil, false, err
		}
		if err := backend.Bootstrap(ctx, tf.Tasks); err != nil {
			return nil, false, err
		}
		return tf.Tasks, true, nil
	}
}

// NewNotifier is the webhooks cfg names, a working no-op when it names none.
func NewNotifier(cfg config.Config) *notify.Notifier {
	return notify.New(
		cfg.Notifications.SlackWebhook,
		cfg.Notifications.DiscordWebhook,
		float64(cfg.Notifications.TimeoutS),
	)
}

// NewBudgetGate loads the provider guardrails, or returns nil when the
// project has none — which is every project that never opted in, and is why
// a missing budgets.yaml is not an error.
//
// Read failures are reported on warn and treated as "no gate" rather than
// failing the run: a guardrail that cannot be loaded must not be able to
// stop work, the same fail-open the per-dispatch check takes when the window
// is unreadable. The path is budget.ResolvePath's, the one doctor and the
// dashboard read too.
func NewBudgetGate(paths config.Paths, cfg config.Config, spend budget.SpendReader, warn io.Writer) *budget.Gate {
	path := budget.ResolvePath(paths.Root, paths.ConfigYAML, cfg.BudgetsConfig)
	if path == "" {
		return nil
	}
	bcfg, err := budget.LoadConfig(path, cfg.BudgetsPreset)
	if err != nil {
		_, _ = fmt.Fprintf(warn, "budget guardrails disabled: %v\n", err)
		return nil
	}
	if bcfg == nil {
		return nil
	}
	bcfg.UnreportedDispatchTokens = cfg.TypicalDispatchToken
	return budget.NewGate(spend, bcfg)
}

// perDispatchCap is budget.per_dispatch_usd as the per-attempt cap claude
// receives as `--max-budget-usd` — only when the project wrote the key. The
// default 5.0 keeps its older meaning (it limits the attempt-3 escalation) and
// caps nothing by itself. nil (no flag) when unwritten, zero or less.
func perDispatchCap(cfg config.Config) *float64 {
	if !cfg.Budget.PerDispatchExplicit || cfg.Budget.PerDispatchUSD <= 0 {
		return nil
	}
	v := cfg.Budget.PerDispatchUSD
	return &v
}

// newBudgetAlerts builds the budget-window alerts, or nil when they would
// have nowhere to go: notifications.budget_alerts off, or no webhook set.
func newBudgetAlerts(cfg config.Config, notifier *notify.Notifier, usage BudgetUsage,
	events AlertEvents, runID string) *BudgetAlerts {
	if !cfg.Notifications.BudgetAlerts || !notifier.Enabled() {
		return nil
	}
	return &BudgetAlerts{
		Usage:  usage,
		Notify: notifier,
		Events: events,
		RunID:  runID,
		Pct:    cfg.Notifications.BudgetAlertPct,
	}
}

// fileModTime is path's modification time, zero when it cannot be read.
func fileModTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// conflictRetries is retry.conflict.max_attempts as written (#438). A config
// without it is off, so upgrading never starts pushing to PRs and paying for
// agents unasked; `orch init` and `orch start` write 1 into a new project.
func conflictRetries(cfg config.Config) int {
	return cfg.Retry.Conflict.Attempts(0)
}

// ocrApproval answers the verify whether this person approved Open Code Review
// for the project at root, read at every question. nil, which approves
// nothing, when there is no home to hold the answer.
func ocrApproval(root string, warnings io.Writer) func(context.Context, string, string) bool {
	path, err := approvals.Path()
	if err != nil {
		_, _ = fmt.Fprintln(warnings, "note:", err)
		return nil
	}
	return approvals.NewReader(path, root, func(msg string) { _, _ = fmt.Fprintln(warnings, "note:", msg) }).OCR
}

// approvedOrigin is the local origin the person approved for root, "" when
// there is none or the file cannot be read: it then approves nothing.
func approvedOrigin(root string) string {
	path, err := approvals.Path()
	if err != nil {
		return ""
	}
	key, err := approvals.ProjectKey(root)
	if err != nil || approvals.Outside(path, key) != nil {
		return ""
	}
	file, err := approvals.Load(path)
	if err != nil {
		return ""
	}
	return file.Origins[key].ID
}
