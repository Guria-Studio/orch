package doctor

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/budget"
)

func writeBudgetsYAML(t *testing.T, tokenBudget int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "budgets.yaml")
	content := `
presets:
  default:
    claude:
      window_hours: 5
      token_budget: ` + strconv.Itoa(tokenBudget) + `
      threshold_pct: 90
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckBudgetPresetSkipsWhenNotConfigured(t *testing.T) {
	checks := CheckBudgetPreset("", "", 1000, nil)
	if checks[0].Status != StatusSkip {
		t.Errorf("checks[0] = %+v, want skip", checks[0])
	}
}

// A configured budgets_config whose file is missing is the guardrail being
// silently off — every project `orch init` made before it wrote the file.
// That is worth a warning, not a skip.
func TestCheckBudgetPresetWarnsWhenFileMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	checks := CheckBudgetPreset(missing, "default", 1000, nil)
	if checks[0].Status != StatusWarn {
		t.Errorf("checks[0] = %+v, want warn", checks[0])
	}
	if !strings.Contains(checks[0].Detail, missing) || !strings.Contains(checks[0].Detail, "disabled") {
		t.Errorf("detail = %q, want the path and that the guardrail is disabled", checks[0].Detail)
	}
}

func TestCheckBudgetPresetOKWhenWindowFits(t *testing.T) {
	path := writeBudgetsYAML(t, 10000)
	checks := CheckBudgetPreset(path, "default", 1000, nil)
	if checks[0].Status != StatusOK {
		t.Errorf("checks[0] = %+v, want ok", checks[0])
	}
}

func TestCheckBudgetPresetWarnsWhenUndersized(t *testing.T) {
	path := writeBudgetsYAML(t, 500)
	checks := CheckBudgetPreset(path, "default", 1000, nil)
	if checks[0].Status != StatusWarn {
		t.Errorf("checks[0] = %+v, want warn", checks[0])
	}
}

// The check compares the cap — threshold_pct of token_budget, where the gate
// pauses — not token_budget: 2,000 at 90% pauses at 1,800, which cannot hold
// two 1,000-token dispatches though the budget can. The warning names the
// numbers and the remediation the exact command.
func TestCheckBudgetPresetComparesTheCap(t *testing.T) {
	path := writeBudgetsYAML(t, 2000)
	checks := CheckBudgetPreset(path, "default", 1000, nil)
	if len(checks) != 1 || checks[0].Status != StatusWarn {
		t.Fatalf("checks = %+v, want one warning", checks)
	}
	c := checks[0]
	want := "preset 'default' provider 'claude' pauses at 1.8k (90% of 2k per 5h), less than two typical dispatches " +
		"(1k each, typical_dispatch_tokens in config.yaml) — dispatches will serialize, about one per window"
	if c.Detail != want {
		t.Errorf("detail =\n %q\nwant\n %q", c.Detail, want)
	}
	if want := "orch budget set claude --tokens 100000 (or --source provider, to pause on the plan's own quota instead)"; c.Remediation != want {
		t.Errorf("remediation = %q, want %q", c.Remediation, want)
	}
}

// What this project's dispatches really weigh beats the configured guess.
func TestCheckBudgetPresetUsesTheRecordedMedian(t *testing.T) {
	path := writeBudgetsYAML(t, 10000)
	checks := CheckBudgetPreset(path, "default", 1000, map[string]budget.DispatchSize{"claude": {Median: 6000, N: 12}})
	if len(checks) != 1 || checks[0].Status != StatusWarn ||
		!strings.Contains(checks[0].Detail, "(6k each, the median of 12 recorded)") {
		t.Errorf("checks = %+v, want a warning from the recorded 6k median", checks)
	}
}

// A provider gated on the plan's quota is judged by its fallback window,
// and the warning says that is all it is.
func TestCheckBudgetPresetNamesTheProviderSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budgets.yaml")
	body := "presets:\n  default:\n    claude:\n      window_hours: 5\n      token_budget: 1000\n      threshold_pct: 90\n      source: provider\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	checks := CheckBudgetPreset(path, "default", 1000, nil)
	if len(checks) != 1 || checks[0].Status != StatusWarn ||
		!strings.Contains(checks[0].Detail, "pauses on the plan's reported quota (source: provider); until claude first reports it, its token window pauses at 900") ||
		checks[0].Remediation != "orch budget set claude --tokens 100000" {
		t.Errorf("checks = %+v", checks)
	}
}

func TestCheckBudgetPresetErrorsOnUnknownPreset(t *testing.T) {
	path := writeBudgetsYAML(t, 10000)
	checks := CheckBudgetPreset(path, "nonexistent", 1000, nil)
	if checks[0].Status != StatusError {
		t.Errorf("checks[0] = %+v, want error", checks[0])
	}
}

// A provider the project dispatches to with no window in the preset is never
// paused by the spend gate (internal/budget/gate.go: no entry, OK). A project
// keeps its own budgets.yaml, so a backend orch adds later (pi, #637) is
// missing from it until someone adds it: doctor says which, and how.
func TestCheckBudgetCoverageWarnsOnAnUncoveredProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budgets.yaml")
	body := "presets:\n  conservative:\n    claude:\n      window_hours: 5\n      token_budget: 800000\n      threshold_pct: 60\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c := CheckBudgetCoverage(path, "conservative", []string{"claude", "pi"})
	if c.Status != StatusWarn || !strings.Contains(c.Detail, "pi") || strings.Contains(c.Detail, "claude") {
		t.Errorf("check = %+v, want a warning naming pi alone", c)
	}
	if !strings.Contains(c.Remediation, "presets.conservative") {
		t.Errorf("remediation = %q, want where to add it", c.Remediation)
	}
	if c := CheckBudgetCoverage(path, "conservative", []string{"claude"}); c.Status != StatusOK {
		t.Errorf("every used provider covered: %+v, want ok", c)
	}
	if c := CheckBudgetCoverage("", "", []string{"pi"}); c.Status != StatusSkip {
		t.Errorf("no preset configured: %+v, want skip", c)
	}
}
