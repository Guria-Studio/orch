package providers

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func opencodeRoute(cliModel string) model.RouteEntry {
	return model.RouteEntry{Backend: model.BackendOpencode, CLIModel: cliModel}
}

func TestOpencodeArgv(t *testing.T) {
	argv := OpencodeProvider{}.Argv(Request{
		TaskID: "F1.T1",
		Route:  opencodeRoute("deepseek/deepseek-v4-flash"),
		Cwd:    "/abs/worktree",
	})

	want := []string{
		"opencode", "run",
		"--format", "json",
		"--model", "deepseek/deepseek-v4-flash",
		"--auto",
		"--standalone",
	}
	if len(argv) != len(want) {
		t.Fatalf("argv = %q, want %q", argv, want)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Fatalf("argv = %q, want %q", argv, want)
		}
	}
}

// TestOpencodeArgvPassesModelVerbatim pins that the provider prefix survives.
// Router entries carry it themselves and there is no second field to join, so
// stripping or rewriting it here would silently change which model runs.
func TestOpencodeArgvPassesModelVerbatim(t *testing.T) {
	argv := OpencodeProvider{}.Argv(Request{
		Route: opencodeRoute("google/gemini-2.5-pro"),
		Cwd:   "/w",
	})
	if !contains(argv, "google/gemini-2.5-pro") {
		t.Errorf("argv = %q, want the model verbatim with its prefix", argv)
	}
}

// TestOpencodeParseRealSuccess reads a real opencode 1.18.30 run.
//
// The cost is genuinely 0 there (a free-tier model) while both token counts
// are non-zero, which is the case that separates "no telemetry" from "no
// charge": Estimated must stay false.
func TestOpencodeParseRealSuccess(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "success.json")
	res := OpencodeProvider{}.Parse(0, out)

	if !res.Success {
		t.Fatalf("want success, got failure: %q", res.ErrorMessage)
	}
	if res.ErrorMessage != "" {
		t.Errorf("ErrorMessage = %q, want empty", res.ErrorMessage)
	}
	// input (9717) plus cache.read (1792) plus cache.write (0): the capture's
	// own tokens.total is 11524 = 11509 + output 15.
	if res.TokensIn != 11509 || res.TokensOut != 15 {
		t.Errorf("tokens = (%d,%d), want (11509,15)", res.TokensIn, res.TokensOut)
	}
	if res.CacheReadTokens != 1792 || res.CacheCreationTokens != 0 {
		t.Errorf("cache read/write = %d/%d, want 1792/0", res.CacheReadTokens, res.CacheCreationTokens)
	}
	if res.CostUSD != 0 {
		t.Errorf("CostUSD = %v, want 0", res.CostUSD)
	}
	if res.Estimated {
		t.Error("Estimated = true, want false — the run reported usage; a zero " +
			"cost on a free model is not missing telemetry")
	}
}

// TestOpencodeParseRealUnknownModel is the regression for bug 28. The real
// error envelope nests its sentence in error.data.message; Python reads
// error.message, which is absent, and falls back to a CPython dict repr.
// Asserting on a sentence is what catches a regression back to the repr.
func TestOpencodeParseRealUnknownModel(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "unknown-model.json")
	res := OpencodeProvider{}.Parse(1, out)

	if res.Success {
		t.Fatal("want failure")
	}
	// Python takes the FIRST error event, and so does this. Which one that is
	// matters more than it looks: opencode 1.18.30 emits a generic
	// "Unexpected server error" before the specific diagnosis, so the
	// operator is shown the useless one. Preferring a later, more specific
	// event would be a heuristic nobody asked for and would move what
	// Classify reads, so the behaviour is ported as-is and the observation
	// lives in docs/history/brainstorm/go-migration-notes/sonnet-2.md instead.
	if res.ErrorMessage != "Unexpected server error. Check server logs for details." {
		t.Errorf("ErrorMessage = %q, want the first error event's sentence",
			res.ErrorMessage)
	}
	if strings.Contains(res.ErrorMessage, "map[") ||
		strings.Contains(res.ErrorMessage, "UnknownError") {
		t.Errorf("ErrorMessage = %q — that is the whole error object, not its "+
			"message; bug 28 is back", res.ErrorMessage)
	}
}

// TestOpencodeRealUnknownModelHidesTheUsefulSentence pins the observation
// above as a fact about the fixture rather than a claim in a comment: the
// sentence an operator actually needs is in the stream, just not in the event
// the parser reports. If a future opencode stops emitting the generic error
// first, this fails and the note can be closed.
func TestOpencodeRealUnknownModelHidesTheUsefulSentence(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "unknown-model.json")

	events := jsonlEvents(out)
	var errors []string
	for _, ev := range events {
		if ev.eventType() == "error" {
			errors = append(errors, opencodeErrorMessage(ev))
		}
	}
	if len(errors) != 2 {
		t.Fatalf("want 2 error events, got %d: %q", len(errors), errors)
	}
	if !strings.Contains(errors[1], "Model not found: no-such-model-xyz") {
		t.Errorf("second error = %q, want the specific diagnosis", errors[1])
	}
}

// TestOpencodeParseInsufficientBalance is a real capture of a paid route with
// no credit left. It is the only fixture in the tree where opencode's error
// carries an HTTP status, and it lands on FailurePermission through the 401
// rather than through any word in the sentence — worth pinning, because
// "out of money" and "not allowed" are different operator actions and only
// the status code is telling them apart today.
func TestOpencodeParseInsufficientBalance(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "insufficient-balance.json")
	res := OpencodeProvider{}.Parse(1, out)

	if res.Success {
		t.Fatal("want failure")
	}
	if !strings.Contains(res.ErrorMessage, "Insufficient balance") {
		t.Errorf("ErrorMessage = %q", res.ErrorMessage)
	}
	if got := Classify(res); got != FailurePermission {
		t.Errorf("Classify = %q, want %q", got, FailurePermission)
	}
}

// TestOpencodeParsePrefixedModelNotFound is the evidence behind the router
// note: `deepseek/deepseek-v4-flash`, the spelling model_router.yaml ships,
// does not resolve against opencode 1.18.30 even with the account
// authenticated. The CLI answers with the bare ids, and `opencode models`
// serves those DeepSeek models under the `opencode-go/` provider.
func TestOpencodeParsePrefixedModelNotFound(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "unknown-model-prefixed.json")
	res := OpencodeProvider{}.Parse(1, out)

	if res.Success {
		t.Fatal("want failure")
	}
	if !strings.Contains(string(out),
		"Model not found: deepseek/deepseek-v4-flash") {
		t.Fatal("the fixture no longer shows the prefixed id being rejected")
	}
	// Unretryable, and classified so — a route pointing at a name the CLI
	// does not know must not burn the attempt budget.
	if got := Classify(res); got != FailureVersionDrift {
		t.Errorf("Classify = %q, want %q", got, FailureVersionDrift)
	}
}

// TestOpencodeParseNoUsageIsEstimated covers Issue #8: step_finish events with
// both token counts at zero mean the provider does not report usage, which the
// budget guardrail has to be able to tell from genuinely free work.
func TestOpencodeParseNoUsageIsEstimated(t *testing.T) {
	out := readFixture(t, "opencode", "synthetic", "no-usage.json")
	res := OpencodeProvider{}.Parse(0, out)

	if !res.Success {
		t.Fatalf("want success, got %q", res.ErrorMessage)
	}
	if !res.Estimated {
		t.Error("Estimated = false, want true")
	}
}

func TestOpencodeParseFailureReason(t *testing.T) {
	out := readFixture(t, "opencode", "synthetic", "aborted.json")
	res := OpencodeProvider{}.Parse(0, out)

	if res.Success {
		t.Fatal("want failure: 'aborted' is in the failure set")
	}
	if !strings.Contains(res.ErrorMessage, `reason="aborted"`) {
		t.Errorf("ErrorMessage = %q, want the terminal reason", res.ErrorMessage)
	}
	// Tokens are still reported: a run that aborted has already been paid for.
	if res.TokensIn != 12 {
		t.Errorf("TokensIn = %d, want 12", res.TokensIn)
	}
}

func TestOpencodeParseEdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		exitCode int
		output   string
		wantErr  string
	}{
		{
			name:     "no events at all",
			exitCode: 1,
			output:   "",
			wantErr:  "opencode produced no JSONL events",
		},
		{
			name:     "events but no terminal step_finish",
			exitCode: 0,
			output:   `{"type":"text","part":{"text":"hi"}}`,
			wantErr:  "did not emit a terminal step_finish",
		},
		{
			name:     "exit non-zero outranks a clean terminal event",
			exitCode: 3,
			output:   `{"type":"step_finish","part":{"reason":"stop","tokens":{"input":1,"output":1}}}`,
			wantErr:  "is in failure set",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := OpencodeProvider{}.Parse(tt.exitCode, []byte(tt.output))
			if res.Success {
				t.Fatal("want failure")
			}
			if !strings.Contains(res.ErrorMessage, tt.wantErr) {
				t.Errorf("ErrorMessage = %q, want it to contain %q",
					res.ErrorMessage, tt.wantErr)
			}
		})
	}
}

func TestOpencodeExtractCost(t *testing.T) {
	out := readFixture(t, "opencode", "1.18.30", "success.json")
	cost, in, outTok := OpencodeProvider{}.ExtractCost(out)
	if cost != 0 || in != 11509 || outTok != 15 {
		t.Errorf("ExtractCost = (%v,%d,%d), want (0,11509,15)", cost, in, outTok)
	}
}

// TestOpencodeStepFinishPayloadPrefersPart pins the drift tolerance: real
// opencode nests the payload under `part`, older fixtures put it at the top
// level, and reading the wrong layer silently returns zero.
func TestOpencodeStepFinishPayloadPrefersPart(t *testing.T) {
	nested := `{"type":"step_finish","cost":9,"part":{"reason":"stop","tokens":{"input":5,"output":7},"cost":1}}`
	flat := `{"type":"step_finish","reason":"stop","tokens":{"input":5,"output":7},"cost":1}`

	for _, line := range []string{nested, flat} {
		cost, in, out, _ := sumStepFinishCosts(jsonlEvents([]byte(line)))
		if cost != 1 || in != 5 || out != 7 {
			t.Errorf("%s → (%v,%d,%d), want (1,5,7)", line, cost, in, out)
		}
	}
}

// #417: opencode reports reasoning outside `output` (total = input + output +
// reasoning + cache.read), yet it is output the model is billed for. It used
// to be left out of the spend, so the budget never saw it.
func TestOpencodeReasoningCountsAsOutput(t *testing.T) {
	res := OpencodeProvider{}.Parse(0, readFixture(t, "opencode", "1.18.32", "tools.json"))
	if res.TokensOut != 97+16+13+9 || res.ReasoningTokens != 13+9 {
		t.Errorf("out %d, reasoning %d; want 135, 22", res.TokensOut, res.ReasoningTokens)
	}
}

// opencode reads MCP servers from its own config, never from .mcp.json, so
// its agents had no orch tools (smoke.mcp warned). Each dispatch hands it
// orch's server in OPENCODE_CONFIG_CONTENT; --standalone runs a private
// server that reads it, where opencode 2.x's background service would not.
// Checked against opencode 2.4.3: an agent called orch_get_task with these,
// and had no such tool without them.
func TestOpencodeEnvHandsTheAgentOrchsMCPServer(t *testing.T) {
	env, err := OpencodeProvider{}.Env(Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	orch := opencodeOrchServer(t, env)
	if orch["type"] != "local" || !slices.Equal(toStrings(orch["command"]), []string{"orch", "mcp"}) || orch["enabled"] != true {
		t.Errorf("orch server = %v, want a local, enabled `orch mcp`", orch)
	}
}

// Review of #635: the operator's own OPENCODE_CONFIG_CONTENT may restrict
// permissions or name other MCP servers. Both survive, in the dispatch and
// in the review; only mcp.orch is set, on and off.
func TestOpencodeEnvKeepsTheOperatorsConfig(t *testing.T) {
	inherited := []string{"HOME=/h", `OPENCODE_CONFIG_CONTENT={"permission":{"bash":"deny"},"mcp":{"other":{"type":"local","command":["x"]}}}`}
	for _, enabled := range []bool{true, false} {
		env, err := opencodeEnv(inherited, enabled)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(env[0], "OPENCODE_CONFIG_CONTENT=")), &cfg); err != nil {
			t.Fatal(err)
		}
		if perm, _ := cfg["permission"].(map[string]any); perm["bash"] != "deny" {
			t.Errorf("enabled=%v: the operator's permission was lost: %v", enabled, cfg)
		}
		mcp, _ := cfg["mcp"].(map[string]any)
		if _, ok := mcp["other"]; !ok {
			t.Errorf("enabled=%v: the operator's MCP server was lost: %v", enabled, cfg)
		}
		if orch, _ := mcp["orch"].(map[string]any); orch["enabled"] != enabled {
			t.Errorf("enabled=%v: orch = %v", enabled, orch)
		}
	}
}

// A value orch cannot read is not dropped: the dispatch fails and says what
// to fix.
func TestOpencodeEnvRefusesAConfigItCannotMerge(t *testing.T) {
	for _, v := range []string{`{"mcp":`, `{"mcp":["orch"]}`, `[1]`, `null`} {
		_, err := opencodeEnv([]string{"OPENCODE_CONFIG_CONTENT=" + v}, true)
		if err == nil || !strings.Contains(err.Error(), "OPENCODE_CONFIG_CONTENT") {
			t.Errorf("%s: err = %v, want one naming OPENCODE_CONFIG_CONTENT", v, err)
		}
	}
}

// In opencode's `permission` the patterns are keys and the last one that
// matches wins, so their order is part of the rule. orch decoded the value
// into a map and wrote it back sorted: `*.env` moved before `src/**`, and an
// edit of src/.env went from denied to allowed. Checked in the binary of
// opencode 2.5.1: it lists the object's entries as written and takes the last
// match. Everything but mcp.orch is the operator's text, byte for byte.
func TestOpencodeEnvKeepsTheOperatorsTextAsWritten(t *testing.T) {
	const added = `"mcp":{"orch":ORCH}`
	tests := []struct{ name, value, want string }{
		{"empty", ``, `{` + added + `}`},
		{"only spaces", "  \n", `{` + added + `}`},
		{"an empty object", `{}`, `{` + added + `}`},
		{
			"permission patterns",
			`{"permission":{"edit":{"src/**":"allow","*.env":"deny"}}}`,
			`{"permission":{"edit":{"src/**":"allow","*.env":"deny"}},` + added + `}`,
		},
		{
			"an agent's own rules and unknown keys",
			`{"zeta":{"b":1,"a":2},"agent":{"plan":{"permission":{"bash":{"git *":"allow","git push*":"deny","*":"ask"}}},"build":{"x":0}},"alpha":[{"b":1,"a":2}]}`,
			`{"zeta":{"b":1,"a":2},"agent":{"plan":{"permission":{"bash":{"git *":"allow","git push*":"deny","*":"ask"}}},"build":{"x":0}},"alpha":[{"b":1,"a":2}],` + added + `}`,
		},
		{
			"other MCP servers",
			`{"mcp":{"zed":{"type":"local","command":["z"],"environment":{"B":"1","A":"2"}},"abc":{"url":"u","type":"remote"}},"permission":{"z":"ask","a":"deny"}}`,
			`{"mcp":{"zed":{"type":"local","command":["z"],"environment":{"B":"1","A":"2"}},"abc":{"url":"u","type":"remote"},"orch":ORCH},"permission":{"z":"ask","a":"deny"}}`,
		},
		{"an empty mcp", `{"mcp":{},"a":1}`, `{` + added + `,"a":1}`},
		{
			"the operator's own orch server is replaced",
			`{"mcp":{"zed":{},"orch":{"type":"local","command":["other"]},"abc":{}}}`,
			`{"mcp":{"zed":{},"orch":ORCH,"abc":{}}}`,
		},
		{"an orch server that is not an object", `{"mcp":{"orch": null , "abc":{}}}`, `{"mcp":{"orch": ORCH , "abc":{}}}`},
		{
			// opencode replaces {file:…} in the text, before it reads the
			// JSON: a & written as an escape names another file.
			"numbers and strings",
			`{"n":[12345678901234567890,1.0,1e3],"s":"<a> & \u00e9 é","prompt":"{file:./R&D.md}","<k>":1}`,
			`{"n":[12345678901234567890,1.0,1e3],"s":"<a> & \u00e9 é","prompt":"{file:./R&D.md}","<k>":1,` + added + `}`,
		},
		{
			"laid out over several lines",
			"{\n  \"permission\": {\n    \"z\": \"ask\",\n    \"a\": \"deny\"\n  },\n  \"mcp\" : { }\n}\n",
			"{\n  \"permission\": {\n    \"z\": \"ask\",\n    \"a\": \"deny\"\n  },\n  \"mcp\" : {\"orch\":ORCH }\n}\n",
		},
		{"a key written twice: the last one counts", `{"mcp":{"a":{}},"mcp":{"b":{}}}`, `{"mcp":{"a":{}},"mcp":{"b":{},"orch":ORCH}}`},
	}
	for _, tt := range tests {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, enabled=%v", tt.name, enabled), func(t *testing.T) {
				env, err := opencodeEnv([]string{"OPENCODE_CONFIG_CONTENT=" + tt.value}, enabled)
				if err != nil {
					t.Fatal(err)
				}
				orch := fmt.Sprintf(`{"command":["orch","mcp"],"enabled":%v,"type":"local"}`, enabled)
				want := "OPENCODE_CONFIG_CONTENT=" + strings.Replace(tt.want, "ORCH", orch, 1)
				if len(env) != 1 || env[0] != want {
					t.Errorf("env  = %q\nwant = %q", env, want)
				}
			})
		}
	}
}

// What the operator reads when orch cannot use the value.
func TestOpencodeEnvErrorTexts(t *testing.T) {
	jsonErr := func(v string) string {
		var m map[string]any
		return json.Unmarshal([]byte(v), &m).Error()
	}
	const (
		notObject = "OPENCODE_CONFIG_CONTENT in the environment is not a JSON object orch can add its MCP server to (%s): fix or unset it"
		badMCP    = `OPENCODE_CONFIG_CONTENT in the environment has an "mcp" that is not an object: fix or unset it`
	)
	for value, want := range map[string]string{
		`null`:             fmt.Sprintf(notObject, "null"),
		`[1]`:              fmt.Sprintf(notObject, jsonErr(`[1]`)),
		`{"mcp":`:          fmt.Sprintf(notObject, jsonErr(`{"mcp":`)),
		`{} {}`:            fmt.Sprintf(notObject, jsonErr(`{} {}`)),
		`{"mcp":["orch"]}`: badMCP,
		`{"mcp":null}`:     badMCP,
	} {
		env, err := opencodeEnv([]string{"OPENCODE_CONFIG_CONTENT=" + value}, true)
		if err == nil || err.Error() != want || env != nil {
			t.Errorf("%s: env = %q, err = %v\nwant err = %s", value, env, err, want)
		}
	}
}

// Text that is not a JSON object is an error, never cut somewhere.
func TestCutJSONKeyRefusesWhatIsNotAnObject(t *testing.T) {
	for _, obj := range []string{``, `[1]`, `"mcp"`, `{"mcp":}`, `{"mcp":{} "a"}`} {
		if before, value, after, err := cutJSONKey(obj, "mcp"); err == nil || before+value+after != "" {
			t.Errorf("%s: cut into %q, %q, %q, err = %v; want only an error", obj, before, value, after, err)
		}
	}
}

func opencodeOrchServer(t *testing.T, env []string) map[string]any {
	t.Helper()
	if len(env) != 1 || !strings.HasPrefix(env[0], "OPENCODE_CONFIG_CONTENT=") {
		t.Fatalf("env = %q, want OPENCODE_CONFIG_CONTENT", env)
	}
	var cfg struct {
		MCP map[string]map[string]any `json:"mcp"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(env[0], "OPENCODE_CONFIG_CONTENT=")), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.MCP["orch"]
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
