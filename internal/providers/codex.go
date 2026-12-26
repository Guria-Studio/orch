package providers

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// CodexProvider adapts the `codex` CLI. Port of dispatcher.py's CodexBackend.
//
// codex >= 0.148 streams JSONL events to **stdout** under `--json`; the `-o`
// file holds only the last message, in markdown. So Parse reads the captured
// log, not the artefact file — dispatcher.py says the same in a comment above
// CodexBackend.wait_result, and the G2.4 brief's "`exec --json -o` with JSONL"
// describes the older schema.
//
// A run succeeds when the process exited 0, no event is an error, and the last
// `turn.*` event is `turn.completed`. The pre-0.148 schema (`task_complete`,
// `step_finish`) is gone and is not accepted.
type CodexProvider struct{}

func (CodexProvider) Name() model.Backend { return model.BackendCodex }

func (CodexProvider) PromptDelivery() PromptDelivery { return PromptStdin }

// Argv returns the argv for `codex exec --skip-git-repo-check --json ...`.
//
// `-C .` is the literal dot, as with claude's `--add-dir`: the engine sets the
// child's working directory.
//
// `-s` / `--sandbox` is deliberately absent. `--approve-for-me` already
// implies the workspace-write sandbox, and codex >= 0.148 rejects the two
// together ("cannot be used with --approve-for-me").
//
// Python writes a `__OUTPUT__<task id>.codex.json` placeholder here that its
// spawn step rewrites in place. Go takes the resolved path in the Request
// instead; DefaultOutputPath builds the value Python's spawn would have
// produced.
func (CodexProvider) Argv(req Request) []string {
	argv := []string{
		"codex",
		"exec",
		"--skip-git-repo-check",
		"--json",
	}
	// No path, no artefact: `-o ""` makes codex exit before it runs (#437).
	if req.OutputPath != "" {
		argv = append(argv, "-o", req.OutputPath)
	}
	argv = append(argv, "-C", ".", "--approve-for-me", "-m", req.Route.CLIModel)
	// codex reads MCP servers from its config.toml, not the project's
	// .mcp.json: hand it orch's, with the variables that name the project,
	// since a worktree sits outside it and codex passes an MCP server only
	// the variables listed here.
	for _, kv := range CodexOrchMCP {
		argv = append(argv, "-c", kv)
	}
	// The route's effort, else the user's ~/.codex/config.toml decides (#388).
	if e := req.Route.Effort; e != nil && *e != "" {
		argv = append(argv, "-c", fmt.Sprintf("model_reasoning_effort=%q", *e))
	}
	// The route's service tier, else ~/.codex/config.toml's (#416).
	if t := req.Route.ServiceTier; t != nil && *t != "" {
		argv = append(argv, "-c", fmt.Sprintf("service_tier=%q", *t))
	}
	// --approve-for-me's workspace-write sandbox lets the agent write its
	// worktree and /tmp only; the project's orch.db is elsewhere (#387).
	for _, dir := range req.WritableDirs {
		argv = append(argv, "--add-dir", dir)
	}
	// A small route (F28): codex leaves its list of skills, the project's too,
	// out of the instructions it sends.
	if req.Route.SmallTasks() {
		argv = append(argv, "-c", "skills.include_instructions=false")
	}
	return argv
}

// CodexOrchMCP is orch's MCP server as codex -c overrides: TOML values, so
// they hold quotes and brackets, but they are constants, never input.
var CodexOrchMCP = []string{
	`mcp_servers.orch.command="orch"`,
	`mcp_servers.orch.args=["mcp"]`,
	`mcp_servers.orch.env_vars=["ORCH_PROJECT_ROOT","ORCH_PROJECT_ID"]`,
}

// DefaultOutputPath is where codex's `-o` artefact goes: beside the dispatch
// log, one file per dispatch. logsDir is the engine's `state/logs`.
func (CodexProvider) DefaultOutputPath(logsDir, taskID string) string {
	return filepath.Join(logsDir, taskID+".codex.json")
}

// codexNonFatalWarnings are messages codex reports as `item.type == "error"`
// that are not failures — the model carries on normally afterwards. Matched as
// substrings, case-sensitively, as in Python.
var codexNonFatalWarnings = []string{
	"Skill descriptions were shortened",
	codexTierNotAdvertised,
}

// codexTierNotAdvertised ends codex's warning for a service_tier the model
// does not offer: "Configured service tier `flex` is not advertised as
// supported for model `gpt-6-astra` and will be omitted from requests." The
// run goes on at the standard tier (#416), and the warning stays in its log.
const codexTierNotAdvertised = "will be omitted from requests"

// Parse reads the JSONL event stream from a finished run's captured output.
func (CodexProvider) Parse(exitCode int, output []byte) Result {
	text := string(output)
	events := jsonlEvents(output)

	hasError := false
	for _, ev := range events {
		if isCodexError(ev) {
			hasError = true
			break
		}
	}

	// The terminal event is the last `turn.*`: turn.completed passes,
	// turn.failed fails, and neither present also fails.
	terminalOK := false
	for i := len(events) - 1; i >= 0; i-- {
		switch events[i].eventType() {
		case "turn.completed":
			terminalOK = true
		case "turn.failed":
			terminalOK = false
		default:
			continue
		}
		break
	}

	success := exitCode == 0 && !hasError && terminalOK
	u := sumCodexUsage(events)

	var errMsg string
	if !success {
		errMsg = codexFailureMessage(events, exitCode)
	}
	var tier string
	if codexDroppedTier(events) {
		tier = "default"
	}

	return Result{
		ExitCode:            exitCode,
		Success:             success,
		CostUSD:             u.cost,
		TokensIn:            u.in,
		CacheReadTokens:     u.cacheRead,
		CacheCreationTokens: u.cacheWrite,
		TokensOut:           u.out,
		ReasoningTokens:     u.reasoning,
		Stdout:              text,
		Text:                codexText(events),
		ErrorMessage:        errMsg,
		ErrorStructured:     !success && slices.ContainsFunc(events, isCodexError),
		SessionID:           codexSessionID(events),
		// A dropped tier is the one tier fact the log states (#580).
		EffectiveServiceTier: tier,
	}
}

// codexText is the text of the last `item.completed` whose item is an
// `agent_message`: the answer codex also writes to its `-o` file.
func codexText(events []event) string {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].eventType() != "item.completed" {
			continue
		}
		if item, ok := asObject(events[i].obj["item"]); ok && asString(item["type"]) == "agent_message" {
			return asString(item["text"])
		}
	}
	return ""
}

// ExtractCost reports the token counts in a captured codex log. Port of
// extract_cost; see sumCodexUsage on why the USD figure is always zero.
func (CodexProvider) ExtractCost(output []byte) (cost float64, tokensIn, tokensOut int) {
	u := sumCodexUsage(jsonlEvents(output))
	return u.cost, u.in, u.out
}

func codexFailureMessage(events []event, exitCode int) string {
	for _, ev := range events {
		if isCodexError(ev) {
			return codexErrorMessage(ev)
		}
	}
	if len(events) == 0 {
		return "codex produced no JSONL events"
	}
	return fmt.Sprintf("codex terminal event was not success (exit=%d)", exitCode)
}

// isCodexError reports whether an event is a fatal codex error: a top-level
// `type: "error"`, or an `item.completed` whose item is itself an error (that
// is how model_not_found arrives). Known non-fatal warnings are excluded.
func isCodexError(ev event) bool {
	switch ev.eventType() {
	case "error":
		return !isCodexNonFatalWarning(pyStr(ev.obj["message"]))
	case "item.completed":
		item, ok := asObject(ev.obj["item"])
		if !ok || asString(item["type"]) != "error" {
			return false
		}
		return !isCodexNonFatalWarning(pyStr(item["message"]))
	default:
		return false
	}
}

func isCodexNonFatalWarning(message string) bool {
	for _, w := range codexNonFatalWarnings {
		if strings.Contains(message, w) {
			return true
		}
	}
	return false
}

// codexErrorMessage renders a readable message from a codex error event.
//
// Python's final fallback is `str(ev)` — a CPython dict repr. This returns the
// raw JSONL line instead: it is what the CLI actually wrote, it is stable, and
// nothing keys on the string (Classify matches substrings that a dict repr
// would not contain either way). Noted in
// docs/history/brainstorm/go-migration-notes.md.
func codexErrorMessage(ev event) string {
	if item, ok := asObject(ev.obj["item"]); ok {
		if msg := item["message"]; pyTruthy(msg) {
			return pyStr(msg)
		}
	}
	if msg := ev.obj["message"]; pyTruthy(msg) {
		return pyStr(msg)
	}
	if errObj, ok := asObject(ev.obj["error"]); ok {
		if msg := errObj["message"]; pyTruthy(msg) {
			return pyStr(msg)
		}
		return pyStr(errObj)
	}
	if err := ev.obj["error"]; pyTruthy(err) {
		return pyStr(err)
	}
	return ev.raw
}

// codexUsage is a run's token counts. in is every input token, as codex's
// input_tokens counts them: cacheRead (cached_input_tokens) and cacheWrite
// (cache_write_input_tokens) are part of it, not added to it (#389).
type codexUsage struct {
	cost                                      float64
	in, cacheRead, cacheWrite, out, reasoning int
}

// sumCodexUsage sums the token counts on every `turn.completed` event.
//
// cost is always 0: codex's JSONL reports tokens but no USD figure, so the
// per-dispatch budget gate does not apply to it. Estimating a price from
// tokens would need the model's rate card, which lives in the dashboard's
// pricing.yaml — the same arrangement Python leaves a note about.
func sumCodexUsage(events []event) codexUsage {
	var u codexUsage
	for _, ev := range events {
		if ev.eventType() != "turn.completed" {
			continue
		}
		usage, ok := asObject(ev.obj["usage"])
		if !ok {
			continue
		}
		u.in += toInt(usage["input_tokens"])
		u.cacheRead += toInt(usage["cached_input_tokens"])
		u.cacheWrite += toInt(usage["cache_write_input_tokens"])
		// output_tokens already counts the reasoning (#417).
		u.out += toInt(usage["output_tokens"])
		u.reasoning += toInt(usage["reasoning_output_tokens"])
	}
	return u
}
