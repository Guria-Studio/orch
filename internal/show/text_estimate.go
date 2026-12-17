package show

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Guria-Studio/orch/internal/estimate"
)

// textTaskIDs is how many of the run's task ids the text names.
const textTaskIDs = 20

// textEstimate is an Estimate component as text: `orch estimate`'s figures
// for the selector — tasks, cost, wall time, cost per provider, what they
// rest on (past attempts, confidence) and the backlog a run skips — and
// whether a run already holds the project. Point figures only (arch 004 D8).
func textEstimate(s Shown) string {
	var d EstimateData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		return "Shown the estimate."
	}
	e := d.Estimate
	var b strings.Builder
	b.WriteString("Shown in the operator's chat: the next run's estimate")
	var sel []string
	if d.Only != "" {
		sel = append(sel, "only "+d.Only)
	}
	if d.MaxTasks > 0 {
		sel = append(sel, fmt.Sprintf("at most %d tasks", d.MaxTasks))
	}
	if len(sel) > 0 {
		b.WriteString(" (" + strings.Join(sel, ", ") + ")")
	}
	b.WriteString(".\n")
	if len(e.Tasks) == 0 {
		b.WriteString("0 tasks: nothing is ready to run, nor becomes ready during a run.\n")
	} else {
		noun := "tasks"
		if len(e.Tasks) == 1 {
			noun = "task"
		}
		fmt.Fprintf(&b, "%d %s · $%.2f · %s wall time with %d slots (critical path %s)\n",
			len(e.Tasks), noun, e.CostUSD, estimate.Duration(e.WallS), e.Slots, estimate.Duration(e.CriticalPathS))
		fmt.Fprintf(&b, "Cost by provider: %s\n", byProvider(e.ByBackend))
		ids := e.Tasks
		more := 0
		if len(ids) > textTaskIDs {
			ids, more = ids[:textTaskIDs], len(ids)-textTaskIDs
		}
		fmt.Fprintf(&b, "Tasks: %s", strings.Join(ids, ", "))
		if more > 0 {
			fmt.Fprintf(&b, " and %d more", more)
		}
		b.WriteString("\n")
	}
	if e.PastAttempts == 0 {
		b.WriteString("No history yet, confidence none: each attempt assumed typical_dispatch_tokens and 10 minutes.\n")
	} else {
		fmt.Fprintf(&b, "Based on %d past attempts in this project (%.2g per task), confidence %s.\n", e.PastAttempts, e.AttemptsPerTask, e.Confidence)
	}
	if note := e.BacklogNote(); note != "" {
		b.WriteString(note + "\n")
	}
	if d.Running {
		b.WriteString("A run is already going: the operator cannot start another until it ends.\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// byProvider is "claude $2.25, codex $1.25", the costliest first.
func byProvider(costs map[string]float64) string {
	names := make([]string, 0, len(costs))
	for n := range costs {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if costs[names[i]] != costs[names[j]] {
			return costs[names[i]] > costs[names[j]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s $%.2f", n, costs[n])
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
