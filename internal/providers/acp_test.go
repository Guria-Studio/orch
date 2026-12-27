package providers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func acpFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "acp", name)) // #nosec G304 -- the package's own fixtures
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A route `backend: acp, cli_model: <agent>[/<model>]` runs orch's own
// bridge, which speaks ACP to the agent; the prompt goes on stdin.
func TestACPArgv(t *testing.T) {
	high := "high"
	got := ACPProvider{}.Argv(Request{Route: model.RouteEntry{Backend: model.BackendACP, CLIModel: "codex-acp/gpt-5.6-luna", Effort: &high}})
	want := []string{"orch", "acp", "run", "--agent", "codex-acp/gpt-5.6-luna", "--effort", "high"}
	if !slices.Equal(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
	// Review of #642: the bridge reads acp.agents from the run's config,
	// which `orch run --config` may have moved off .orchestrator/config.yaml.
	got = ACPProvider{}.Argv(Request{ConfigPath: "/p/alt.yaml", Route: model.RouteEntry{Backend: model.BackendACP, CLIModel: "codex-acp"}})
	want = []string{"orch", "acp", "run", "--config", "/p/alt.yaml", "--agent", "codex-acp"}
	if !slices.Equal(got, want) {
		t.Errorf("argv with a config = %q, want %q", got, want)
	}
	if (ACPProvider{}).PromptDelivery() != PromptStdin {
		t.Error("the bridge reads the prompt on stdin")
	}
}

// The bridge's last line says how the turn ended (a real run: orch acp run
// on opencode 2.4.3's `opencode acp`, opencode/big-pickle).
func TestACPParseSuccess(t *testing.T) {
	r := ACPProvider{}.Parse(0, acpFixture(t, "opencode-2.4.3-ok.jsonl"))
	if !r.Success || r.Text != "OK" || r.SessionID == "" || r.ErrorMessage != "" {
		t.Errorf("result = %+v", r)
	}
}

// How the bridge's result reads: a bridge that could not start the agent
// prints why and exits 2 (a real capture); a turn that did not end with
// end_turn fails; a cost counts only in USD.
func TestACPParse(t *testing.T) {
	line := func(s string) []byte { return []byte(s + "\n") }
	cases := []struct {
		name    string
		exit    int
		out     []byte
		success bool
		errHas  string
		cost    float64
	}{
		{name: "unknown agent", exit: 2, out: acpFixture(t, "unknown-agent.log"), errHas: `acp agent "no-such-agent" is not in acp.agents`},
		{name: "refusal", exit: 1, out: line(`{"type":"orch_acp_result","agent":"x","stop_reason":"refusal","text":""}`), errHas: "refusal"},
		{name: "bridge error", exit: 1, out: line(`{"type":"orch_acp_result","agent":"x","error":"acp session/new: boom"}`), errHas: "acp session/new: boom"},
		{name: "no output", exit: 0, out: nil, errHas: "no result"},
		{name: "USD cost", exit: 0, out: line(`{"type":"orch_acp_result","stop_reason":"end_turn","cost":0.25,"currency":"USD"}`), success: true, cost: 0.25},
		{name: "credits are not dollars", exit: 0, out: line(`{"type":"orch_acp_result","stop_reason":"end_turn","cost":3,"currency":"credits"}`), success: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := ACPProvider{}.Parse(c.exit, c.out)
			if r.Success != c.success || !strings.Contains(r.ErrorMessage, c.errHas) || r.CostUSD != c.cost {
				t.Errorf("result = %+v", r)
			}
		})
	}
}

func TestACPIsRegistered(t *testing.T) {
	if p, err := Get(model.BackendACP); err != nil || p.Name() != model.BackendACP {
		t.Fatalf("Get(acp) = %v, %v", p, err)
	}
}

func TestACPArgvHandsTheCheckedPin(t *testing.T) {
	got := ACPProvider{}.Argv(Request{ACPPin: "abc", Route: model.RouteEntry{Backend: model.BackendACP, CLIModel: "codex-acp"}})
	if want := []string{"orch", "acp", "run", "--agent", "codex-acp", "--approved-pin", "abc"}; !slices.Equal(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
}
