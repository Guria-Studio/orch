package ci

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
)

// runnerFunc is a contract.Runner that is just its answer.
type runnerFunc func() (contract.Outcome, error)

func (f runnerFunc) Run(context.Context, contract.Dispatch) (contract.Outcome, error) { return f() }

// TestAskOnceSaysWhyTheProviderWasStopped (#992): a timeout and a cancelled
// caller are told apart, and neither is hidden by the error the runner adds
// when the spend cannot be recorded. That error is logged instead of lost.
func TestAskOnceSaysWhyTheProviderWasStopped(t *testing.T) {
	timedOut := contract.Outcome{TimedOut: true, Result: providers.Result{ErrorMessage: "orchestrator timeout after 600s"}}
	noSpend := errors.New("record spend for T-1: database is locked")
	for _, tc := range []struct {
		name     string
		cancel   bool
		err      error
		timedOut bool
	}{
		{"timed out", false, nil, true},
		{"timed out, spend not recorded", false, noSpend, true},
		{"cancelled as it timed out", true, nil, false},
		{"cancelled, spend not recorded", true, noSpend, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			defer slog.SetDefault(old)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			_, err := AskOnce(ctx, runnerFunc(func() (contract.Outcome, error) {
				if tc.cancel {
					cancel()
				}
				return timedOut, tc.err
			}), "T-1", model.RouteEntry{Backend: model.BackendClaude}, "prompt", 10*time.Minute)

			var te *TimeoutError
			if got := errors.As(err, &te); got != tc.timedOut || errors.Is(err, context.Canceled) != tc.cancel {
				t.Errorf("err = %v; want a timeout: %v, cancelled: %v", err, tc.timedOut, tc.cancel)
			}
			if got := strings.Contains(log.String(), "database is locked"); got != (tc.err != nil) {
				t.Errorf("log = %q; want the runner's own error in it: %v", log.String(), tc.err != nil)
			}
		})
	}
}
