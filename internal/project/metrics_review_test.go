package project

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

// What a task's reviews cost is filed under the task, so under the model it
// started on, priced and counted by the same rules as the agent's rows.
func TestComputeMetricsCountsTheReviewsOfATask(t *testing.T) {
	prices := pricedAt(t, "models:\n  sonnet: {input: 2, output: 0}\n")
	attempts := []state.Attempt{{TaskID: "T1", Attempt: 1, Backend: "pi", Model: "open", Result: "success"}}
	review := func(task, model string, cost float64, tokensIn int) state.Spend {
		return state.Spend{TaskID: task, Model: model, CostUSD: cost, TokensIn: tokensIn}
	}
	m := ComputeMetrics(attempts, []state.TaskRuntime{{ID: "T1", Status: "done"}}, MetricsSources{
		Prices: prices,
		Spend: []state.Spend{
			review(state.ReviewSpendID("T1", 1), "sonnet", 1, 0),
			review(state.ReviewSpendID("T1", 2), "sonnet", 0, 1_000_000),
			review(state.ReviewSpendID("T1", 2), "nobody-knows", 0, 100),
			// Not a task's: the run's summary, another task's review.
			review(state.SummarySpendID("run-1"), "sonnet", 50, 0),
			review(state.ReviewSpendID("T2", 1), "sonnet", 50, 0),
		},
	})
	if len(m.ByRoute) != 1 {
		t.Fatalf("routes = %+v", m.ByRoute)
	}
	r := m.ByRoute[0]
	// 1 billed, 2 by the table, and the unknown model at the table's default.
	if r.CostPerFinished < 3 || r.CostPerFinished > 3.01 || r.EstimatedPerFinished < 2 || r.UnpricedAttempts != 1 {
		t.Errorf("cost %v, estimated %v, unpriced %d; want just over 3, over 2, 1", r.CostPerFinished, r.EstimatedPerFinished, r.UnpricedAttempts)
	}
}
