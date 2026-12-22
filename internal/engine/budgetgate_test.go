package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/state"
)

type unreportedSpend struct{}

func (unreportedSpend) SpendSince(_ context.Context, backend string, _ time.Time) ([]state.Spend, error) {
	return []state.Spend{{TS: state.FormatTS(time.Now().Add(-time.Minute)), Backend: backend, Estimated: true}}, nil
}

// The run's gate weighs a dispatch that reported nothing at the fallback,
// not at typical_dispatch_tokens: a new project's 400,000 is a claude-sized
// figure, and charging it to every silent gemini or opencode dispatch
// doubled what they used to count.
func TestRunGateDoesNotWeighUnreportedDispatchesAsTypical(t *testing.T) {
	dir := t.TempDir()
	body := "presets:\n  conservative:\n    gemini:\n      window_hours: 24\n      token_budget: 2000000\n      threshold_pct: 70\n"
	if err := os.WriteFile(filepath.Join(dir, "budgets.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.TypicalDispatchToken = 400_000
	paths := config.Paths{Root: dir, ConfigYAML: filepath.Join(dir, "config.yaml")}
	g := NewBudgetGate(paths, cfg, unreportedSpend{}, io.Discard)
	if g == nil {
		t.Fatal("no gate from a budgets.yaml that exists")
	}
	snap, err := g.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := snap["gemini"].TokensUsed; got != 200_000 {
		t.Errorf("one unreported gemini dispatch weighs %d, want the 200,000 fallback", got)
	}
}
