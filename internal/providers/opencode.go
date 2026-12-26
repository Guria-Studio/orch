package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// OpencodeProvider adapts the `opencode` CLI. Port of dispatcher.py's
// OpencodeBackend.
//
// opencode streams JSONL events to stdout under `--format json`. A run
// succeeds when the process exited 0, no event is a `type:"error"`, and the
// last `step_finish` carries a reason outside opencodeFailureReasons — any
// other reason ("stop", "length", provider-specific values) is a completed
// run.
type OpencodeProvider struct{}

func (OpencodeProvider) Name() model.Backend { return model.BackendOpencode }

func (OpencodeProvider) PromptDelivery() PromptDelivery { return PromptStdin }

// Argv returns the argv for `opencode run --format json --auto --standalone`.
//
// No `--dir`: opencode 2.x removed it ("Unrecognized flag: --dir"), and every
// dispatch failed with no JSONL events. opencode works where it starts — the
// engine sets the child's working directory and PWD to the worktree
// (spawn.go), which covers the older opencode that read $PWD.
//
// Route.CLIModel goes in verbatim, prefix included. Router entries embed the
// provider prefix themselves (`google/gemini-2.5-pro`); there is no separate
// provider field to join. See the note in
// docs/history/brainstorm/go-migration-notes/sonnet-2.md about that prefix not
// resolving against opencode 1.18.30 on an unauthenticated machine.
func (OpencodeProvider) Argv(req Request) []string {
	return []string{
		"opencode",
		"run",
		"--format", "json",
		"--model", req.Route.CLIModel,
		"--auto",
		// A private server that reads Env's OPENCODE_CONFIG_CONTENT;
		// opencode 2.x's background service would not.
		"--standalone",
	}
}

// opencodeConfigVar is the variable opencode merges into its config.
const opencodeConfigVar = "OPENCODE_CONFIG_CONTENT"

// Env hands the agent orch's MCP server (EnvProvider): opencode reads MCP
// servers from its own config, never from .mcp.json. The server inherits the
// agent's environment, ORCH_PROJECT_ROOT included, which names the project
// from a worktree outside it.
//
// A small route (F28) also gets a rule that denies every skill, the project's
// too: opencode does not list a skill it may not load.
func (OpencodeProvider) Env(req Request, env []string) ([]string, error) {
	if req.Route.SmallTasks() {
		return opencodeEnv(env, true, opencodeNoSkills)
	}
	return opencodeEnv(env, true)
}

// opencodeNoSkills is the entry of opencode's `permissions` that denies every
// skill.
var opencodeNoSkills = map[string]any{"action": "skill", "resource": "*", "effect": "deny"}

// OpencodeEnvWithoutOrchMCP turns orch's MCP server off, the dispatch's and
// one in the user's opencode.json alike, for a run that must not change
// tasks: orch ci review's.
func OpencodeEnvWithoutOrchMCP(env []string) ([]string, error) {
	return opencodeEnv(env, false)
}

// opencodeEnv is OPENCODE_CONFIG_CONTENT with mcp.orch set, on or off, rules
// added to `permissions`, and everything else the operator's own value holds —
// permissions, other MCP servers — kept as written, byte for byte. The rules go
// after the operator's, because opencode applies the last one that matches, and
// they win over an older `permission` key too. They do not win over the
// permissions of a single agent, in any opencode.json: opencode puts those after
// all the global ones. A value it cannot read is an error, never dropped.
//
// cfg only checks the value. Encoding it again would sort its keys, and in
// opencode's `permission` the last pattern that matches wins.
func opencodeEnv(env []string, enabled bool, rules ...any) ([]string, error) {
	cfg := map[string]any{}
	raw := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == opencodeConfigVar {
			raw = v // the last one is what the child would see
		}
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil || cfg == nil {
			reason := "null"
			if err != nil {
				reason = err.Error()
			}
			return nil, fmt.Errorf("%s in the environment is not a JSON object orch can add its MCP server to (%s): fix or unset it", opencodeConfigVar, reason)
		}
	} else {
		raw = "{}"
	}
	if v, ok := cfg["mcp"]; ok {
		if _, isObject := v.(map[string]any); !isObject {
			return nil, fmt.Errorf("%s in the environment has an \"mcp\" that is not an object: fix or unset it", opencodeConfigVar)
		}
	}
	if v, ok := cfg["permissions"]; ok && len(rules) > 0 {
		if _, isList := v.([]any); !isList {
			return nil, fmt.Errorf("%s in the environment has a \"permissions\" that is not a list: fix or unset it", opencodeConfigVar)
		}
	}
	orch, err := json.Marshal(map[string]any{"type": "local", "command": []string{"orch", "mcp"}, "enabled": enabled})
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", opencodeConfigVar, err)
	}
	before, mcp, after, err := cutJSONKey(raw, "mcp")
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", opencodeConfigVar, err)
	}
	if mcp == "" {
		mcp = "{}"
	}
	mcpBefore, _, mcpAfter, err := cutJSONKey(mcp, "orch")
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", opencodeConfigVar, err)
	}
	out := before + mcpBefore + string(orch) + mcpAfter + after
	if len(rules) > 0 {
		if out, err = appendPermissions(out, rules); err != nil {
			return nil, fmt.Errorf("encoding %s: %w", opencodeConfigVar, err)
		}
	}
	return []string{opencodeConfigVar + "=" + out}, nil
}

// appendPermissions is obj with rules at the end of its `permissions` list,
// created when there is none. obj's `permissions`, when it has one, is a list.
func appendPermissions(obj string, rules []any) (string, error) {
	added, err := json.Marshal(rules)
	if err != nil {
		return "", err
	}
	before, list, after, err := cutJSONKey(obj, "permissions")
	if err != nil {
		return "", err
	}
	if list == "" {
		return before + string(added) + after, nil
	}
	head := list[:len(list)-1] // everything but the final `]`
	if strings.TrimSpace(head[1:]) != "" {
		head += ","
	}
	return before + head + string(added[1:]) + after, nil
}

// cutJSONKey cuts obj, the text of a valid JSON object, around key's value:
// before + a new value + after is obj with that value and every other byte as
// it was. Without the key, value is "" and before ends in the key, added last.
// Of a key written twice it is the last one, the one a reader keeps. key goes
// in as it is: a plain word.
func cutJSONKey(obj, key string) (before, value, after string, err error) {
	dec := json.NewDecoder(strings.NewReader(obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", "", "", errors.New("not a JSON object")
	}
	start, end := int64(0), int64(0)
	last, comma := dec.InputOffset(), ""
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return "", "", "", err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return "", "", "", err
		}
		last, comma = dec.InputOffset(), ","
		if name == key {
			start, end = last-int64(len(v)), last
		}
	}
	if end == 0 {
		return obj[:last] + comma + `"` + key + `":`, "", obj[last:], nil
	}
	return obj[:start], obj[start:end], obj[end:], nil
}

// opencodeFailureReasons are the terminal `step_finish` reasons that mean the
// run did not complete. Ordered as Python's `sorted(...)` renders them, because
// the failure message quotes the set.
var opencodeFailureReasons = []string{"aborted", "canceled", "cancelled", "error"}

func isOpencodeFailureReason(reason string) bool {
	for _, r := range opencodeFailureReasons {
		if reason == r {
			return true
		}
	}
	return false
}

// Parse reads the JSONL event stream from a finished run's captured output.
func (OpencodeProvider) Parse(exitCode int, output []byte) Result {
	text := string(output)
	events := jsonlEvents(output)

	hasError := false
	var errEvent *event
	for i := range events {
		if events[i].eventType() == "error" {
			hasError = true
			errEvent = &events[i]
			break
		}
	}

	// The terminal event is the last step_finish. Absent entirely, the run
	// failed: Python distinguishes that from a failure reason in its message.
	terminalOK := false
	haveTerminal := false
	terminalReason := ""
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].eventType() != "step_finish" {
			continue
		}
		haveTerminal = true
		terminalReason = asString(stepFinishPayload(events[i])["reason"])
		terminalOK = !isOpencodeFailureReason(terminalReason)
		break
	}

	success := exitCode == 0 && !hasError && terminalOK
	cost, tokensIn, tokensOut, reasoning := sumStepFinishCosts(events)
	cacheRead, cacheWrite := sumStepFinishCache(events)

	// Issue #8: a stream with step_finish events but no usage numbers is a
	// provider that does not report tokens, not a run that did no work.
	// Marking it estimated is what keeps the budget guardrail from reading
	// free work into a zero spend. Python also warns once per (backend,
	// model) here; the warning is the engine's to emit, since a pure parser
	// has nowhere to keep the "once" and no logger to write to.
	estimated := hasAnyStepFinish(events) && tokensIn == 0 && tokensOut == 0

	var errMsg string
	if !success {
		switch {
		case errEvent != nil:
			errMsg = opencodeErrorMessage(*errEvent)
		case len(events) == 0:
			errMsg = "opencode produced no JSONL events"
		case !haveTerminal:
			errMsg = fmt.Sprintf(
				"opencode did not emit a terminal step_finish event (exit=%d)",
				exitCode)
		default:
			errMsg = fmt.Sprintf(
				"opencode step_finish reason=%q is in failure set [%s] (exit=%d)",
				terminalReason, strings.Join(opencodeFailureReasons, " "), exitCode)
		}
	}

	return Result{
		ExitCode:            exitCode,
		Success:             success,
		CostUSD:             cost,
		TokensIn:            tokensIn,
		TokensOut:           tokensOut,
		ReasoningTokens:     reasoning,
		CacheReadTokens:     cacheRead,
		CacheCreationTokens: cacheWrite,
		Stdout:              text,
		Text:                opencodeText(events),
		ErrorMessage:        errMsg,
		ErrorStructured:     !success && errEvent != nil,
		Estimated:           estimated,
	}
}

// opencodeText joins the `text` parts of the last message that has any. A
// message that called tools in between has several; earlier messages are the
// model thinking aloud before its answer.
func opencodeText(events []event) string {
	var message string
	var parts []string
	for _, ev := range events {
		if ev.eventType() != "text" {
			continue
		}
		part, ok := asObject(ev.obj["part"])
		if !ok {
			continue
		}
		if id := asString(part["messageID"]); id != message {
			message, parts = id, nil
		}
		parts = append(parts, asString(part["text"]))
	}
	return strings.Join(parts, "\n")
}

// ExtractCost reports cost and token counts in a captured opencode log.
func (OpencodeProvider) ExtractCost(output []byte) (cost float64, tokensIn, tokensOut int) {
	cost, tokensIn, tokensOut, _ = sumStepFinishCosts(jsonlEvents(output))
	return cost, tokensIn, tokensOut
}

// opencodeErrorMessage renders the operator-facing reason from an error event.
//
// Divergence from Python, deliberate. dispatcher.py reads `error.message` and
// falls back to `str(error)` — a CPython dict repr of the whole object. Real
// opencode 1.18.30 puts the human sentence one level deeper, in
// `error.data.message` (testdata/opencode/1.18.30/unknown-model.json), so
// Python's first branch never hits and every opencode error reaches the
// operator as a dict repr. Reading `data.message` first fixes that; the
// Python-shaped `message` is still honoured, and the raw line is the last
// resort for the same reason codexErrorMessage uses it. Logged as bug 28 in
// docs/history/brainstorm/go-migration-notes/sonnet-2.md.
func opencodeErrorMessage(ev event) string {
	errObj, ok := asObject(ev.obj["error"])
	if !ok {
		if err := ev.obj["error"]; pyTruthy(err) {
			return pyStr(err)
		}
		return ev.raw
	}
	if data, ok := asObject(errObj["data"]); ok {
		if msg := data["message"]; pyTruthy(msg) {
			return pyStr(msg)
		}
	}
	if msg := errObj["message"]; pyTruthy(msg) {
		return pyStr(msg)
	}
	return pyStr(errObj)
}

// stepFinishPayload returns the level of a step_finish event that holds the
// payload keys, tolerating the schema drift Python documents.
//
// Real opencode wraps `cost`, `tokens` and `reason` in an inner `part` object;
// older fixtures put them at the top level. `part` wins when both exist.
func stepFinishPayload(ev event) map[string]any {
	part, ok := asObject(ev.obj["part"])
	if !ok {
		return ev.obj
	}
	for _, k := range []string{"cost", "tokens", "reason"} {
		if _, present := part[k]; present {
			return part
		}
	}
	return ev.obj
}

// sumStepFinishCosts sums cost and token counts over every step_finish event.
//
// Python shares this helper between codex and opencode; in Go only opencode
// uses it, because codex 0.154 reports usage on `turn.completed` instead (see
// sumCodexUsage).
func sumStepFinishCosts(events []event) (cost float64, tokensIn, tokensOut, reasoning int) {
	for _, ev := range events {
		if ev.eventType() != "step_finish" {
			continue
		}
		payload := stepFinishPayload(ev)
		cost += toFloat(payload["cost"])
		tokens, ok := asObject(payload["tokens"])
		if !ok {
			continue
		}
		// Cache reads and writes are input the model processed, and opencode
		// reports them outside `input`: in the 1.18.30 capture `total` is
		// input + output + cache.read. Python counted `input` only.
		tokensIn += toInt(tokens["input"])
		if cache, ok := asObject(tokens["cache"]); ok {
			tokensIn += toInt(cache["read"]) + toInt(cache["write"])
		}
		// Reasoning is output the model is billed for, and opencode reports
		// it outside `output`: in the 1.18.32 captures `total` is input +
		// output + reasoning + cache.read (#417).
		reasoning += toInt(tokens["reasoning"])
		tokensOut += toInt(tokens["output"]) + toInt(tokens["reasoning"])
	}
	return cost, tokensIn, tokensOut, reasoning
}

// sumStepFinishCache sums the cache part of the input tokens: `tokens.cache`
// `read` and `write`, which sumStepFinishCosts already counts in tokensIn.
func sumStepFinishCache(events []event) (read, write int) {
	for _, ev := range events {
		if ev.eventType() != "step_finish" {
			continue
		}
		tokens, _ := asObject(stepFinishPayload(ev)["tokens"])
		if cache, ok := asObject(tokens["cache"]); ok {
			read += toInt(cache["read"])
			write += toInt(cache["write"])
		}
	}
	return read, write
}

func hasAnyStepFinish(events []event) bool {
	for _, ev := range events {
		if ev.eventType() == "step_finish" {
			return true
		}
	}
	return false
}
