package project

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
)

// StatusCounts is how many tasks are in each status: `orch status`'s totals
// and the progress report's done/total are this one count, so the two never
// disagree about the same project (#625).
type StatusCounts struct {
	// Order is each status in the order it first appears, which is the
	// order `status --json`'s totals object keeps (Python's dict order).
	Order []model.Status
	By    map[model.Status]int
	Total int
}

// CountStatuses counts statuses, one per task, as hydrated (Hydrate):
// counting tasks.json's own status would count a project that ran as one
// that never started (review checklist rule 30).
func CountStatuses(statuses []model.Status) StatusCounts {
	c := StatusCounts{By: map[model.Status]int{}, Total: len(statuses)}
	for _, s := range statuses {
		if _, seen := c.By[s]; !seen {
			c.Order = append(c.Order, s)
		}
		c.By[s]++
	}
	return c
}

// BlockReason is why a blocked task stopped: the body of the last comment a
// transition left. Comments of a kind are skipped — an agent's question, the
// operator's answer or note — since their text is not for a channel; the
// block before a question names the command that shows it. "" when there is
// none.
func BlockReason(comments []json.RawMessage) string {
	body, _ := lastMove(comments)
	return body
}

// lastMove is the last comment a transition left, and its body; nil and ""
// when there is none.
func lastMove(comments []json.RawMessage) (body string, comment json.RawMessage) {
	for i := len(comments) - 1; i >= 0; i-- {
		var c struct {
			Kind string `json:"kind"`
			Body string `json:"body"`
		}
		if json.Unmarshal(comments[i], &c) != nil || c.Kind != "" {
			continue
		}
		return c.Body, comments[i]
	}
	return "", nil
}

// SpendSum is every spend row of the project priced as `orch status` prices
// them: what the CLIs billed, and what pricing.yaml puts on the rows no CLI
// billed.
func (p *Project) SpendSum(ctx context.Context) (pricing.Sum, error) {
	rows, err := p.Backend.AllSpend(ctx, time.Time{})
	if err != nil {
		return pricing.Sum{}, fmt.Errorf("reading spend: %w", err)
	}
	table := pricing.Load(p.Paths.Root)
	var sum pricing.Sum
	for _, r := range rows {
		sum.Add(table, r.CostUSD, r.Model, r.Tokens())
	}
	return sum, nil
}
