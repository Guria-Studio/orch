package project

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/state"
)

// Metrics is how good the agents' work is, from the attempts table (#538):
// in total, and by route (backend/model), by tier and by reviewer.
type Metrics struct {
	Total   MetricsRow   `json:"total"`
	ByRoute []MetricsRow `json:"by_route"`
	ByTier  []MetricsRow `json:"by_tier"`
	// ByReviewer groups the attempts whose review completed by the provider
	// that reviewed them. A reviewer row carries only what a review can
	// answer for: Attempts and Verified are the attempts it reviewed,
	// SentBack those it blocked, the findings are its own and the CI figures
	// are of the attempts it approved. The task figures and ModelMismatches
	// describe the agent that wrote the work and stay at zero.
	ByReviewer []MetricsRow `json:"by_reviewer"`
}

// MetricsRow is one group's figures. Task figures (Tasks, DoneTasks,
// FirstAttempt, RetriesPerDone, CostPerDone) put a task in the group of its
// first attempt, the route it was planned for; attempt figures (Attempts,
// verify, findings, CI) count each attempt in the group it ran on. A reviewer's
// row is narrower: see Metrics.ByReviewer.
type MetricsRow struct {
	Key      string `json:"key,omitempty"`
	Attempts int    `json:"attempts"`
	Tasks    int    `json:"tasks"`
	// DoneTasks are the tasks at done with at least one recorded attempt;
	// FirstAttempt those of them done in a single attempt.
	DoneTasks        int     `json:"done_tasks"`
	FirstAttempt     int     `json:"first_attempt"`
	FirstAttemptRate float64 `json:"first_attempt_rate"`
	// RetriesPerDone and CostPerDone count every attempt of a done task,
	// CI retries included.
	RetriesPerDone float64 `json:"retries_per_done"`
	CostPerDone    float64 `json:"cost_per_done_usd"`
	// Verified attempts went through the local verify; SentBack failed it.
	Verified     int     `json:"verified"`
	SentBack     int     `json:"sent_back"`
	SendBackRate float64 `json:"send_back_rate"`
	// A review finding is fixed when the task's next reviewed attempt no
	// longer has it, and ignored when it does, or when the task finished
	// with no later review. Findings of a task still in the works count in
	// neither.
	FindingsFixed   int `json:"findings_fixed"`
	FindingsIgnored int `json:"findings_ignored"`
	// CIAfterVerify are attempts that passed verify and whose CI finished;
	// CIFailedAfterVerify those whose CI failed anyway.
	CIAfterVerify       int     `json:"ci_after_verify"`
	CIFailedAfterVerify int     `json:"ci_failed_after_verify"`
	CIFailRate          float64 `json:"ci_fail_rate"`
	// ModelMismatches are attempts whose CLI reported running another
	// model, effort or service tier than their route asked for (#580).
	ModelMismatches int `json:"model_mismatches"`
	// Whether a route pays off (F31). HandedOver are the tasks an escalate
	// event with a cause moved away from this route, whether or not they have
	// an attempt on it. CostPerFinished is every dispatch of every one of the
	// route's tasks, finished or not, over the finished ones, priced as
	// `orch status` prices them; EstimatedPerFinished the part of it that
	// pricing.yaml priced because nothing was billed. AgentSPerFinished is the
	// same over the attempts' durations. All 0 with nothing finished.
	// UnpricedAttempts are the dispatches neither a bill nor the table can
	// price.
	HandedOver           int     `json:"handed_over"`
	CostPerFinished      float64 `json:"cost_per_finished_usd"`
	EstimatedPerFinished float64 `json:"estimated_per_finished_usd"`
	AgentSPerFinished    float64 `json:"agent_s_per_finished"`
	UnpricedAttempts     int     `json:"unpriced_attempts"`

	retries int
	cost    float64
	// spent and agentS are of every task's dispatches, finished or not.
	spent  pricing.Sum
	agentS float64
}

// MetricsSources is what the figures of whether a route pays off read beside
// the attempts.
type MetricsSources struct {
	Spend  []Spend
	Events []Event
	// Routes turns the router key an event names into its backend/model.
	Routes router.Router
	Prices pricing.Table
}

// MetricsReader is the part of the state backend the metrics read.
type MetricsReader interface {
	StatusReader
	Attempts(ctx context.Context) ([]Attempt, error)
	AllSpend(ctx context.Context, since time.Time) ([]Spend, error)
	AllEvents(ctx context.Context, n int) ([]Event, error)
}

// ReadMetrics reads what the metrics need and computes them: what `orch
// metrics` and the dashboard both call. A router that does not load leaves a
// hand-over under the key its event names.
func ReadMetrics(ctx context.Context, r MetricsReader, paths config.Paths) (Metrics, error) {
	attempts, err := r.Attempts(ctx)
	if err != nil {
		return Metrics{}, fmt.Errorf("read attempts: %w", err)
	}
	tasks, err := Runtime(ctx, r)
	if err != nil {
		return Metrics{}, fmt.Errorf("read tasks: %w", err)
	}
	src := MetricsSources{Prices: pricing.Load(paths.Root)}
	if src.Spend, err = r.AllSpend(ctx, time.Time{}); err != nil {
		return Metrics{}, fmt.Errorf("read spend: %w", err)
	}
	if src.Events, err = r.AllEvents(ctx, 0); err != nil {
		return Metrics{}, fmt.Errorf("read events: %w", err)
	}
	if routes, err := router.Load(paths.RouterYAML()); err == nil {
		src.Routes = routes
	}
	return ComputeMetrics(attempts, tasks, src), nil
}

// ComputeMetrics derives the figures from every attempt, oldest first, and
// every task's runtime row.
func ComputeMetrics(attempts []state.Attempt, tasks []state.TaskRuntime, src MetricsSources) Metrics {
	done := map[string]bool{}
	for _, t := range tasks {
		done[t.ID] = t.Status == model.StatusDone
	}
	byTask := map[string][]state.Attempt{}
	var order []string
	// A spend row has no failure class: a server's failure is known by its
	// task and exact duration.
	type dispatch struct {
		task    string
		seconds float64
	}
	serverDown := map[dispatch]bool{}
	for _, a := range attempts {
		// A model server's failure (F29) is not the model's.
		if a.FailureClass == string(providers.FailureServerDown) {
			serverDown[dispatch{a.TaskID, a.DurationS}] = true
			continue
		}
		if _, ok := byTask[a.TaskID]; !ok {
			order = append(order, a.TaskID)
		}
		byTask[a.TaskID] = append(byTask[a.TaskID], a)
	}

	total := &MetricsRow{}
	routes, tiers, reviewers := map[string]*MetricsRow{}, map[string]*MetricsRow{}, map[string]*MetricsRow{}
	group := func(m map[string]*MetricsRow, key string) *MetricsRow {
		if m[key] == nil {
			m[key] = &MetricsRow{Key: key}
		}
		return m[key]
	}
	routeOf := func(a state.Attempt) string { return a.Backend + "/" + a.Model }
	spend := map[string][]state.Spend{}
	for _, row := range src.Spend {
		if serverDown[dispatch{row.TaskID, row.DurationS}] {
			continue
		}
		// A task's reviews are part of what it cost.
		id := row.TaskID
		if task, _, ok := state.ReviewedTask(id); ok {
			id = task
		}
		spend[id] = append(spend[id], row)
	}

	for _, id := range order {
		as := byTask[id]
		taskRows := []*MetricsRow{total, group(routes, routeOf(as[0])), group(tiers, as[0].Tier)}
		for _, r := range taskRows {
			r.Tasks++
			for _, a := range as {
				r.agentS += a.DurationS
			}
			for _, row := range spend[id] {
				r.spent.Add(src.Prices, row.CostUSD, row.Model, row.Tokens())
				if unpriced(row, src.Prices) {
					r.UnpricedAttempts++
				}
			}
			if done[id] {
				r.DoneTasks++
				r.retries += len(as) - 1
				if len(as) == 1 {
					r.FirstAttempt++
				}
				for _, a := range as {
					r.cost += a.CostUSD
				}
			}
		}
		for i, a := range as {
			fixed, ignored := findingOutcomes(as, i, done[id])
			rows := []*MetricsRow{total, group(routes, routeOf(a)), group(tiers, a.Tier)}
			if len(a.Mismatch()) > 0 {
				for _, r := range rows {
					r.ModelMismatches++
				}
			}
			// A send-back with a reviewer is the review's (it runs last, on
			// work the checks passed), so the same counts read per reviewer
			// as reviewed, blocked, and CI after its approval.
			if reviewed(a) {
				rows = append(rows, group(reviewers, a.Reviewer))
			}
			for _, r := range rows {
				r.Attempts++
				if a.Verify != "" {
					r.Verified++
				}
				if a.Verify == "fail" {
					r.SentBack++
				}
				if a.Verify == "pass" && a.CI != "" {
					r.CIAfterVerify++
					if a.CI == "failure" {
						r.CIFailedAfterVerify++
					}
				}
				r.FindingsFixed += fixed
				r.FindingsIgnored += ignored
			}
		}
	}

	// The tasks each row's route handed over, once each.
	handed := map[*MetricsRow]map[string]bool{}
	for _, h := range Handovers(src.Events) {
		key, rows := h.From, []*MetricsRow{total}
		if route, ok := src.Routes[h.From]; ok {
			key = string(route.Backend) + "/" + route.CLIModel
			rows = append(rows, group(tiers, string(route.Tier)))
		}
		for _, r := range append(rows, group(routes, key)) {
			if handed[r] == nil {
				handed[r] = map[string]bool{}
			}
			handed[r][h.Task] = true
		}
	}
	for r, ids := range handed {
		r.HandedOver = len(ids)
	}

	out := Metrics{Total: *finish(total), ByRoute: []MetricsRow{}, ByTier: []MetricsRow{}, ByReviewer: []MetricsRow{}}
	for _, m := range []struct {
		groups map[string]*MetricsRow
		into   *[]MetricsRow
	}{{routes, &out.ByRoute}, {tiers, &out.ByTier}, {reviewers, &out.ByReviewer}} {
		for _, r := range m.groups {
			*m.into = append(*m.into, *finish(r))
		}
		slices.SortFunc(*m.into, func(a, b MetricsRow) int { return strings.Compare(a.Key, b.Key) })
	}
	return out
}

// reviewed says whether a named provider completed a review of a: an
// unavailable review is nobody's verdict.
func reviewed(a state.Attempt) bool {
	return a.Reviewer != "" && (a.Review == "pass" || a.Review == "blocks")
}

// findingOutcomes splits attempt i's findings into fixed and ignored by the
// task's next attempt whose review completed.
func findingOutcomes(as []state.Attempt, i int, done bool) (fixed, ignored int) {
	if len(as[i].Findings) == 0 {
		return 0, 0
	}
	for _, next := range as[i+1:] {
		if next.Review == "" {
			continue
		}
		for _, f := range as[i].Findings {
			if slices.ContainsFunc(next.Findings, func(g state.AttemptFinding) bool { return g.File == f.File && g.Title == f.Title }) {
				ignored++
			} else {
				fixed++
			}
		}
		return fixed, ignored
	}
	if done {
		return 0, len(as[i].Findings)
	}
	return 0, 0
}

func finish(r *MetricsRow) *MetricsRow {
	if r.DoneTasks > 0 {
		r.FirstAttemptRate = float64(r.FirstAttempt) / float64(r.DoneTasks)
		r.RetriesPerDone = float64(r.retries) / float64(r.DoneTasks)
		r.CostPerDone = r.cost / float64(r.DoneTasks)
		r.CostPerFinished = r.spent.Total() / float64(r.DoneTasks)
		r.EstimatedPerFinished = r.spent.Estimated / float64(r.DoneTasks)
		r.AgentSPerFinished = r.agentS / float64(r.DoneTasks)
	}
	if r.Verified > 0 {
		r.SendBackRate = float64(r.SentBack) / float64(r.Verified)
	}
	if r.CIAfterVerify > 0 {
		r.CIFailRate = float64(r.CIFailedAfterVerify) / float64(r.CIAfterVerify)
	}
	return r
}

// SpendTask is the task a spend row is part of: a review's row is its task's,
// and an AI summary's is no task's ("").
func SpendTask(id string) string {
	if task, _, ok := state.ReviewedTask(id); ok {
		return task
	}
	if state.IsSyntheticSpend(id) {
		return ""
	}
	return id
}
