package show

import "fmt"

// Text is the tool's text result for s: what the agent reads, in English,
// carrying the same figures the window draws (PRD 004 FR-4).
func Text(s Shown) string {
	switch s.Component {
	case Tasks:
		return textTasks(s)
	case Options:
		return textOptions(s)
	case Estimate:
		return textEstimate(s)
	case Spend:
		return textSpend(s)
	case Chart, Table:
		return textAgent(s)
	case Permissions:
		return "Shown what claude agents are missing or were refused. The card reads it from orch, and only the operator can allow it with a click: do not ask for rules or try to add them."
	}
	return fmt.Sprintf("Shown a %s component.", s.Component)
}
