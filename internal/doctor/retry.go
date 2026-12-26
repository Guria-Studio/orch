package doctor

import (
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
)

// CheckRetry warns about retry.<class>.escalate_model, which nothing acts on:
// what changes model is the route. It is here and not in
// `orch validate`, where any warning exits 1 and scripts gate on that.
func CheckRetry(cfg config.Config) Check {
	const name = "config.retry"
	r := cfg.Retry
	var set []string
	for _, c := range []struct {
		class string
		rule  config.RetryRule
	}{
		{"transient", r.Transient},
		{"timeout", r.Timeout},
		{"rate_limit", r.RateLimit},
		{"version_drift", r.VersionDrift},
		{"ci_failed", r.CIFailed},
		{"conflict", r.Conflict},
	} {
		// Whatever its value: false promises the same nothing.
		if c.rule.EscalateModel != nil {
			set = append(set, "retry."+c.class)
		}
	}
	if len(set) == 0 {
		return Check{Name: name, Status: StatusOK, Detail: "no retry class sets a key that does nothing"}
	}
	verb := "sets"
	if len(set) > 1 {
		verb = "set"
	}
	return Check{
		Name:   name,
		Status: StatusWarn,
		Detail: strings.Join(set, ", ") + " " + verb + " escalate_model, a key that does nothing",
		Remediation: "Delete escalate_model. A change of model comes from the route in model_router.yaml: " +
			"escalation_model for some third attempts, fallback_cli_model after a version_drift.",
	}
}
