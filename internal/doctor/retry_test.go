package doctor

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

func TestCheckRetry(t *testing.T) {
	yes, no, three := true, false, 3
	for _, tc := range []struct {
		name  string
		retry config.Retry
		// classes is what the warning names, in order; empty means ok.
		classes string
	}{
		{name: "no key", retry: config.Retry{}},
		{name: "a class with only max_attempts", retry: config.Retry{
			RateLimit: config.RetryRule{MaxAttempts: &three},
		}},
		{name: "one class", retry: config.Retry{
			VersionDrift: config.RetryRule{EscalateModel: &yes},
		}, classes: "retry.version_drift sets"},
		{name: "two classes, in the struct's order", retry: config.Retry{
			Conflict: config.RetryRule{EscalateModel: &yes},
			Timeout:  config.RetryRule{EscalateModel: &yes},
		}, classes: "retry.timeout, retry.conflict set"},
		{name: "false warns too", retry: config.Retry{
			Transient: config.RetryRule{EscalateModel: &no},
		}, classes: "retry.transient sets"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckRetry(config.Config{Retry: tc.retry})
			if got.Name != "config.retry" {
				t.Errorf("name = %q", got.Name)
			}
			if tc.classes == "" {
				if got.Status != StatusOK || got.Remediation != "" {
					t.Errorf("check = %+v, want ok with nothing to do", got)
				}
				return
			}
			if got.Status != StatusWarn {
				t.Errorf("status = %q, want warn", got.Status)
			}
			if want := tc.classes + " escalate_model, a key that does nothing"; got.Detail != want {
				t.Errorf("detail = %q, want %q", got.Detail, want)
			}
			for _, part := range []string{"Delete", "model_router.yaml", "escalation_model",
				"fallback_cli_model after a version_drift"} {
				if !strings.Contains(got.Remediation, part) {
					t.Errorf("remediation = %q, want it to say %q", got.Remediation, part)
				}
			}
		})
	}
}
