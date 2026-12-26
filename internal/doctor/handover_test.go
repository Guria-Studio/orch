package doctor

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

func TestCheckHandover(t *testing.T) {
	small := model.TaskSizeSmall
	// routes has a small pi route escalating to `to`, when it is not empty.
	routes := func(size *string, to string) router.Router {
		qwen := model.RouteEntry{Backend: model.BackendPi, TaskSize: size}
		if to != "" {
			qwen.EscalationModel = &to
		}
		return router.Router{
			"pi/qwen":       qwen,
			"pi/other":      {Backend: model.BackendPi, TaskSize: size},
			"claude/sonnet": {Backend: model.BackendClaude},
			"codex/gpt":     {Backend: model.BackendCodex},
			"opencode/big":  {Backend: model.BackendOpencode},
		}
	}
	for _, tc := range []struct {
		name       string
		routes     router.Router
		handoverTo []string
		absent     bool
		// warns are what the warning names; empty means ok.
		warns []string
	}{
		{name: "no small route", routes: routes(nil, "opencode/big"), handoverTo: []string{"opencode/big"}, absent: true},
		{name: "nothing written", routes: routes(&small, ""), absent: true},
		{name: "claude and codex", routes: routes(&small, "claude/sonnet"), handoverTo: []string{"codex/gpt", "claude/sonnet"}},
		{name: "escalation_model", routes: routes(&small, "opencode/big"),
			warns: []string{"entry 'pi/qwen' has escalation_model 'opencode/big', backend opencode"}},
		{name: "handover_to", routes: routes(&small, ""), handoverTo: []string{"claude/sonnet", "pi/other", "claude/nope"},
			warns: []string{"supervision.handover_to names 'pi/other', backend pi",
				"supervision.handover_to names 'claude/nope', which is not a route"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Supervision: config.Supervision{HandoverTo: tc.handoverTo}}
			got, ok := CheckHandover(cfg, tc.routes)
			if ok == tc.absent {
				t.Fatalf("ok = %v, check = %+v", ok, got)
			}
			if tc.absent {
				return
			}
			if got.Name != "config.handover" {
				t.Errorf("name = %q", got.Name)
			}
			if len(tc.warns) == 0 {
				if got.Status != StatusOK || got.Remediation != "" {
					t.Errorf("check = %+v, want ok with nothing to do", got)
				}
				return
			}
			if got.Status != StatusWarn || got.Remediation == "" {
				t.Errorf("check = %+v, want a warning with a remediation", got)
			}
			for _, want := range tc.warns {
				if !strings.Contains(got.Detail, want) {
					t.Errorf("detail = %q, want it to say %q", got.Detail, want)
				}
			}
		})
	}
}
