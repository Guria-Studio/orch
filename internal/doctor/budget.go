package doctor

import (
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/pyfmt"
)

// CheckBudgetPreset warns when budgetsYAML's preset has a provider whose cap
// — threshold_pct of token_budget, where the gate pauses — cannot hold two
// typical dispatches back to back, naming the command that fixes it. A
// typical dispatch is the provider's recorded median (sizes, from the spend
// table) once there are enough, else config.yaml's typicalDispatchTokens.
//
// Started as a port of validate_preset_sanity (orchestrator/preflight.py),
// which compared token_budget itself: claude's packaged 800,000 at 60% passed
// that with a 300k dispatch while pausing at 480k, after one.
//
// budgetsYAML == "" or preset == "" means nothing is configured to check,
// matching Python's own no-op for either.
func CheckBudgetPreset(budgetsYAML, preset string, typicalDispatchTokens int, sizes map[string]budget.DispatchSize) []Check {
	const name = "budget.preset_sanity"
	if budgetsYAML == "" || preset == "" {
		return []Check{{Name: name, Status: StatusSkip, Detail: "no budgets_preset configured"}}
	}

	cfg, err := budget.LoadConfig(budgetsYAML, preset)
	if err != nil {
		return []Check{{Name: name, Status: StatusError, Detail: err.Error()}}
	}
	if cfg == nil {
		return []Check{{
			Name: name, Status: StatusWarn,
			Detail:      budgetsYAML + " does not exist: the budget guardrail is disabled and runs are not rationed",
			Remediation: "copy a preset file there (orch init writes one) or set budgets_config to an existing budgets.yaml",
		}}
	}

	small := budget.UndersizedWindows(cfg, typicalDispatchTokens, sizes)
	if len(small) == 0 {
		return []Check{{
			Name: name, Status: StatusOK,
			Detail: fmt.Sprintf("preset %s: every provider's cap fits >=2 typical dispatches", pyfmt.Quote(preset)),
		}}
	}
	out := make([]Check, len(small))
	for i, u := range small {
		out[i] = Check{Name: name, Status: StatusWarn, Detail: undersizedDetail(preset, u), Remediation: undersizedFix(u)}
	}
	return out
}

// undersizedDetail says where the provider pauses, against what dispatch
// size, and what that does to the run.
func undersizedDetail(preset string, u budget.Undersized) string {
	pb := u.Budget
	window := fmt.Sprintf("pauses at %s (%g%% of %s per %gh)", budget.FormatTokensShort(pb.Cap()),
		pb.ThresholdPct, budget.FormatTokensShort(float64(pb.TokenBudget)), pb.WindowHours)
	typical := "typical_dispatch_tokens in config.yaml"
	if u.Measured > 0 {
		typical = fmt.Sprintf("the median of %d recorded", u.Measured)
	}
	short := fmt.Sprintf("less than two typical dispatches (%s each, %s)", budget.FormatTokensShort(float64(u.Typical)), typical)
	if pb.Source == budget.SourceProvider {
		return fmt.Sprintf("preset %s provider %s pauses on the plan's reported quota (source: provider); until %s first reports it, its token window %s, %s — dispatches serialize until then",
			pyfmt.Quote(preset), pyfmt.Quote(u.Provider), u.Provider, window, short)
	}
	return fmt.Sprintf("preset %s provider %s %s, %s — dispatches will serialize, about one per window",
		pyfmt.Quote(preset), pyfmt.Quote(u.Provider), window, short)
}

// undersizedFix is the command that makes the cap hold two, and for a
// provider whose CLI reports the plan's quota, the alternative of gating
// on that.
func undersizedFix(u budget.Undersized) string {
	fix := fmt.Sprintf("orch budget set %s --tokens %d", u.Provider, u.Suggest)
	if budget.ReportsQuota(u.Provider) && u.Budget.Source != budget.SourceProvider {
		fix += " (or --source provider, to pause on the plan's own quota instead)"
	}
	return fix
}

// CheckBudgetCoverage warns when a provider the project dispatches to (used)
// has no window in the preset: the spend gate lets such a provider through
// every time. A project keeps its own budgets.yaml, so a backend orch adds
// later is missing from it until someone adds it.
func CheckBudgetCoverage(budgetsYAML, preset string, used []string) Check {
	const name = "budget.coverage"
	if budgetsYAML == "" || preset == "" {
		return Check{Name: name, Status: StatusSkip, Detail: "no budgets_preset configured"}
	}
	cfg, err := budget.LoadConfig(budgetsYAML, preset)
	if err != nil || cfg == nil {
		return Check{Name: name, Status: StatusSkip, Detail: "budget.preset_sanity reports the preset"}
	}
	var missing []string
	for _, p := range used {
		if _, ok := cfg.Providers[p]; !ok {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return Check{Name: name, Status: StatusOK, Detail: fmt.Sprintf("preset %q rations every provider the project uses", preset)}
	}
	return Check{
		Name: name, Status: StatusWarn,
		Detail: fmt.Sprintf("preset %q has no window for %s: the spend gate never pauses it",
			preset, strings.Join(missing, ", ")),
		Remediation: fmt.Sprintf("add %s under presets.%s in %s (window_hours, token_budget, threshold_pct; orch's own budgets.yaml has a starting point)",
			strings.Join(missing, ", "), preset, budgetsYAML),
	}
}
