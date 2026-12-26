package model

// Backend names a supported CLI coding agent. Ported from the Python
// `Backend` literal in orchestrator/models.py.
type Backend string

const (
	BackendClaude   Backend = "claude"
	BackendCodex    Backend = "codex"
	BackendOpencode Backend = "opencode"
	BackendGemini   Backend = "gemini"
	BackendAgy      Backend = "agy"
	BackendMuse     Backend = "muse"
	BackendPi       Backend = "pi"
	BackendACP      Backend = "acp"
)

// Backends is every backend orch has an adapter for (internal/providers.Get),
// in the order the help text and the manuals list them. ACP is last: it is
// not one CLI but orch's bridge to any Agent Client Protocol agent. The
// contract tests in internal/providers and internal/cli hold the adapters,
// `orch --help` and the manuals to this list.
var Backends = []Backend{
	BackendClaude, BackendCodex, BackendOpencode, BackendGemini,
	BackendAgy, BackendMuse, BackendPi, BackendACP,
}

// Tier is a route's cost/capability class — drives the semi-auto gate and
// the budget guardrail's premium-spend accounting.
type Tier string

const (
	TierPremium  Tier = "premium"
	TierStandard Tier = "standard"
	TierCheap    Tier = "cheap"
)

// TaskSizeSmall is the one value of a route's task_size (F28).
const TaskSizeSmall = "small"

// ServerNone is the value of a route's server that says never to probe (F29).
const ServerNone = "none"

// RouteEntry is one row from model_router.yaml, ported from RouteEntry in
// orchestrator/models.py. Field names/tags mirror the YAML keys the Python
// router reads (see orchestrator/model_router.yaml's header comment) so
// internal/router can decode straight into this struct with yaml.v3.
//
// FallbackCLIModel, EscalationModel, Agent and Effort are nil when the
// route doesn't set them, matching Python's `| None` optional fields —
// IsPremium is NOT optional: Python precomputes it at load time from Tier
// so the dispatch hot path never string-compares Tier, and Go keeps that
// contract rather than deriving it lazily.
type RouteEntry struct {
	Backend   Backend `yaml:"backend"`
	CLIModel  string  `yaml:"cli_model"`
	Tier      Tier    `yaml:"tier"`
	IsPremium bool    `yaml:"is_premium"`

	FallbackCLIModel *string `yaml:"fallback_cli_model,omitempty"`
	// EscalationModel names another ROUTE KEY (not a raw CLIModel) that the
	// reap loop promotes to on attempt 3 after a retryable failure on
	// attempt 2. A non-nil value that doesn't correspond to a real route
	// entry is a fail-fast startup error in internal/router, not here.
	EscalationModel *string `yaml:"escalation_model,omitempty"`

	// Backend-specific extras (agy — issues #87/#88). Agent is agy's
	// `--agent <role>` selector, passed only when set: agy 1.4 has no
	// "executor" persona and its default executes in-process (#382). Effort is agy's
	// `--effort {low,medium,high}` for base-name Gemini models that
	// require it; left nil when the cli_model already encodes effort as a
	// suffix (e.g. "gemini-3.7-flash-high").
	Agent  *string `yaml:"agent,omitempty"`
	Effort *string `yaml:"effort,omitempty"`
	// ServiceTier is codex's service_tier for this route's dispatches (#416),
	// so a Fast mode set globally in ~/.codex/config.toml is not forced on
	// every one: "default" is the standard tier. Nil leaves codex's config.
	ServiceTier *string `yaml:"service_tier,omitempty"`
	// TaskSize is the size of task this route takes (F28): TaskSizeSmall for
	// a model that only does small, well-defined work. Nil is the normal
	// size. It is not Tier, which is about price: a cheap model can be able.
	// Only a person writes it; orch never infers it from a model's name.
	TaskSize *string `yaml:"task_size,omitempty"`
	// Server is the base URL under which the route's model server answers
	// /models (F29), or ServerNone to never probe it. Nil is nothing written.
	// The URL may carry a key in its path or query: do not print it.
	Server *string `yaml:"server,omitempty"`

	// Failover names other ROUTE KEYS, in order, that a dispatch moves to
	// when this route's provider runs out of quota (#439): a rate-limit
	// failure retries on the next one instead of backing off, and later
	// tasks skip the exhausted provider until its window resets. Like
	// EscalationModel, a key that is not a route is a load error in
	// internal/router. Empty keeps the plain rate-limit backoff.
	Failover []string `yaml:"failover,omitempty"`

	// Handed marks, while a run has it, the route of a task handed over (F29):
	// none of its failovers may be a small route. Never written or read.
	Handed bool `yaml:"-" json:"-"`
}

// NoHandoverRoute is in the reason of every task blocked because there is no
// route to hand it to (F29). What the published page says of one goes by it.
const NoHandoverRoute = "no route to hand it to"

// HandoverCapReached is in the reason of every task blocked because its run
// had handed over as many as it may, and in how that run ended.
const HandoverCapReached = "hand-over cap reached"

// SmallTasks reports whether the route takes small tasks only.
func (e RouteEntry) SmallTasks() bool {
	return e.TaskSize != nil && *e.TaskSize == TaskSizeSmall
}
