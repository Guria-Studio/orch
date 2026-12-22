package budget

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// What a capped provider tells the operator: a Decision's
// Reason says what is over; Fix says what to change so the provider
// dispatches again sooner, and Notice puts both on one line for `orch run`.
// Reason itself is the frozen Python string (testdata/window-vector.json), so
// the remedy travels beside it rather than inside it.

// quotaReporters are the backends whose CLI reports the plan's own windows
// after each dispatch, which is what `source: provider` decides by: claude
// in its stream's rate_limit_event, codex in its session rollout (#577).
var quotaReporters = map[string]bool{"claude": true, "codex": true}

// ReportsQuota reports whether provider's CLI tells orch how much of the
// plan is used, so `source: provider` can gate on it.
func ReportsQuota(provider string) bool { return quotaReporters[provider] }

// SuggestTokens is a token_budget whose cap (at pb's threshold) reaches
// needCap, rounded up to a figure an operator would write: the next 100,000
// below a million, the next million above.
func SuggestTokens(pb ProviderBudget, needCap float64) int {
	if pb.ThresholdPct <= 0 {
		return pb.TokenBudget
	}
	v := needCap * 100 / pb.ThresholdPct
	step := 100_000.0
	if v > 1_000_000 {
		step = 1_000_000
	}
	// The epsilon keeps an exact multiple (600,000 / 60%) from rounding up
	// a whole step on floating-point noise.
	return int(math.Ceil(v/step-1e-9) * step)
}

// tokenFix is the remedy for a provider capped by its token window: a
// budget that holds what the window has spent plus two typical dispatches,
// and at least twice the cap it has, so one raise is not met by the same
// pause an hour later. A provider that reports its plan's quota is also
// offered `--source provider`, unless it already is on it.
func tokenFix(provider string, pb ProviderBudget, used float64, typical int, path string) string {
	need := math.Max(used+2*float64(typical), 2*pb.Cap())
	parts := []string{fmt.Sprintf("`orch budget set %s --tokens %d`", provider, SuggestTokens(pb, need))}
	if ReportsQuota(provider) && pb.Source != SourceProvider {
		parts = append(parts, fmt.Sprintf("`orch budget set %s --source provider` to pause on the plan's own quota instead", provider))
	}
	return joinFix(parts, path)
}

// quotaFix is the remedy for a provider capped by its plan's reported
// quota: pause later, a few points past where the plan stands. Nothing when
// the plan itself is out, or the threshold is already 100%: no edit to
// budgets.yaml buys quota the provider will refuse.
func quotaFix(provider string, pb ProviderBudget, usedPct float64, path string) string {
	if usedPct >= 100 || pb.ThresholdPct >= 100 {
		return ""
	}
	next := math.Min(100, math.Ceil(math.Max(pb.ThresholdPct, usedPct))+5)
	return joinFix([]string{fmt.Sprintf("`orch budget set %s --threshold %g`", provider, next)}, path)
}

func joinFix(parts []string, path string) string {
	if path != "" {
		parts = append(parts, "edit "+path)
	}
	return strings.Join(parts, ", or ")
}

// Notice is the line `orch run` prints when a provider starts deferring
// work — once per provider per capped episode, not per task: what is over,
// in which window, when its ready tasks go again (in now's location, the
// operator's clock), and what to change to dispatch sooner.
func Notice(provider string, d Decision, now time.Time) string {
	var b strings.Builder
	b.WriteString("note: budget — ")
	b.WriteString(d.Reason)
	if d.WindowHours > 0 {
		fmt.Fprintf(&b, " in its %sh window", trimNumber(d.WindowHours))
	}
	fmt.Fprintf(&b, "; %s's ready tasks wait until %s. ", provider, ResetPhrase(d.ResetAt, now))
	if d.Fix == "" {
		b.WriteString("Nothing in budgets.yaml changes that: the plan itself is out until then.")
	} else {
		b.WriteString("To dispatch sooner: " + d.Fix + ".")
	}
	return b.String()
}

// ResetPhrase is when a wait ends, for a person: "about 14:20 (in 2h 14m)"
// today, "about Tue Sep 15 09:00 (in 68h 54m)" another day, in now's
// location; "the window frees" when there is no estimate.
func ResetPhrase(resetAt, now time.Time) string {
	if resetAt.IsZero() {
		return "the window frees"
	}
	return fmt.Sprintf("about %s (in %s)", ResetClock(resetAt, now), FormatResetETA(resetAt, now))
}

// ResetClock is a reset as a wall clock in now's location: "14:20" today,
// "Tue Sep 15 09:00" another day.
func ResetClock(resetAt, now time.Time) string {
	local := resetAt.In(now.Location())
	if y, m, d := local.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
		return local.Format("Mon Jan 2 15:04")
	}
	return local.Format("15:04")
}

func trimNumber(f float64) string { return fmt.Sprintf("%g", f) }

// DispatchSize is what one dispatch to a provider weighs in its window, as
// recorded: the median of N spend rows.
type DispatchSize struct {
	Median int
	N      int
}

// minMeasured is how many recorded dispatches a median needs before it is
// trusted over config.yaml's typical_dispatch_tokens.
const minMeasured = 5

// MedianDispatch is the median weighted size of the rows that reported any
// usage; rows with none say nothing about a dispatch's size.
func MedianDispatch(rows []state.Spend) DispatchSize {
	var sizes []float64
	for _, r := range rows {
		if w := WeightedTokens(r); w > 0 {
			sizes = append(sizes, w)
		}
	}
	if len(sizes) == 0 {
		return DispatchSize{}
	}
	sort.Float64s(sizes)
	return DispatchSize{Median: int(sizes[len(sizes)/2]), N: len(sizes)}
}

// Undersized is a provider whose cap cannot hold two typical dispatches, so
// its work runs one at a time per window.
type Undersized struct {
	Provider string
	Budget   ProviderBudget
	// Typical is the dispatch size compared against; Measured is how many
	// recorded dispatches it is the median of, 0 when it is config.yaml's
	// typical_dispatch_tokens.
	Typical  int
	Measured int
	// Suggest is a token_budget whose cap holds two.
	Suggest int
}

// UndersizedWindows returns the providers whose cap — token_budget at
// threshold_pct, what the gate compares — is below two typical dispatches,
// in name order. A provider's recorded median (sizes, from at least
// minMeasured dispatches) is its typical dispatch; otherwise typical is.
//
// A divergence from Python's warn_undersized_presets, which compared
// token_budget itself: claude's old 800,000 at 60% passed that with a 300k
// dispatch while pausing at 480k, after one.
func UndersizedWindows(cfg *Config, typical int, sizes map[string]DispatchSize) []Undersized {
	if cfg == nil {
		return nil
	}
	var out []Undersized
	for _, provider := range cfg.Names() {
		pb := cfg.Providers[provider]
		size, measured := typical, 0
		if s, ok := sizes[provider]; ok && s.N >= minMeasured {
			size, measured = s.Median, s.N
		}
		if size <= 0 || pb.Cap() >= 2*float64(size) {
			continue
		}
		out = append(out, Undersized{
			Provider: provider, Budget: pb, Typical: size, Measured: measured,
			Suggest: SuggestTokens(pb, 2*float64(size)),
		})
	}
	return out
}
