package engine

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sort"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// ProgressReporter sends the periodic progress report of a live run
// (notifications.progress, #625): every EveryMin minutes, to the webhooks
// through the Notifier and to the run's output. A heartbeat — sent even when
// nothing changed, unless OnlyOnChange — because silence reads the same as a
// dead orch. Checked every tick of the loop, so it stops when the run does.
//
// Every failure is logged and swallowed, like the budget alerts: a report
// that cannot be built or sent never reaches the dispatch loop.
type ProgressReporter struct {
	// Settings is notifications.progress as the loop last read it.
	Settings config.ProgressReport
	// Reload returns notifications.progress when config.yaml changed since
	// it last looked, and whether it did, so `orch notify progress off`
	// reaches a running loop. Nil never reloads.
	Reload func() (config.ProgressReport, bool, error)
	// Build reads the project for one report.
	Build func(ctx context.Context, now time.Time) (notify.Progress, error)
	// Notify is where the report goes besides Out. Nil sends nowhere.
	Notify Notifier
	// Out is the run's output. Nil prints nothing.
	Out io.Writer
	Log *slog.Logger

	// since is when the current interval started: the last report, or the
	// moment the report was (re)enabled. Zero while it is off.
	since time.Time
	// lastKey is the Key of the last report a channel took, for OnlyOnChange.
	lastKey string
}

// Check sends a report when one is due. now is the loop's clock.
func (p *ProgressReporter) Check(ctx context.Context, now time.Time) {
	if p == nil || p.Build == nil {
		return
	}
	p.reload()
	if !p.Settings.Enabled {
		p.since = time.Time{}
		return
	}
	if p.since.IsZero() {
		// Turned on (or the run started): the first report is an interval
		// away, not on this tick.
		p.since = now
		return
	}
	every := time.Duration(max(p.Settings.EveryMin, config.MinProgressEveryMin)) * time.Minute
	if now.Sub(p.since) < every {
		return
	}
	p.since = now

	progress, err := p.Build(ctx, now)
	if err != nil {
		p.logger().Warn("progress report: reading the project failed; skipping this one", "err", err)
		return
	}
	key := progress.Key()
	if p.Settings.OnlyOnChange && key == p.lastKey {
		return
	}
	text := notify.ProgressText(progress)
	if p.Out != nil {
		// The run's output, best effort: a closed terminal is not a reason
		// to skip the channel.
		_, _ = io.WriteString(p.Out, text)
	}
	if p.Notify == nil || p.Notify.Progress(ctx, progress) {
		p.lastKey = key
	}
}

// reload takes notifications.progress again when config.yaml changed. A file
// that does not load, is empty or is gone keeps the value the run had: a
// half-finished edit must not turn the report on or off.
func (p *ProgressReporter) reload() {
	if p.Reload == nil {
		return
	}
	settings, changed, err := p.Reload()
	if err != nil {
		p.logger().Warn("config.yaml changed but could not be read; keeping notifications.progress as it was", "err", err)
		return
	}
	if !changed || settings == p.Settings {
		return
	}
	p.logger().Info("notifications.progress changed; this run follows it",
		"enabled", settings.Enabled, "every_min", settings.EveryMin, "only_on_change", settings.OnlyOnChange)
	if settings.EveryMin != p.Settings.EveryMin && !p.since.IsZero() {
		// A new interval counts from now, not from the old one's start.
		p.since = time.Time{}
	}
	p.Settings = settings
}

func (p *ProgressReporter) logger() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

// reloadProgress is the loop's view of notifications.progress in
// configYAML: nothing while the file's modification time stands still, its
// value once it moves. Only that block is taken; the rest of a run's config
// is fixed when it starts. The first call always reads: the run loaded its
// config well before its loop started, and an off written in between counts.
func reloadProgress(configYAML, root string) func() (config.ProgressReport, bool, error) {
	var mod time.Time
	return func() (config.ProgressReport, bool, error) {
		// Not a file yet, or cut to nothing: a save under way, or a project
		// with no config.yaml, which started on the defaults it would give.
		info, err := os.Stat(configYAML)
		if err != nil || info.Size() == 0 || info.ModTime().Equal(mod) {
			return config.ProgressReport{}, false, nil
		}
		// Before reading, as reloadTasks: a broken file is reported once.
		mod = info.ModTime()
		res, err := config.Load(configYAML, root)
		if err != nil {
			return config.ProgressReport{}, false, err
		}
		return res.Config.Notifications.Progress, true, nil
	}
}

// ProgressScope is the part of the project a run may still work on, which
// its ETA is about.
type ProgressScope struct {
	// Only, MaxTasks and OnlySmall are the run's flags.
	Only      string
	MaxTasks  int
	OnlySmall bool
	// Started is the tasks this run has dispatched at least once, which is
	// what MaxTasks bounds.
	Started map[string]bool
}

// remaining is what the run may still work on, for the estimate: the tasks,
// and how many of them at most (0 is no limit). MaxTasks bounds the tasks a
// run starts, so what is left of it is the starts not used yet plus the tasks
// under way or waiting on a retry, and it goes down as they finish.
func (sc ProgressScope) remaining(tasks []model.Task) ([]model.Task, int) {
	if sc.MaxTasks <= 0 {
		return tasks, 0
	}
	var startable []model.Task
	underWay := 0
	for _, t := range tasks {
		if t.Status == model.StatusTodo && !sc.Started[t.ID] {
			continue // a new start
		}
		startable = append(startable, t)
		if (t.Status == model.StatusTodo || t.Status == model.StatusInProgress) && (sc.Only == "" || matchGlob(sc.Only, t.ID)) {
			underWay++
		}
	}
	starts := sc.MaxTasks - len(sc.Started)
	if starts <= 0 {
		// Not a limit of 0, which would be none: only what is under way.
		return startable, 0
	}
	return tasks, starts + underWay
}

// ProgressOf is one progress report's figures for tasks, the run's DAG: the
// database's statuses counted as `orch status` counts them
// (project.CountStatuses), the spend priced as it prices it, the ETA of
// `orch estimate` for what is left of the run (scope), and each
// provider's budget window when usage is not nil. An ETA or a budget that
// cannot be read is left out rather than failing the report.
func ProgressOf(ctx context.Context, p *project.Project, tasks []model.Task, scope ProgressScope, usage BudgetUsage, now time.Time) (notify.Progress, error) {
	hydrated, err := project.Hydrate(ctx, p.Backend, tasks)
	if err != nil {
		return notify.Progress{}, err
	}
	statuses := make([]model.Status, len(hydrated))
	for i, t := range hydrated {
		statuses[i] = t.Status
	}
	counts := project.CountStatuses(statuses)
	out := notify.Progress{Done: counts.By[model.StatusDone], Total: counts.Total}
	for _, t := range hydrated {
		switch t.Status {
		case model.StatusInProgress:
			out.Running = append(out.Running, t.ID)
		case model.StatusBlocked:
			out.Blocked = append(out.Blocked, notify.BlockedTask{ID: t.ID, Reason: project.BlockReason(t.Comments)})
		}
	}

	spend, err := p.SpendSum(ctx)
	if err != nil {
		return notify.Progress{}, err
	}
	out.SpendUSD, out.EstimatedUSD = spend.Reported, spend.Estimated

	left, maxTasks := scope.remaining(hydrated)
	estimateLeft := p.EstimateTasks
	if scope.OnlySmall {
		estimateLeft = p.EstimateSmallTasks
	}
	if e, err := estimateLeft(ctx, left, scope.Only, maxTasks, elapsed(ctx, p, now)); err == nil {
		out.HasETA = true
		out.Overdue = len(e.Tasks) > 0 && e.WallS == 0
		out.ETA = time.Duration(e.WallS * float64(time.Second))
		out.ETAConfidence = e.Confidence
	}

	if usage != nil {
		// Like the ETA, the budget line is left out rather than the report.
		if snap, err := usage.Snapshot(ctx); err != nil {
			slog.Warn("progress report: reading the budget windows failed; leaving the budget out", "err", err)
		} else {
			out.Budget = progressBudget(snap)
		}
	}
	return out, nil
}

// elapsed is how many seconds each task in progress has been so, its CI wait
// included. One that cannot be read counts as just started.
func elapsed(ctx context.Context, p *project.Project, now time.Time) map[string]float64 {
	rows, err := p.Backend.Tasks(ctx, state.TaskFilter{Statuses: []model.Status{model.StatusInProgress}})
	if err != nil {
		slog.Warn("progress report: reading when the running tasks started failed; the ETA counts them whole", "err", err)
		return nil
	}
	out := make(map[string]float64, len(rows))
	for _, row := range rows {
		if at, ok := state.ParseTS(row.StartedAt); ok {
			out[row.ID] = max(0, now.Sub(at).Seconds())
		}
	}
	return out
}

// progressBudget is each provider's window as the report words it, sorted by
// provider. The share is of the cap, the point where the gate starts
// deferring: of the plan's own windows for a `source: provider` budget its
// CLI has reported on, and of the project's token window otherwise.
func progressBudget(snap map[string]budget.ProviderSnapshot) []notify.ProviderBudget {
	providers := make([]string, 0, len(snap))
	for name := range snap {
		providers = append(providers, name)
	}
	sort.Strings(providers)
	var out []notify.ProviderBudget
	for _, name := range providers {
		w := snap[name]
		capTokens := float64(w.TokenBudget) * w.ThresholdPct / 100
		if capTokens <= 0 && !w.Capped {
			continue
		}
		row := notify.ProviderBudget{Provider: name, Capped: w.Capped}
		switch {
		case len(w.ProviderWindows) > 0 && w.ThresholdPct > 0:
			row.PctOfCap = w.UsagePct / w.ThresholdPct * 100
		case capTokens > 0:
			row.PctOfCap = float64(w.TokensUsed) / capTokens * 100
		}
		out = append(out, row)
	}
	return out
}
