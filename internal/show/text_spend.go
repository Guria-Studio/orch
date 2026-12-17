package show

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// textSpend is a Spend component as text: the period, each provider's total
// and the cost of every day; with nothing recorded, says so (PRD FR-19).
func textSpend(s Shown) string {
	var d SpendData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		return "Shown the spend."
	}
	var total float64
	for _, v := range d.Totals {
		total += v
	}
	if len(d.Totals) == 0 {
		return fmt.Sprintf("No spend recorded in the last %d days (%s to %s, UTC).", d.Days, d.From, d.To)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Shown in the operator's chat: the project's spend over the last %d days (%s to %s, UTC days): $%.2f.\n", d.Days, d.From, d.To, total)
	fmt.Fprintf(&b, "By provider: %s\n", byProvider(d.Totals))
	for _, day := range d.Daily {
		if len(day.ByBackend) == 0 {
			fmt.Fprintf(&b, "%s: nothing\n", day.Day)
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", day.Day, byName(day.ByBackend))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// byName is "claude $1.00, codex $0.20", in name order: a day's line keeps
// the providers where the other days have them.
func byName(costs map[string]float64) string {
	names := make([]string, 0, len(costs))
	for n := range costs {
		names = append(names, n)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s $%.2f", n, costs[n])
	}
	return strings.Join(parts, ", ")
}
