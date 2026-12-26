package providers

import (
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// PiProvider adapts the `pi` coding agent (@mariozechner/pi-coding-agent).
//
// `pi --mode json` reads the prompt on stdin and streams JSONL events: a
// `session` header, then agent, turn, message and tool events. Each assistant
// message's `message_end` carries its `usage` (tokens and cost in USD) and
// `stopReason`. pi retries a failed request on its own, so the verdict is the
// last assistant message, not the first error — and in JSON mode pi exits 0
// when the model fails, so the exit code alone cannot say.
//
// pi has no permission prompts and no sandbox: its tools run unasked, which
// is what a headless dispatch needs. It has no MCP either: its agents report
// through scripts/task-finish.sh.
type PiProvider struct{}

func (PiProvider) Name() model.Backend { return model.BackendPi }

// PromptDelivery is PromptStdin: print mode reads piped stdin as the prompt.
func (PiProvider) PromptDelivery() PromptDelivery { return PromptStdin }

// Argv returns `pi --mode json --no-extensions --model <provider/id>
// [--thinking <effort>]`. No directory flag: pi works in its process's
// directory, the worktree. --no-extensions: a project's .pi/extensions are
// code pi runs at startup, with the agent's access; orch does not run a
// repository's code that way unasked.
//
// A small route (F28) adds --no-skills, which leaves out every skill pi would
// find, the project's too.
func (PiProvider) Argv(req Request) []string {
	argv := []string{"pi", "--mode", "json", "--no-extensions", "--model", req.Route.CLIModel}
	if req.Route.Effort != nil && *req.Route.Effort != "" {
		argv = append(argv, "--thinking", *req.Route.Effort)
	}
	if req.Route.SmallTasks() {
		argv = append(argv, "--no-skills")
	}
	return argv
}

// Parse reads pi's JSONL stream. A run succeeds when the process exited 0 and
// the last assistant message stopped for a reason other than error or abort.
func (PiProvider) Parse(exitCode int, output []byte) Result {
	r := Result{ExitCode: exitCode, Stdout: string(output)}
	var last map[string]any
	n := 0
	for _, ev := range jsonlEvents(output) {
		n++
		switch ev.eventType() {
		case "session":
			r.SessionID = asString(ev.obj["id"])
		case "message_end":
			msg, _ := asObject(ev.obj["message"])
			if asString(msg["role"]) != "assistant" {
				continue
			}
			last = msg
			usage, _ := asObject(msg["usage"])
			r.TokensIn += toInt(usage["input"])
			r.TokensOut += toInt(usage["output"])
			r.CacheReadTokens += toInt(usage["cacheRead"])
			r.CacheCreationTokens += toInt(usage["cacheWrite"])
			cost, _ := asObject(usage["cost"])
			r.CostUSD += toFloat(cost["total"])
		}
	}
	stop := asString(last["stopReason"])
	r.Success = exitCode == 0 && last != nil && stop != "error" && stop != "aborted"
	if last != nil {
		r.Text = piText(last)
	}
	if !r.Success {
		switch {
		case last != nil && asString(last["errorMessage"]) != "":
			r.ErrorMessage, r.ErrorStructured = asString(last["errorMessage"]), true
		case firstPlainLine(output) != "":
			r.ErrorMessage = firstPlainLine(output)
		case n == 0:
			r.ErrorMessage = "pi produced no JSONL events"
		default:
			r.ErrorMessage = fmt.Sprintf("pi run ended with stopReason %q (exit=%d)", stop, exitCode)
		}
	}
	return r
}

// piText joins the text parts of an assistant message.
func piText(msg map[string]any) string {
	parts, _ := msg["content"].([]any)
	var b strings.Builder
	for _, p := range parts {
		if c, ok := asObject(p); ok && asString(c["type"]) == "text" {
			b.WriteString(asString(c["text"]))
		}
	}
	return b.String()
}

// firstPlainLine is the first non-blank line that is not a JSON event: pi
// writes why it could not start (no key, a bad flag) to stderr as text.
func firstPlainLine(output []byte) string {
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "{") {
			return line
		}
	}
	return ""
}

// ModelsArgv is `pi --list-models --no-extensions --offline`: pi loads its
// extensions before it lists, and discovery runs in the project directory,
// outside any sandbox, so a repository's .pi/extensions would run during
// init. --offline because discovery does not get HeadlessEnv's PI_OFFLINE.
func (PiProvider) ModelsArgv() []string {
	return []string{"pi", "--list-models", "--no-extensions", "--offline"}
}

// ModelsOnStderr: pi moves its output to stderr when stdin is not a terminal,
// as it never is for orch (StderrModelLister).
func (PiProvider) ModelsOnStderr() {}

// ParseModels reads `pi --list-models`'s table: a `provider model context …`
// header, then one model per row; `provider/model` is what --model takes.
// Only providers with a key appear, and a key is not checked.
func (PiProvider) ParseModels(out []byte) []string {
	var ids []string
	for _, f := range piRows(out) {
		ids = append(ids, f[0]+"/"+f[1])
	}
	return ids
}

// PiContexts is the context column of the same table by `provider/model`, as
// pi writes it: "128K", "1M".
func PiContexts(out []byte) map[string]string {
	contexts := map[string]string{}
	for _, f := range piRows(out) {
		contexts[f[0]+"/"+f[1]] = f[2]
	}
	return contexts
}

// piRows is the table's model rows: not the header, nor a message such as "No
// models available".
func piRows(out []byte) [][]string {
	var rows [][]string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 6 && isYesNo(f[4]) && isYesNo(f[5]) {
			rows = append(rows, f)
		}
	}
	return rows
}

func isYesNo(s string) bool { return s == "yes" || s == "no" }

// Distribution is @mariozechner/pi-coding-agent.
func (PiProvider) Distribution() Distribution {
	return Distribution{NPM: "@mariozechner/pi-coding-agent"}
}
