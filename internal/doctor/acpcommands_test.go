package doctor

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acpgate"
)

// acp is orch's own bridge, not a program on PATH: a project with an acp
// route must not be told it cannot run for lack of a CLI called acp.
func TestAnACPRouteNeedsNoCLICalledACP(t *testing.T) {
	withNoBin(t)
	for _, c := range CheckBackends([]string{"acp"}) {
		if c.Status == StatusError {
			t.Errorf("%+v", c)
		}
	}
	for _, c := range CheckCLIVersions(t.Context(), []string{"acp"}, nil) {
		if strings.Contains(c.Detail, "PATH") {
			t.Errorf("%+v", c)
		}
	}
	defaults := map[string]string{"standard": "acp/opencode/big-pickle"}
	if c := CheckDefaultModels(defaults, func(string) string { return "acp" }); c.Status != StatusOK {
		t.Errorf("%+v", c)
	}
}

// What an acp route does need is the program that starts its agent.
func TestCheckACPCommands(t *testing.T) {
	withFakeBin(t)
	own := []acpgate.Use{{Task: "T1", Agent: "mine"}}
	for name, tc := range map[string]struct {
		configured map[string][]string
		uses       []acpgate.Use
		want       Status
		detail     string
	}{
		"its command is there":     {map[string][]string{"mine": {"claude", "acp"}}, own, StatusOK, "claude"},
		"its command is missing":   {map[string][]string{"mine": {"no-such-agent"}}, own, StatusError, "no-such-agent"},
		"npx is missing":           {nil, []acpgate.Use{{Task: "T1", Agent: "codex-acp"}}, StatusError, "npx"},
		"only a run would move it": {map[string][]string{"mine": {"no-such-agent"}}, []acpgate.Use{{Agent: "mine"}}, StatusWarn, "no-such-agent"},
		"an id nobody knows":       {nil, own, StatusError, "not in acp.agents"},
	} {
		c, ok := CheckACPCommands(t.TempDir(), tc.configured, tc.uses)
		if !ok || c.Status != tc.want || !strings.Contains(c.Detail, tc.detail) {
			t.Errorf("%s: %+v %v", name, c, ok)
		}
	}
	if c, ok := CheckACPCommands(t.TempDir(), nil, nil); ok {
		t.Errorf("no acp tasks, yet %+v", c)
	}
}
