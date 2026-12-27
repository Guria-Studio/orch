// Package providers holds one thin adapter per external coding-agent CLI.
//
// A provider knows three things and nothing else:
//
//   - how to build the argv for its CLI (Argv),
//   - how the prompt reaches that CLI (PromptDelivery),
//   - how to read a finished run's captured output back into a Result (Parse).
//
// It does not spawn processes, touch the filesystem, or record state — that is
// internal/engine's job (G2.5). Keeping the parsers pure is what lets every one
// of them be pinned against captured CLI bytes in testdata/ (checklist rule 21).
//
// Ported from orchestrator/dispatcher.py. Where this package and that file
// disagree, the Python is the specification and the divergence is written down
// both here and in docs/history/brainstorm/go-migration-notes.md.
package providers

import (
	"errors"
	"fmt"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/google/uuid"
)

// PromptDelivery says how a provider's CLI wants the prompt.
type PromptDelivery int

const (
	// PromptStdin pipes the prompt file's bytes into the child's stdin.
	// claude, codex and opencode all take the prompt this way.
	PromptStdin PromptDelivery = iota
	// PromptArg passes the prompt text as a CLI argument. gemini and agy
	// need this; neither is ported yet.
	PromptArg
	// PromptFile hands the CLI the path of the prompt file the engine wrote,
	// in Request.PromptPath. muse needs this: it reads no prompt from stdin.
	PromptFile
)

// Request is everything a provider needs to build an argv for one dispatch.
//
// Python's `Backend.build_cmd(task, route)` takes the whole Task and reaches
// into module state for the rest (ClaudeBackend stores a config dict on the
// instance; CodexBackend writes a `__OUTPUT__` placeholder into the argv that
// `spawn` rewrites afterwards). A struct of plain values instead keeps Argv
// pure and keeps this package off internal/config (checklist rule 14, and the
// stricter rule in the G2.4 brief: providers import model only).
type Request struct {
	// TaskID is the id of the task being dispatched. Only used to name
	// per-dispatch artefacts; no provider puts it in the argv today.
	TaskID string

	// Route is the resolved model_router.yaml entry for this task.
	Route model.RouteEntry

	// Cwd is the absolute directory the CLI runs in. Providers that take an
	// explicit directory flag read it from here; the engine also passes it
	// to the child process itself.
	Cwd string

	// OutputPath is where a provider that writes a separate artefact file
	// should point its flag (codex's `-o`). The engine builds it with the
	// provider's own DefaultOutputPath helper. Empty means "no artefact".
	OutputPath string

	// PromptText is only read by providers whose PromptDelivery is
	// PromptArg. Providers on PromptStdin ignore it.
	PromptText string

	// PromptPath is the rendered prompt file. Only read by providers whose
	// PromptDelivery is PromptFile; the engine fills it from the dispatch.
	PromptPath string

	// SessionID correlates retries in the CLI's own session store. Only
	// claude takes one. nil means "let the CLI pick"; see ClaudeProvider.Argv.
	SessionID string

	// BudgetUSD is the per-dispatch spend cap to hand the CLI, when the
	// operator configured one. nil omits the flag entirely.
	BudgetUSD *float64

	// Settings is a claude settings JSON to load on top of the ones the CLI
	// finds itself — the project root's, for a worktree that lacks them
	// because git ignores .claude/ (#231). Only claude reads it; empty omits
	// the flag.
	Settings string

	// WritableDirs are directories outside Cwd the agent must be able to
	// write: the one holding the project's orch.db, so a sandboxed CLI can
	// report its task done or blocked (#387). Only codex sandboxes writes
	// to its workspace; it gets one --add-dir per entry.
	WritableDirs []string

	// ConfigPath is the run's config.yaml, which `orch run --config` may have
	// put anywhere. Only acp reads it: its child is orch's own bridge, which
	// takes the agents pinned in acp.agents from that file.
	ConfigPath string

	// ACPPin is the pin of the ACP command the engine checked the approval
	// of, for a bridge that cannot read the records. Only acp reads it.
	ACPPin string

	// ACPRunnerDir is the folder the engine made for an ACP package runner to
	// start in (acp.NewRunnerDir). Only acp reads it.
	ACPRunnerDir string

	// StreamJSON asks the CLI for its structured output. Only gemini reads
	// it (`--output-format stream-json`, #543): a gemini that predates the
	// flag rejects it, so the engine sets this from a probe of the installed
	// CLI (GeminiStreamJSON) rather than always.
	StreamJSON bool
}

// Result is the terminal state of one dispatch. Ported from
// dispatcher.py's DispatchResult.
//
// Two of Python's fields are deliberately absent: `files_touched` (the
// dispatcher leaves it empty and the main loop fills it from `git diff`, so it
// belongs to the engine, not here) and `should_retry_with_fallback` (the reap
// loop derives it from Classify, so storing it invites the two disagreeing).
type Result struct {
	ExitCode int
	Success  bool
	CostUSD  float64
	// TokensIn counts every input token, cache reads and writes included;
	// CacheReadTokens and CacheCreationTokens say how much of it was which.
	TokensIn            int
	CacheReadTokens     int
	CacheCreationTokens int
	// TokensOut counts every output token, reasoning included;
	// ReasoningTokens says how much of it was reasoning, when the CLI says
	// (codex, opencode, agy; #417).
	TokensOut       int
	ReasoningTokens int

	// Stdout is the captured log — stdout and stderr merged, because that is
	// how the engine spawns children (dispatcher.py: `stderr=STDOUT`). Claude's
	// is the log minus its stream-json events, which are the agent's work
	// rather than claude's verdict (see withoutStreamEvents).
	Stdout string
	// Stderr is populated only when the engine captures stderr separately.
	// Both Python and the providers here leave it empty; Classify still
	// reads it so the engine can fill it in without touching this package.
	Stderr string

	// Text is the model's final answer, as the CLI reports it: claude's
	// `result`, codex's last `agent_message`, opencode's text parts of the
	// last message, agy's `response`, and gemini's assistant messages (its
	// whole stdout on success when it ran without stream-json: plain text,
	// so nothing separates the answer from the CLI's own notices). Empty when the CLI reported none. The engine does
	// not read it; `orch ci review` parses a verdict out of it.
	Text string

	// ErrorMessage is the operator-facing reason the dispatch failed, and is
	// the first thing Classify looks at. Python types it `str | None`; the
	// empty string is the None.
	ErrorMessage string

	// ErrorStructured says ErrorMessage is the error the CLI reports as such,
	// not a line of its output or a reason of orch's own. Only then is it read
	// for what it says about the route's model server (F29): a line of output
	// may be anything the agent's tools printed.
	ErrorStructured bool

	// Estimated marks a run whose backend reported activity but no token
	// usage, so downstream spend rows can tell missing telemetry apart from
	// genuinely zero-cost work. opencode sets it when a run reported no
	// numbers (Issue #8); gemini does when it ran without stream-json and
	// printed no usage at all (#543). The engine then estimates the tokens
	// from the prompt and output size (engine.spendRow).
	Estimated bool

	// PermissionDenials are the tool calls the CLI refused without asking,
	// as `Tool` or `Bash(command)`. A run can succeed with some; one that
	// could do nothing looks the same from its exit code (#231). claude and
	// agy report them (agy as its denied_actions' display names, #383).
	PermissionDenials []string

	// Quota is the subscription usage the CLI reported during the run, newest
	// report wins: claude's rate_limit_event carries its 5-hour and weekly
	// windows. nil when the CLI says nothing — every other backend today.
	Quota []QuotaWindow

	// QuotaExhausted is true when the CLI reported its subscription out of
	// quota during the run (claude's rate_limit_event), and QuotaResetsAt is
	// when that ends, Unix seconds, 0 when not given. The engine fails a
	// route with `failover` over to its next provider on it (#439).
	QuotaExhausted bool
	QuotaResetsAt  int64

	// SessionID is the CLI's own id for the run, when its output names one:
	// codex's thread.started thread_id, which names the session rollout
	// file the engine reads the quota from afterwards (#577). "" when the
	// output carries none.
	SessionID string

	// EffectiveModel, EffectiveEffort and EffectiveServiceTier are what the
	// CLI says it actually ran, which may differ from the route orch asked
	// for (#580): codex's session rollout names the model and the effort
	// (the engine fills those in), and its exec log says when it dropped a
	// service tier the model does not offer ("default" then). "" is
	// unknown, never the declared value copied over.
	EffectiveModel, EffectiveEffort, EffectiveServiceTier string
}

// QuotaWindow is one usage window of a provider's subscription, as the
// provider reported it: how much of it is used and when it resets.
type QuotaWindow struct {
	// Window is the provider's own name for it ("five_hour", "seven_day").
	Window string `json:"window"`
	// Utilization is the used fraction, 0 to 1.
	Utilization float64 `json:"utilization"`
	// ResetsAt is when the window resets, Unix seconds; 0 when not given.
	ResetsAt int64 `json:"resets_at"`
}

// Provider is the adapter contract. One implementation per external CLI.
//
// The G2.4 brief sketched this as `Argv(prompt, route, budgetUSD) []string`
// and `Parse(stdout []byte) (Result, error)`; both changed to match what
// dispatcher.py actually does. See Request (argv inputs are not just a prompt,
// a route and a budget) and Parse (the exit code decides success, and a parse
// failure is a Result, not an error).
// EnvProvider is a provider whose CLI needs variables for one request on top
// of env, the environment built so far. The engine adds them last, so they
// win over a value the operator's shell carried — which Env reads from env
// and keeps what it can. An error fails the spawn.
type EnvProvider interface {
	Env(req Request, env []string) ([]string, error)
}

type Provider interface {
	// Name is the model_router.yaml `backend:` literal this adapter serves.
	Name() model.Backend

	// PromptDelivery says whether Argv expects Request.PromptText to be set.
	PromptDelivery() PromptDelivery

	// Argv returns the argv to exec. Pure: same Request, same argv. Never
	// contains shell metacharacters — the engine execs directly, no shell.
	Argv(req Request) []string

	// Parse turns a finished run's exit code and captured output into a
	// Result. Pure, total, and never returns an error: unreadable output is
	// itself a Result, carrying the ErrorMessage that Classify maps to
	// FailureParser. Cost and tokens are still extracted from output that
	// failed, because a failed run has usually already been paid for.
	Parse(exitCode int, output []byte) Result
}

// ErrNotPorted marks a backend the Python orch supports but the Go rewrite has
// not reached yet. Distinguished from an unknown name so the engine can tell
// "you asked for something that does not exist" from "not yet", and so a
// half-finished rewrite fails loudly rather than silently doing nothing.
//
// Empty since G3.4 ported the last four backends. Kept, with its test, because
// the distinction it draws is what the engine's error message depends on; a
// sixth backend added to model.Backend before its adapter exists lands here.
var ErrNotPorted = errors.New("provider not implemented yet")

// notPorted are the Python backends still awaiting their Go adapter.
var notPorted = map[model.Backend]bool{}

// Get returns the adapter for a router entry's backend.
//
// Python's get_backend raises ValueError for an unknown name; the split
// between ErrNotPorted and "unknown backend" is new, and exists only while the
// rewrite is mid-flight.
func Get(name model.Backend) (Provider, error) {
	switch name {
	case model.BackendClaude:
		return ClaudeProvider{}, nil
	case model.BackendCodex:
		return CodexProvider{}, nil
	case model.BackendOpencode:
		return OpencodeProvider{}, nil
	case model.BackendGemini:
		return GeminiProvider{}, nil
	case model.BackendAgy:
		return AgyProvider{}, nil
	case model.BackendMuse:
		return MuseProvider{}, nil
	case model.BackendPi:
		return PiProvider{}, nil
	case model.BackendACP:
		return ACPProvider{}, nil
	}
	if notPorted[name] {
		return nil, fmt.Errorf("backend %q: %w", name, ErrNotPorted)
	}
	return nil, fmt.Errorf(
		"unknown backend %q; expected one of [claude codex opencode gemini agy muse pi acp]", name)
}

// NewSessionID mints the per-dispatch session id claude correlates retries by.
//
// Python generates this inside ClaudeBackend.build_cmd and then digs it back
// out of the argv with `_extract_session_id`. Go moves generation to the
// caller so Argv stays pure and testable; the engine calls this once per
// dispatch and puts the result in Request.SessionID.
func NewSessionID() string { return uuid.NewString() }
