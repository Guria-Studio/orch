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

// A bridge that could not start the agent prints why and exits 2.
func TestACPParseFailures(t *testing.T) {
	r := ACPProvider{}.Parse(2, acpFixture(t, "unknown-agent.log"))
	if r.Success || !strings.Contains(r.ErrorMessage, `acp agent "no-such-agent" is not in acp.agents`) {
		t.Errorf("unknown agent = %+v", r)
	}
	refused := []byte(`{"type":"orch_acp_result","agent":"x","stop_reason":"refusal","text":""}` + "\n")
	if r := (ACPProvider{}).Parse(1, refused); r.Success || !strings.Contains(r.ErrorMessage, "refusal") {
		t.Errorf("refusal = %+v", r)
	}
	failed := []byte(`{"type":"orch_acp_result","agent":"x","error":"acp session/new: boom"}` + "\n")
	if r := (ACPProvider{}).Parse(1, failed); r.Success || r.ErrorMessage != "acp session/new: boom" {
		t.Errorf("error = %+v", r)
	}
	if r := (ACPProvider{}).Parse(0, nil); r.Success {
		t.Errorf("no output = %+v", r)
	}
	usd := []byte(`{"type":"orch_acp_result","stop_reason":"end_turn","cost":0.25,"currency":"USD"}` + "\n")
	if r := (ACPProvider{}).Parse(0, usd); !r.Success || r.CostUSD != 0.25 {
		t.Errorf("USD cost = %+v", r)
	}
	credits := []byte(`{"type":"orch_acp_result","stop_reason":"end_turn","cost":3,"currency":"credits"}` + "\n")
	if r := (ACPProvider{}).Parse(0, credits); r.CostUSD != 0 {
		t.Errorf("a cost in credits is not dollars: %+v", r)
	}
}

func TestACPIsRegistered(t *testing.T) {
	if p, err := Get(model.BackendACP); err != nil || p.Name() != model.BackendACP {
		t.Fatalf("Get(acp) = %v, %v", p, err)
	}
}
