package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

func TestDashboardURLReadsTheBanner(t *testing.T) {
	banner := "Orch dashboard running on http://127.0.0.1:43123\n  localhost: http://127.0.0.1:43123\n"
	if got := dashboardURL(strings.NewReader(banner), time.Second); got != "http://127.0.0.1:43123" {
		t.Errorf("got %q", got)
	}
	if got := dashboardURL(strings.NewReader("listening\n"), time.Second); got != "" {
		t.Errorf("no banner: got %q, want empty", got)
	}
	r, w := io.Pipe()
	defer func() { _ = w.Close() }()
	if got := dashboardURL(r, 50*time.Millisecond); got != "" {
		t.Errorf("silent dashboard: got %q, want empty", got)
	}
}

// start plans with the CLI the project's premium default names when it can
// plan, else claude, else codex; a project with neither is told before
// anything starts, and what it would need.
func TestPickPlannerPrefersTheProjectsPremiumCLI(t *testing.T) {
	on := func(bs ...model.Backend) func(model.Backend) bool {
		return func(b model.Backend) bool {
			for _, x := range bs {
				if x == b {
					return true
				}
			}
			return false
		}
	}
	for _, tc := range []struct {
		name      string
		preferred model.Backend
		onPath    []model.Backend
		want      model.Backend
	}{
		{"premium codex, both installed", model.BackendCodex, []model.Backend{model.BackendClaude, model.BackendCodex}, model.BackendCodex},
		{"premium claude, both installed", model.BackendClaude, []model.Backend{model.BackendClaude, model.BackendCodex}, model.BackendClaude},
		{"premium gemini cannot plan: claude", model.BackendGemini, []model.Backend{model.BackendGemini, model.BackendClaude}, model.BackendClaude},
		{"premium claude not installed: codex", model.BackendClaude, []model.Backend{model.BackendCodex}, model.BackendCodex},
	} {
		got, err := pickPlanner(tc.preferred, on(tc.onPath...))
		if err != nil || got.backend != tc.want {
			t.Errorf("%s: pickPlanner = %v, %v; want %s", tc.name, got.backend, err, tc.want)
		}
	}
	_, err := pickPlanner(model.BackendGemini, on(model.BackendGemini))
	if err == nil || !strings.Contains(err.Error(), "claude (Claude Code) or codex") {
		t.Errorf("no planner: err = %v, want one naming claude or codex", err)
	}
}

func TestPremiumBackendReadsTheMeta(t *testing.T) {
	meta := model.Meta{Extra: map[string]json.RawMessage{"default_premium_model": json.RawMessage(`"codex/gpt-5.6"`)}}
	if got := premiumBackend(meta); got != model.BackendCodex {
		t.Errorf("premiumBackend = %q, want codex", got)
	}
	if got := premiumBackend(model.Meta{}); got != "" {
		t.Errorf("premiumBackend of no meta = %q, want empty", got)
	}
}
