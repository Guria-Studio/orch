package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/receipt"
)

// projectJSON is `status --json`'s `project` object.
type projectJSON struct {
	ProjectID   string `json:"project_id"`
	ProjectRoot string `json:"project_root"`
	Backend     string `json:"backend"`
	StateDir    string `json:"state_dir"`
}

// costJSON is `status --json`'s `cost` object.
//
// Both totals keep Python's exact int-vs-float shape, a real CPython quirk
// worth spelling out since it looks like a bug: `project_total_usd` is
// `round(sum(cost_by_task.values()), 4)`, and Python's `sum()` over an
// EMPTY sequence is the int `0` — but a non-empty list of floats sums to a
// float even when every term is zero. Same story for `filtered_total_usd`,
// summed over the filtered rows. So each field is "0" (no decimal point)
// exactly when there is nothing to sum (no spend at all / an empty
// filtered set), and a real decimal otherwise — never "0" once there is
// at least one dollar amount behind it, even a $0.00 one.
//
// The two *_estimated_usd fields (#578) follow the same shape rule and are
// never part of the totals beside them: they are what pricing.yaml puts on
// the rows no CLI billed (a codex or opencode subscription), the figure the
// dashboard's Usage page adds in.
type costJSON struct {
	ProjectTotalUSD      json.RawMessage `json:"project_total_usd"`
	FilteredTotalUSD     json.RawMessage `json:"filtered_total_usd"`
	ProjectEstimatedUSD  json.RawMessage `json:"project_estimated_usd"`
	FilteredEstimatedUSD json.RawMessage `json:"filtered_estimated_usd"`
}

func costFor(costByTask map[string]pricing.Sum, filtered pricing.Sum, filteredCount int) costJSON {
	out := costJSON{
		ProjectTotalUSD: json.RawMessage("0"), FilteredTotalUSD: json.RawMessage("0"),
		ProjectEstimatedUSD: json.RawMessage("0"), FilteredEstimatedUSD: json.RawMessage("0"),
	}
	if len(costByTask) > 0 {
		var project pricing.Sum
		for _, v := range costByTask {
			project.Reported += v.Reported
			project.Estimated += v.Estimated
		}
		out.ProjectTotalUSD = formatPyFloat(round4(project.Reported))
		out.ProjectEstimatedUSD = formatPyFloat(round4(project.Estimated))
	}
	if filteredCount > 0 {
		out.FilteredTotalUSD = formatPyFloat(round4(filtered.Reported))
		out.FilteredEstimatedUSD = formatPyFloat(round4(filtered.Estimated))
	}
	return out
}

// runJSON is `status --json`'s `latest_run` object.
//
// Partial parity: Python's dict (`list_runs`, orchestrator/state/
// sqlite_backend.py) also has run_file/events_file — paths into the
// file-backend layout, which doesn't exist in Go (ADR-G4), so they are
// deliberately dropped rather than faked. Everything else Backend.Run
// carries is included, in Python's field order — completed_count/
// blocked_count/deferred_count landed in state.Run via #130. See
// go-migration-notes.md.
type runJSON struct {
	RunID          string `json:"run_id"`
	StartedAt      string `json:"started_at"`
	UpdatedAt      string `json:"updated_at"`
	Mode           string `json:"mode"`
	Status         string `json:"status"`
	ParentPID      int    `json:"parent_pid"`
	InFlightCount  int    `json:"in_flight_count"`
	CompletedCount int    `json:"completed_count"`
	BlockedCount   int    `json:"blocked_count"`
	DeferredCount  int    `json:"deferred_count"`
}

func toRunJSON(r project.Run) runJSON {
	return runJSON{
		RunID: r.RunID, StartedAt: r.StartedAt, UpdatedAt: r.UpdatedAt,
		Mode: r.Mode, Status: r.Status, ParentPID: r.ParentPID,
		InFlightCount:  r.InFlight,
		CompletedCount: r.CompletedCount,
		BlockedCount:   r.BlockedCount,
		DeferredCount:  r.DeferredCount,
	}
}

type filtersJSON struct {
	Only   *string  `json:"only"`
	Status []string `json:"status"`
}

// statusSnapshot is the full `status --json` payload — `build_status_
// snapshot`'s return dict (orchestrator/observability.py), field for field.
type statusSnapshot struct {
	Project   projectJSON   `json:"project"`
	Totals    *orderedCount `json:"totals"`
	Cost      costJSON      `json:"cost"`
	LatestRun any           `json:"latest_run"`
	Tasks     []statusRow   `json:"tasks"`
	Filters   filtersJSON   `json:"filters"`
}

// buildSnapshot is shared by `status` and `tasks` (Python: the latter reuses
// build_status_snapshot then trims columns). only/statusFilter are applied
// AFTER totals are computed, so `--only`/`--status` narrow the tasks shown
// without lying about the project's real totals.
func buildSnapshot(ctx context.Context, paths config.Paths, backend project.Backend, tasks []model.Task, only string, statusFilter map[string]bool) (statusSnapshot, error) {
	if err := backend.Bootstrap(ctx, tasks); err != nil {
		return statusSnapshot{}, fmt.Errorf("bootstrap: %w", err)
	}

	rtr := loadRouterTolerant(paths)
	costByTask, err := computeCostByTask(ctx, backend, pricing.Load(paths.Root))
	if err != nil {
		return statusSnapshot{}, err
	}

	all, err := buildStatusRows(ctx, backend, paths.ID, tasks, rtr, costByTask)
	if err != nil {
		return statusSnapshot{}, err
	}

	for i := range all {
		// Unreadable evidence is said, not fatal: status is the quick check.
		m, err := evidence.Read(paths.StateDir(), all[i].ID)
		if err != nil {
			slog.Warn("status: reading a task's evidence failed", "task", all[i].ID, "err", err)
		}
		all[i].Evidence = m
	}

	// The same count the progress report sends (#625).
	statuses := make([]model.Status, len(all))
	for i, r := range all {
		statuses[i] = r.Status
	}
	counts := project.CountStatuses(statuses)
	totals := newOrderedCount()
	for _, st := range counts.Order {
		totals.Add(string(st), counts.By[st])
	}
	totals.Add("_total", counts.Total)

	filtered := make([]statusRow, 0, len(all))
	var filteredSum pricing.Sum
	for _, r := range all {
		if only != "" {
			ok, err := path.Match(only, r.ID)
			if err != nil {
				return statusSnapshot{}, fmt.Errorf("--only %q: %w", only, err)
			}
			if !ok {
				continue
			}
		}
		if len(statusFilter) > 0 && !statusFilter[string(r.Status)] {
			continue
		}
		filtered = append(filtered, r)
		filteredSum.Rows += r.cost.Rows
		filteredSum.Reported += r.cost.Reported
		filteredSum.Estimated += r.cost.Estimated
	}

	var latestRun any
	run, ran, err := project.LatestRun(ctx, backend)
	switch {
	case err != nil:
		return statusSnapshot{}, fmt.Errorf("read latest run: %w", err)
	case ran:
		latestRun = toRunJSON(run)
	}

	var onlyPtr *string
	if only != "" {
		onlyPtr = &only
	}
	var statusList []string
	if len(statusFilter) > 0 {
		statusList = make([]string, 0, len(statusFilter))
		for s := range statusFilter {
			statusList = append(statusList, s)
		}
		sort.Strings(statusList)
	}

	return statusSnapshot{
		Project: projectJSON{
			ProjectID:   paths.ID,
			ProjectRoot: paths.Root,
			Backend:     "sqlite",
			StateDir:    paths.StateDir(),
		},
		Totals:    totals,
		LatestRun: latestRun,
		Cost:      costFor(costByTask, filteredSum, len(filtered)),
		Tasks:     filtered,
		Filters:   filtersJSON{Only: onlyPtr, Status: statusList},
	}, nil
}

// parseStatusList turns "todo,done" into {"todo":true,"done":true}. Ported
// from `_parse_status_list` (orchestrator/orch.py) — no validation, an
// unknown status name just matches nothing.
func parseStatusList(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	out := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out[p] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func newStatusCmd(flags *projectFlags) *cobra.Command {
	var (
		asJSON       bool
		only         string
		statusFilter string
		plain        bool
	)
	cmd := &cobra.Command{
		Use:   "status",
		Short: "The quick check: task counts, costs, last events, run summary (--json for scripts)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			tasks := loadDAG(paths)
			backend, closeDB, err := openBackend(ctx, paths, cfg)
			if err != nil {
				return err
			}
			defer func() { _ = closeDB() }()

			snap, err := buildSnapshot(ctx, paths, backend, tasks, only, parseStatusList(statusFilter))
			if err != nil {
				return err
			}
			if asJSON {
				return printCompactJSON(cmd.OutOrStdout(), snap)
			}
			return renderStatusTable(cmd, snap, plain)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the raw snapshot as JSON")
	cmd.Flags().StringVar(&only, "only", "", "Restrict task rows to ids matching this glob")
	cmd.Flags().StringVar(&statusFilter, "status", "", "Comma-separated status filter (e.g. todo,in-progress)")
	cmd.Flags().BoolVar(&plain, "plain", false, "Force the plain space-padded layout even on a terminal")
	return cmd
}

// renderStatusTable prints the leading "Project ... tasks" line, the task
// table and the cost total line. The table itself is either the historic
// text/tabwriter layout (no borders, space-padded columns) or a Unicode
// box-drawing table (#619) — chosen once, here, so every caller downstream
// stays untouched:
//
//   - `--plain` always forces the old layout, even on a terminal — the flag
//     exists for scripts/greps that parse it and would break on borders.
//   - otherwise it is the old layout unless cmd.OutOrStdout() is itself a
//     terminal (isTerminalWriter) — piped output, redirected output, and a
//     test's bytes.Buffer all read as "not a terminal" and keep the exact
//     bytes those callers already depend on.
//
// `--json` never reaches this function at all (see newStatusCmd): its shape
// is untouched by this change.
func renderStatusTable(cmd *cobra.Command, snap statusSnapshot, plain bool) error {
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "Project %s · backend=%s · %d tasks\n",
		snap.Project.ProjectID, snap.Project.Backend, len(snap.Tasks)); err != nil {
		return err
	}

	headers := []string{"ID", "STATUS", "BACKEND/MODEL", "LAST EVENT", "COST", "PHASE"}
	cells := make([][]string, len(snap.Tasks))
	phases := make([]int, len(snap.Tasks))
	var total pricing.Sum
	for i, r := range snap.Tasks {
		lastEvent := "—"
		if r.LastEventHuman != nil {
			lastEvent = *r.LastEventHuman
		}
		if w := r.wait; w != nil {
			if at, err := time.Parse(time.RFC3339, w.ResetAt); err == nil {
				lastEvent = "waiting for " + w.Provider + " budget until " + budget.ResetClock(at, statusNow())
			}
		}
		total.Rows += r.cost.Rows
		total.Reported += r.cost.Reported
		total.Estimated += r.cost.Estimated
		route := r.Backend + "/" + r.CLIModel
		// The model its latest attempt actually ran, when that differs (#580).
		if e := r.Effective; e != nil && slices.Contains(e.Mismatch, "model") {
			route += " (ran " + e.Model + ")"
		}
		cells[i] = []string{r.ID, string(r.Status), route, lastEvent, costCell(r.cost), fmt.Sprintf("%d", r.Phase)}
		phases[i] = r.Phase
	}

	if useBoxTable(plain, isTerminalWriter(out)) {
		rows := make([]boxTableRow, len(cells))
		for i, c := range cells {
			rows[i] = boxTableRow{cells: c, separatorAbove: i > 0 && phases[i] != phases[i-1]}
		}
		if err := renderBoxTable(out, headers, rows); err != nil {
			return err
		}
	} else {
		if err := renderStatusTablePlain(out, headers, cells); err != nil {
			return err
		}
	}

	if line := costTotalLine(total); line != "" {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	if line := unreviewedLine(snap.Tasks); line != "" {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	if line := judgeSecretLine(snap.Tasks); line != "" {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	for _, line := range budgetWaitLines(snap.Tasks, statusNow()) {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// unreviewedLine counts the tasks in the table whose work was published after
// a local verify in which no review completed (#1002); "" when there are none.
// It reads the evidence, which --json carries per task.
func unreviewedLine(rows []statusRow) string {
	var reasons []string
	for _, r := range rows {
		if m := r.Evidence; m != nil && m.Verdict == evidence.VerdictReviewUnavailable && m.Review != nil {
			reasons = append(reasons, m.Review.Unavailable)
		}
	}
	u := receipt.CountUnreviewed(reasons)
	if u == nil {
		return ""
	}
	return fmt.Sprintf("Not reviewed: %d task(s) passed the local verify with no completed review. Most common reason (%d): %s",
		u.Tasks, u.WithReason, u.Reason)
}

// judgeSecretLine names the tasks in the table the judge was not asked about
// because a field looked like it held a secret; "" when there are none. The
// field is named, never the text.
func judgeSecretLine(rows []statusRow) string {
	var held []string
	for _, r := range rows {
		if m := r.Evidence; m != nil && m.Judge != nil && len(m.Judge.SecretIn) > 0 {
			held = append(held, fmt.Sprintf("%s (%s)", r.ID, strings.Join(m.Judge.SecretIn, ", ")))
		}
	}
	if len(held) == 0 {
		return ""
	}
	return "Judge not asked, something looks like a secret: " + strings.Join(held, ", ")
}

// budgetWaitLines is one line per provider whose budget holds tasks in the
// table: how many, until when, why, and what to change — the gate's own fix
// as the run recorded it, or where to look when the event predates it.
func budgetWaitLines(rows []statusRow, now time.Time) []string {
	type group struct {
		n    int
		wait budget.Waiting
	}
	groups := map[string]*group{}
	var providers []string
	for _, r := range rows {
		if r.wait == nil {
			continue
		}
		g, ok := groups[r.wait.Provider]
		if !ok {
			g = &group{wait: *r.wait}
			groups[r.wait.Provider] = g
			providers = append(providers, r.wait.Provider)
		}
		g.n++
	}
	sort.Strings(providers)
	out := make([]string, 0, len(providers))
	for _, p := range providers {
		g := groups[p]
		at, _ := time.Parse(time.RFC3339, g.wait.ResetAt)
		line := fmt.Sprintf("Budget: %d task(s) wait for %s until %s", g.n, p, budget.ResetPhrase(at, now))
		if g.wait.Reason != "" {
			line += " — " + g.wait.Reason
		}
		fix := g.wait.Fix
		if fix == "" {
			fix = fmt.Sprintf("`orch budget set %s --tokens N` (`orch budget show` shows the window), or edit budgets.yaml", p)
		}
		out = append(out, line+". To dispatch sooner: "+fix+".")
	}
	return out
}

// renderStatusTablePlain is the layout `orch status` always printed before
// #619: text/tabwriter, space-padded columns, no borders. Kept byte for byte
// so scripts and greps built against it keep working under --plain or a
// non-TTY stdout (a pipe, a redirect, a test buffer).
func renderStatusTablePlain(out io.Writer, headers []string, rows [][]string) error {
	w := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, strings.Join(headers, "	")); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(r, "	")); err != nil {
			return err
		}
	}
	return w.Flush()
}

// costCell is a task's COST: what the CLIs billed, `~$` when part or all of
// it is pricing.yaml's price for tokens nobody billed (a codex or opencode
// subscription records $0), `N/A` when it ran and left nothing to price, `—`
// when it never ran. A bare `$0.0` read as a measured zero (#578).
func costCell(c pricing.Sum) string {
	switch {
	case c.Rows == 0:
		return "—"
	case c.Estimated > 0:
		return "~$" + string(formatPyFloat(round4(c.Total())))
	case c.Reported > 0:
		return "$" + string(formatPyFloat(round4(c.Reported)))
	default:
		return "N/A"
	}
}

// costTotalLine sums the rows shown, saying how much of it is an estimate;
// empty when none of them ran.
func costTotalLine(c pricing.Sum) string {
	switch {
	case c.Rows == 0:
		return ""
	case c.Estimated > 0 && c.Reported > 0:
		return fmt.Sprintf("Cost: ~$%s ($%s billed + ~$%s estimated from pricing.yaml for runs the CLI did not bill)",
			formatPyFloat(round4(c.Total())), formatPyFloat(round4(c.Reported)), formatPyFloat(round4(c.Estimated)))
	case c.Estimated > 0:
		return fmt.Sprintf("Cost: ~$%s, estimated from pricing.yaml (the CLIs billed nothing)",
			formatPyFloat(round4(c.Estimated)))
	case c.Reported > 0:
		return fmt.Sprintf("Cost: $%s billed", formatPyFloat(round4(c.Reported)))
	default:
		return "Cost: N/A (the runs reported neither dollars nor tokens)"
	}
}
