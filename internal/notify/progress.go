package notify

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// progressMaxBlocked is how many blocked tasks a report lists; the rest are
// counted and pointed at.
const progressMaxBlocked = 10

// Progress is what a progress report says about a live run (#625). The
// engine fills it from the same reads `orch status` and `orch estimate` make;
// ProgressText words it. Go only.
type Progress struct {
	// Done and Total are `orch status`'s done count and task total.
	Done, Total int
	// Running is the tasks in progress, Blocked the blocked ones with why.
	Running []string
	Blocked []BlockedTask
	// SpendUSD is what the CLIs billed, EstimatedUSD what pricing.yaml puts
	// on the rows none billed: `orch status`'s two cost figures.
	SpendUSD, EstimatedUSD float64
	// ETA is the estimate's wall time for what is left, when HasETA;
	// ETAConfidence is the estimate's own word for it.
	ETA           time.Duration
	HasETA        bool
	ETAConfidence string
	// Budget is each provider's budget window; empty when the project has
	// no budgets.yaml.
	Budget []ProviderBudget
}

// BlockedTask is a blocked task and its reason, as its last note says.
type BlockedTask struct {
	ID     string
	Reason string
}

// ProviderBudget is one provider's window: how much of its cap is used, and
// whether it reached it and its dispatches wait.
type ProviderBudget struct {
	Provider string
	PctOfCap float64
	Capped   bool
}

// Key is what only_on_change compares: the counts, the tasks and the spend.
// The ETA and the budget windows move with the clock alone, so a report that
// differs only there is not a change.
func (p Progress) Key() string {
	return fmt.Sprintf("%d/%d|%q|%q|%.4f|%.4f", p.Done, p.Total, p.Running, p.Blocked, p.SpendUSD, p.EstimatedUSD)
}

// ProgressText composes the report. Pure: no I/O and no clock, and no
// model: the same Progress always reads the same.
//
// The shape, which TestProgressText pins:
//
//	:bar_chart: orch progress: 7/16 done
//	running (2): F2.T1, F2.T3
//	blocked (1):
//	  F1.T4 — <first line of the reason>
//	spend: $1.40 billed + ~$0.35 estimated
//	ETA: ~1h20m (low confidence)
//	budget: claude 45% of cap, codex capped
func ProgressText(p Progress) string {
	var b strings.Builder
	fmt.Fprintf(&b, ":bar_chart: orch progress: %d/%d done\n", p.Done, p.Total)
	if len(p.Running) == 0 {
		b.WriteString("running: none\n")
	} else {
		fmt.Fprintf(&b, "running (%d): %s\n", len(p.Running), strings.Join(p.Running, ", "))
	}
	if len(p.Blocked) == 0 {
		b.WriteString("blocked: none\n")
	} else {
		fmt.Fprintf(&b, "blocked (%d):\n", len(p.Blocked))
		for i, t := range p.Blocked {
			if i == progressMaxBlocked {
				fmt.Fprintf(&b, "  … and %d more: orch tasks --status blocked\n", len(p.Blocked)-i)
				break
			}
			fmt.Fprintf(&b, "  %s — %s\n", t.ID, firstLine(t.Reason))
		}
	}
	fmt.Fprintf(&b, "spend: $%.2f", p.SpendUSD)
	if p.EstimatedUSD > 0 {
		fmt.Fprintf(&b, " billed + ~$%.2f estimated", p.EstimatedUSD)
	}
	b.WriteString("\n")
	b.WriteString("ETA: " + etaText(p) + "\n")
	if len(p.Budget) > 0 {
		parts := make([]string, 0, len(p.Budget))
		for _, w := range p.Budget {
			if w.Capped {
				parts = append(parts, w.Provider+" capped")
				continue
			}
			parts = append(parts, fmt.Sprintf("%s %.0f%% of cap", w.Provider, w.PctOfCap))
		}
		b.WriteString("budget: " + strings.Join(parts, ", ") + "\n")
	}
	return b.String()
}

// etaText is the ETA line's value: the estimate's wall time to the minute,
// and how much to trust it in the estimate's own words.
func etaText(p Progress) string {
	switch {
	case !p.HasETA:
		return "unknown"
	case p.ETA <= 0:
		return "nothing left to dispatch"
	}
	d := p.ETA.Truncate(time.Minute)
	var span string
	switch {
	case d < time.Minute:
		span = "<1m"
	case d >= time.Hour:
		span = fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		span = fmt.Sprintf("%dm", int(d.Minutes()))
	}
	trust := p.ETAConfidence + " confidence"
	if p.ETAConfidence == "none" || p.ETAConfidence == "" {
		trust = "no history yet: default durations"
	}
	return "~" + span + " (" + trust + ")"
}

// Progress posts a progress report (ProgressText's text) to every channel.
// Best effort, like every message but Test.
func (n *Notifier) Progress(ctx context.Context, text string) {
	n.send(ctx, strings.TrimSpace(text))
}
