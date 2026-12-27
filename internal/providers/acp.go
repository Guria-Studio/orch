package providers

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// ACPProvider runs any Agent Client Protocol agent through orch's own bridge,
// `orch acp run` (internal/acp): a route's cli_model is the agent's id —
// from config.yaml's acp.agents or the ACP registry — and, after a slash,
// the model to set. The bridge answers the agent's permission requests,
// gives it orch's MCP server, and writes the session as JSONL ending in a
// result line, which Parse reads.
type ACPProvider struct{}

func (ACPProvider) Name() model.Backend { return model.BackendACP }

// PromptDelivery is PromptStdin: the bridge reads the prompt on stdin.
func (ACPProvider) PromptDelivery() PromptDelivery { return PromptStdin }

// Argv returns `orch acp run [--config <path>] --agent <cli_model>
// [--effort <effort>]`: the run's config, so the bridge finds acp.agents
// where the run did.
//
// A small route (F28) changes nothing: skills belong to the agent behind the
// bridge, and `orch acp run` has no option for them.
func (ACPProvider) Argv(req Request) []string {
	argv := []string{"orch", "acp", "run"}
	if req.ConfigPath != "" {
		argv = append(argv, "--config", req.ConfigPath)
	}
	argv = append(argv, "--agent", req.Route.CLIModel)
	if req.Route.Effort != nil && *req.Route.Effort != "" {
		argv = append(argv, "--effort", *req.Route.Effort)
	}
	if req.ACPPin != "" {
		argv = append(argv, "--approved-pin", req.ACPPin)
	}
	if req.ACPRunnerDir != "" {
		argv = append(argv, "--runner-dir", req.ACPRunnerDir)
	}
	return argv
}

// acpResult is the bridge's last line (acp.Result).
type acpResult struct {
	Type       string  `json:"type"`
	SessionID  string  `json:"session_id"`
	StopReason string  `json:"stop_reason"`
	Text       string  `json:"text"`
	Cost       float64 `json:"cost"`
	Currency   string  `json:"currency"`
	Error      string  `json:"error"`
}

// Parse reads the bridge's result line: the run succeeds when the bridge
// exited 0 and the turn ended with end_turn. A cost counts only in USD (an
// agent may report credits). ACP reports no token counts, so the engine
// estimates them.
func (ACPProvider) Parse(exitCode int, output []byte) Result {
	r := Result{ExitCode: exitCode, Stdout: string(output)}
	var res *acpResult
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, `{"type":"orch_acp_result"`) {
			continue
		}
		var v acpResult
		if json.Unmarshal([]byte(line), &v) == nil {
			res = &v
		}
	}
	if res != nil {
		r.SessionID, r.Text = res.SessionID, res.Text
		if strings.EqualFold(res.Currency, "USD") {
			r.CostUSD = res.Cost
		}
	}
	r.Success = exitCode == 0 && res != nil && res.Error == "" && res.StopReason == "end_turn"
	if !r.Success {
		switch {
		case res != nil && res.Error != "":
			r.ErrorMessage, r.ErrorStructured = res.Error, true
		case res != nil:
			r.ErrorMessage = fmt.Sprintf("the ACP agent ended its turn with %q (exit=%d)", res.StopReason, exitCode)
		case firstPlainLine(output) != "":
			r.ErrorMessage = firstPlainLine(output)
		default:
			r.ErrorMessage = "orch acp run produced no result"
		}
	}
	return r
}
