// Package config loads a project's `.orchestrator/config.yaml` into a typed
// struct with defaults filled in.
//
// The file format is a compatibility contract: an existing project must keep
// working when its owner swaps the Python orch for the Go one. Two rules
// follow from that, and they pull in opposite directions:
//
//   - Keys the Go tree no longer implements are IGNORED, with one warning
//     each, once. Failing on `findings.publish_repo` would break a project
//     whose config was written by a version that had findings.
//   - `state.backend: file` is the single exception. The file backend is gone
//     (ADR-G4), so silently treating it as sqlite would point orch at an
//     empty database and report a project with no history. That is an error
//     with the migration command in it.
//
// Every key, its default and the ignored-key list are documented in
// docs/CONFIG.md — keep the two in step.
//
// Defaults come from three places that must agree, and did not:
// `orchestrator/config.yaml`, `config_loader._apply_defaults`, and the four
// templates. Where they disagreed the packaged file won, and the disagreement
// was fixed in Python first (PR #102). `testdata/*.effective.yaml` holds what
// Python actually produces for eight inputs; `TestMatchesPythonGoldens` is
// the check that the two loaders still agree.
package config

import (
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/collide"
)

// Config is the whole of `config.yaml` after defaults are applied.
//
// Every field carries a yaml tag even when it matches the field name, so the
// wire format is legible from the struct alone rather than from Go's
// lowercasing rules.
type Config struct {
	Concurrency          Concurrency    `yaml:"concurrency"`
	StrictFilesPhases    []int          `yaml:"strict_files_phases"`
	DefaultTimeoutMult   float64        `yaml:"default_timeout_multiplier"`
	Budget               Budget         `yaml:"budget"`
	Retry                Retry          `yaml:"retry"`
	SpecRoot             string         `yaml:"spec_root"`
	State                State          `yaml:"state"`
	BudgetsConfig        string         `yaml:"budgets_config"`
	BudgetsPreset        string         `yaml:"budgets_preset"`
	TypicalDispatchToken int            `yaml:"typical_dispatch_tokens"`
	Dashboard            Dashboard      `yaml:"dashboard"`
	Dispatch             Dispatch       `yaml:"dispatch"`
	VCS                  VCS            `yaml:"vcs"`
	GitHub               GitHub         `yaml:"github"`
	Notifications        Notifications  `yaml:"notifications"`
	Presentation         Presentation   `yaml:"presentation"`
	Publish              Publish        `yaml:"publish"`
	Tunnel               Tunnel         `yaml:"tunnel"`
	Telemetry            Telemetry      `yaml:"telemetry"`
	Sync                 Sync           `yaml:"sync"`
	ReportFindings       ReportFindings `yaml:"report_findings"`
	Portal               Portal         `yaml:"portal"`
	Verify               Verify         `yaml:"verify"`
	Evidence             Evidence       `yaml:"evidence"`
	Update               Update         `yaml:"update"`
	Knowledge            Knowledge      `yaml:"knowledge"`
	Guard                Guard          `yaml:"guard"`
	Gate                 Gate           `yaml:"gate"`
	Watch                Watch          `yaml:"watch"`
	Supervision          Supervision    `yaml:"supervision"`
	ACP                  ACP            `yaml:"acp"`
	// Radar is the conflict radar (#482): what orch does when a task about to
	// dispatch declares files a running task also declares — warn records a
	// files_overlap event and dispatches, serialize holds the task until the
	// other finishes, off does neither — and whether a new PR is checked for
	// conflicts with the other open ones (any value but off).
	Radar string `yaml:"radar"`
	// SemanticChecks are the semantic collision rules (#522): identities a
	// branch adds that the base or another open branch already claims —
	// two migrations numbered 005 — which git merges without a conflict.
	// Checked when a PR opens (always a warning), before an auto-merge and
	// before a local land (each rule's mode). Empty by default.
	SemanticChecks []collide.Rule `yaml:"semantic_checks"`
	// MergeQueue merges green task PRs one at a time, in order, each brought
	// up to date with the base and re-verified first (#522).
	MergeQueue MergeQueue `yaml:"merge_queue"`
}

// MergeQueue is the merge_queue section (#522). Off by default: orch merges
// each green PR as its CI passes, as before. On, it needs github.auto_merge.
type MergeQueue struct {
	Enabled bool `yaml:"enabled"`
	// Reverify is when_base_moved (the default: a PR whose base moved since
	// it was verified gets the base merged in and the local verify run again,
	// without the LLM review) or never (the base is merged in and CI alone
	// judges the result).
	Reverify string `yaml:"reverify"`
}

// Guard checks a task's diff after its agent exits cleanly and before orch
// pushes it (#484). Each rule is block (the task is blocked, nothing is
// pushed), warn (the PR body lists it) or off. Worktree mode only.
type Guard struct {
	// Secrets: known token formats, private keys, .env files.
	Secrets string `yaml:"secrets"`
	// Debug: console.log, debugger, breakpoint() and the like.
	Debug string `yaml:"debug"`
	// Protected: any change to a file ProtectedPaths names (#504), for
	// credentials no token format can match.
	Protected      string   `yaml:"protected"`
	ProtectedPaths []string `yaml:"protected_paths"`
}

// Mode is what the guard does with a finding of rule.
func (g Guard) Mode(rule string) string {
	switch rule {
	case "secrets":
		return g.Secrets
	case "protected":
		return g.Protected
	}
	return g.Debug
}

// Gate is the semi-mode gate's own configuration (#503).
type Gate struct {
	// CriticalPaths make a task that declares a file they name critical,
	// in place of the built-in Supabase layout. Empty keeps the built-in one.
	CriticalPaths []string `yaml:"critical_paths"`
}

// Watch is the agent watch (#487): while an attempt runs, orch reads its log
// and records agent_stalled and agent_looping events. It never stops one.
type Watch struct {
	Enabled bool `yaml:"enabled"`
	// StallAfterS is how long a silent log takes to count as stalled; 0
	// leaves stalls unreported.
	StallAfterS int `yaml:"stall_after_s"`
	// Liveness looks past a silent log before calling an agent stalled
	// (#524): its process group using CPU or doing I/O, or files growing in
	// its worktree and DataDirs, make it waiting (agent_waiting), not stuck.
	Liveness bool `yaml:"liveness"`
	// DataDirs are more directories whose growth counts as the agent's work,
	// relative to the project root or absolute (a download cache, say).
	DataDirs []string `yaml:"data_dirs"`
	// MinCPUPct is the share of one core, over a 30 s watch, that counts as
	// the agent's processes working; an idle CLI uses less.
	MinCPUPct float64 `yaml:"min_cpu_pct"`
}

// Supervision is what orch does when a task_size: small route fails at its
// task (F29): who takes the task over and how often. Read by Go only; the
// behaviour arrives with the rest of F29.
type Supervision struct {
	// HandoverTo are route keys, tried in order.
	HandoverTo []string `yaml:"handover_to"`
	// SmallAttempts is how many times a small route is dispatched before the
	// hand-over; at least 1.
	SmallAttempts int `yaml:"small_attempts"`
	// MaxHandovers caps the hand-overs of one orch run; 0 is no cap.
	MaxHandovers int `yaml:"max_handovers"`
	// CutStuckSmall stops a small task's stuck agent. It needs watch.enabled.
	CutStuckSmall bool `yaml:"cut_stuck_small"`
}

// defaultMaxHandovers is supervision.max_handovers when config.yaml does not
// write it.
const defaultMaxHandovers = 3

// Update is about the agent CLIs orch dispatches to (#448): whether `orch
// doctor`, `orch run` and the dashboard's Tools page compare each one with its
// latest release on the npm registry (once a day, cached in ~/.orch) and say
// how to update it. orch never updates a CLI itself.
type Update struct {
	CheckCLIs bool `yaml:"check_clis"`
}

// Verify checks an agent's work in its worktree after it exits cleanly and
// before orch pushes it: the repository's own checks, then a read-only review
// by another provider. A failure sends the task back to its agent with what
// failed; only work that passes is pushed. Worktree mode only. Off when the
// block is absent.
type Verify struct {
	Enabled bool `yaml:"enabled"`
	// Commands run in order at the worktree root, each through `sh -c`.
	// Empty means what `orch ci setup` detects: install, lint, typecheck,
	// test and build, per package, where the repository has them.
	Commands []string `yaml:"commands"`
	// Review runs the LLM review after the commands pass.
	Review bool `yaml:"review"`
	// Reviewer is the backend that reviews. Empty means the first installed
	// one of claude, gemini, codex, opencode that is not the task's own; a
	// Reviewer that wrote the task gives way to another (#539).
	Reviewer    string `yaml:"reviewer"`
	ReviewModel string `yaml:"review_model"`
	// OCRProvider names the provider, in the person's own Open Code Review
	// settings, that an OCR review goes through (F30); "openrouter" by
	// default. A name, so a project cannot point code at an address.
	OCRProvider string `yaml:"ocr_provider"`
	// Checklist is the review's markdown checklist, relative to the project
	// root. Empty means .orch/review.md, then .github/orch-review.md, then
	// the built-in one.
	Checklist string `yaml:"checklist"`
	// App starts the task's app for E2E, and E2E are the commands that test
	// it while it runs, with ORCH_APP_URL set.
	App VerifyApp `yaml:"app"`
	E2E []string  `yaml:"e2e"`
	// E2ESmoke turns on E2E by moment (F30): the short commands a package's
	// closing task runs, E2E being the full suite a phase's closing task does.
	E2ESmoke []string `yaml:"e2e_smoke"`
	// E2ETests are the E2E test files: with E2ESmoke, one changed after a test
	// failed stops the task for a person.
	E2ETests []string `yaml:"e2e_tests"`
	// E2EReport is the Playwright JSON report the E2E commands write,
	// relative to the worktree. Set, verify keeps the results and what the
	// tests left (screenshots, videos, traces) under the state directory.
	E2EReport string `yaml:"e2e_report"`
	// MaxAttempts is how many times a task is sent back before it is blocked.
	MaxAttempts int `yaml:"max_attempts"`
	// TimeoutS bounds each command, and the review.
	TimeoutS int `yaml:"timeout_s"`
	// Judge is a second opinion beside the review, off by default.
	Judge Judge `yaml:"judge"`
}

// Judge is verify.judge (ARCH 009): a decision model that answers yes or no
// questions about a finished change. It only names a destination and a model.
// There is no address and no key: those are the person's own, and nothing is
// sent until they approve it (internal/approvals).
type Judge struct {
	// Destination is "" (off), openrouter, typesafe, own or 9router.
	Destination string `yaml:"destination"`
	// Model is "" for the destination's own.
	Model string `yaml:"model"`
	// ContextTokens is how much one request may hold; 0 is the default.
	ContextTokens int `yaml:"context_tokens"`
	// TimeoutS is how long it has when no review runs beside it.
	TimeoutS    int `yaml:"timeout_s"`
	MaxRequests int `yaml:"max_requests"`
	// Block is F33's and is refused until then.
	Block bool `yaml:"block"`
}

// The destinations of verify.judge.destination.
const (
	JudgeOpenRouter = "openrouter"
	JudgeTypeSafe   = "typesafe"
	JudgeOwn        = "own"
	JudgeNineRouter = "9router"
)

// JudgeSuggestions are model ids to offer for a destination, the default
// first; none for a destination orch does not know. They are suggestions: any
// model may be written.
func JudgeSuggestions(destination string) []string {
	switch destination {
	case JudgeOpenRouter:
		return []string{"typesafe/jev-1.16", "perplexity/pplx-decider-v1.3:free"}
	case JudgeTypeSafe:
		// Versioned ids: an alias would move under the recorded statistics.
		return []string{"jev-1.16.0", "jev-1.14.0"}
	case JudgeOwn:
		return []string{"kev-latest", "clef-flash", "clef"}
	case JudgeNineRouter:
		return []string{"openrouter/typesafe/jev-1.13", "oc/jev-1.13-free"}
	}
	return nil
}

// E2EByMoment reports whether verify.e2e_smoke names a command, which is what
// turns E2E by moment on.
func (v Verify) E2EByMoment() bool {
	return slices.ContainsFunc(v.E2ESmoke, func(c string) bool { return strings.TrimSpace(c) != "" })
}

// VerifyApp is how the local verify runs the task's app: each command through
// `sh -c` in the worktree, with the task's environment, so ports and compose
// projects follow ORCH_TASK_SLOT and COMPOSE_PROJECT_NAME.
type VerifyApp struct {
	// Start brings the app up and returns, e.g. `docker compose up -d`.
	Start string `yaml:"start"`
	// URL is where the app answers once it is up, expanded by the shell with
	// the task's environment: `http://localhost:$((3000 + ORCH_TASK_SLOT))`.
	URL string `yaml:"url"`
	// Stop takes it down again, always, e.g. `docker compose down -v`.
	Stop string `yaml:"stop"`
	// ReadyTimeoutS is how long the app has to answer at URL.
	ReadyTimeoutS int `yaml:"ready_timeout_s"`
	// Probes check what the app serves once it answers, before verify.e2e
	// (#520): a page that answers 200 with "not built" is not ready.
	Probes []VerifyProbe `yaml:"probes"`
}

// Evidence is the per-task evidence bundle the local verify leaves (#520):
// <state>/evidence/<task>/evidence.json and what is shown from it.
type Evidence struct {
	// PRComment posts the evidence on the task's PR as one comment, edited
	// on every push. On in a new project (orch init writes true); absent =
	// off, so an upgrade never starts writing to a project's PRs.
	PRComment *bool `yaml:"pr_comment"`
	// KeepAttempts is how many verified attempts a task keeps, the pushed
	// one included and never pruned; 0 means 3. Pruned when `orch run`
	// ends.
	KeepAttempts int `yaml:"keep_attempts"`
	// MaxBytesPerTask caps a task's kept E2E files, oldest attempts going
	// first; 0 means 200 MiB, below 0 no cap.
	MaxBytesPerTask int64 `yaml:"max_bytes_per_task"`
	// Video is ORCH_E2E_VIDEO for the E2E commands — Playwright's video
	// mode (on, retain-on-failure, on-first-retry, off) for a config that
	// reads it; "" means retain-on-failure. orch never edits the project's
	// Playwright config.
	Video string `yaml:"video"`
	// Publish is what of the evidence reaches the client page.
	Publish EvidencePublish `yaml:"publish"`
}

// EvidencePublish is what `orch publish` and the dashboard's client page
// show of the evidence (#520 §3.4).
type EvidencePublish struct {
	// Video shows the @evidence walk-through's video and screenshot on the
	// client page. Off by default: a video cannot be scanned for what it
	// shows, so publishing it is the operator's decision.
	Video bool `yaml:"video"`
	// MaxVideoBytes leaves a bigger video out (its screenshot still
	// shows); 0 means 4 MiB.
	MaxVideoBytes int64 `yaml:"max_video_bytes"`
}

// MaxVideo is evidence.publish.max_video_bytes with its default.
func (p EvidencePublish) MaxVideo() int64 {
	if p.MaxVideoBytes <= 0 {
		return 4 << 20
	}
	return p.MaxVideoBytes
}

// Keep is evidence.keep_attempts with its default.
func (e Evidence) Keep() int {
	if e.KeepAttempts < 1 {
		return 3
	}
	return e.KeepAttempts
}

// MaxBytes is evidence.max_bytes_per_task with its default; 0 is no cap.
func (e Evidence) MaxBytes() int64 {
	switch {
	case e.MaxBytesPerTask == 0:
		return 200 << 20
	case e.MaxBytesPerTask < 0:
		return 0
	}
	return e.MaxBytesPerTask
}

// CommentsOnPRs reports whether evidence.pr_comment is on.
func (e Evidence) CommentsOnPRs() bool { return e.PRComment != nil && *e.PRComment }

// VerifyProbe is one GET against the task's app and what its answer must
// hold.
type VerifyProbe struct {
	// Path is appended to verify.app.url, e.g. /dashboard.
	Path string `yaml:"path"`
	// Status is the status the answer must have; 0 accepts anything below
	// 400.
	Status int `yaml:"status"`
	// Contains must all appear in the body; NotContains must not.
	Contains    []string `yaml:"contains"`
	NotContains []string `yaml:"not_contains"`
}

// Knowledge is the project memory (#451): lessons under .orch/knowledge/ that
// later tasks get in their prompt. Off when the key is absent; orch init and
// orch start write it on.
type Knowledge struct {
	Enabled bool `yaml:"enabled"`
	// MaxInPrompt is how many lessons a prompt carries; 0 means 5.
	MaxInPrompt int `yaml:"max_in_prompt"`
	// AutoCapture lets orch write draft lessons from what it saw: a verify
	// rejection the next attempt fixed, a conflict the agent resolved. Nil
	// (absent) means on.
	AutoCapture *bool `yaml:"auto_capture"`
	// CurateEvery runs `orch knowledge curate` at the end of an `orch run`
	// once this many lessons were added since the last curation (#452); 0
	// (absent) never does.
	CurateEvery int `yaml:"curate_every"`
}

// Prompt is knowledge.max_in_prompt with its default.
func (k Knowledge) Prompt() int {
	if k.MaxInPrompt < 1 {
		return 5
	}
	return k.MaxInPrompt
}

// Captures is whether orch writes draft lessons itself.
func (k Knowledge) Captures() bool { return k.Enabled && (k.AutoCapture == nil || *k.AutoCapture) }

// Portal configures what the client portal (`orch publish`) shows beyond the
// project's status.
type Portal struct {
	// Documents are globs, relative to the project root, of the markdown
	// files a client may read — by default what the orch-plan pipeline
	// writes. An empty list publishes no documents.
	Documents []string `yaml:"documents"`
}

// DefaultPortalDocuments is what `portal.documents` lists when a project says
// nothing: the PRDs, architectures and specs the planning pipeline writes.
// `specs/f*.md` rather than `specs/*.md`: orch-spec names specs fN-slug.md,
// and the folder's README is about the folder, not the project.
var DefaultPortalDocuments = []string{"docs/prd/*.md", "docs/arch/*.md", "specs/f*.md"}

// ReportFindings lets agents report bugs in orch itself through the MCP tool
// orch_report_finding. A report is queued, redacted, for the operator, who
// previews it and sends it as a Guria-Studio/orch issue with their own `gh`
// (`orch findings`, or the dashboard's Findings page); nothing is public
// before that (#536).
//
// On in new projects: `orch init` and `orch start` ask once, yes by default,
// and write the answer (#399, #536). Off when the key is absent, so a project
// from before never starts reporting on an upgrade. Go only, no Python source.
type ReportFindings struct {
	Enabled bool `yaml:"enabled"`
}

// Concurrency caps in-flight dispatches. `global_max` is the hard ceiling
// across every backend; `per_provider` is a second gate per backend name.
type Concurrency struct {
	GlobalMax   int            `yaml:"global_max"`
	PerProvider map[string]int `yaml:"per_provider"`
	PerFile     int            `yaml:"per_file"`
}

// Budget is the per-dispatch cap handed to the provider CLI. The rolling
// window guardrail lives in budgets.yaml, not here.
type Budget struct {
	PerDispatchUSD float64 `yaml:"per_dispatch_usd"`
	// PerDispatchExplicit reports whether config.yaml (or dashboard.yaml)
	// wrote `budget.per_dispatch_usd` itself, read from the parsed YAML
	// mapping rather than inferred from the value. Only an explicit value is
	// sent to claude as --max-budget-usd; the default only limits escalation.
	PerDispatchExplicit bool `yaml:"-"`
}

// Retry is the declarative policy F4.6 asks for: one rule per failure class,
// replacing the reaper's hardcoded numbers.
//
// The two scalars Python ships (`backoff_seconds`, `rate_limit_backoff_seconds`)
// are still read, and seed the per-class defaults — an existing config keeps
// behaving the same way without being rewritten. A per-class block always
// wins over the scalar that seeded it.
//
// Class names match `FailureClass` in dispatcher.py, lowercased. `ci_failed`
// has no enum member there because CI failure is decided by the VCS poller,
// not by classifying a subprocess; it is a retry class all the same.
type Retry struct {
	// Legacy scalars. Kept for compatibility, not deprecated: they are the
	// concise way to say "the same everywhere".
	MaxAttempts             int     `yaml:"max_attempts"`
	BackoffSeconds          float64 `yaml:"backoff_seconds"`
	RateLimitBackoffSeconds float64 `yaml:"rate_limit_backoff_seconds"`

	Transient    RetryRule `yaml:"transient"`
	Timeout      RetryRule `yaml:"timeout"`
	RateLimit    RetryRule `yaml:"rate_limit"`
	VersionDrift RetryRule `yaml:"version_drift"`
	CIFailed     RetryRule `yaml:"ci_failed"`
	// Conflict caps the agent dispatches that resolve a PR conflicting with
	// its base (#438); only max_attempts is read. Absent is off; init and
	// start write 1.
	Conflict RetryRule `yaml:"conflict"`
}

// RetryRule is one failure class's policy. Pointers because "absent" and
// "explicitly zero" mean different things: `max_attempts: 0` is "never retry
// this class", which is not the same as "inherit the default".
type RetryRule struct {
	MaxAttempts    *int     `yaml:"max_attempts,omitempty"`
	BackoffSeconds *float64 `yaml:"backoff_seconds,omitempty"`
	// EscalateModel is read by nothing but `orch doctor`, which warns that the
	// key does nothing. It stays so that a file that has it still loads; a
	// change of model comes from the route.
	EscalateModel *bool `yaml:"escalate_model,omitempty"`
}

// Attempts returns the rule's max attempts, falling back to the policy-wide
// scalar.
func (r RetryRule) Attempts(fallback int) int {
	if r.MaxAttempts == nil {
		return fallback
	}
	return *r.MaxAttempts
}

// Backoff returns the rule's backoff, falling back to the given default.
func (r RetryRule) Backoff(fallback float64) float64 {
	if r.BackoffSeconds == nil {
		return fallback
	}
	return *r.BackoffSeconds
}

// State points at the SQLite database. `backend` is accepted only as
// "sqlite" or absent — see the package comment.
type State struct {
	Backend    string `yaml:"backend"`
	SQLitePath string `yaml:"sqlite_path"`
}

// Dashboard is the subset of the Python dashboard config the Go tree keeps.
// Kanban defaults are dropped; a config carrying them loads fine and they
// are ignored. The legacy nested `dashboard.tunnel` block is dropped too
// (see droppedKeys in load.go) — it moved to the top-level Tunnel type
// below (G5.6).
type Dashboard struct {
	Profile                string `yaml:"profile"`
	Token                  string `yaml:"token"`
	ShowSpendToStakeholder bool   `yaml:"show_spend_to_stakeholder"`
	SummaryLanguage        string `yaml:"summary_language"`
	// Language is the client-facing language (en, es or pt): the executive
	// summary, the portal and the PDF report. summary_language is its older
	// name; validate resolves both into the same value.
	Language string `yaml:"language"`
}

// ACP configures the agents orch runs over the Agent Client Protocol: a
// route with `backend: acp` and `cli_model: <agent>[/<model>]`. Go only.
type ACP struct {
	// Agents is the command that runs each agent id, e.g.
	// `opencode: [opencode, acp]`. An id not listed here is looked up in the
	// official ACP registry and run with npx, uvx or its binary on PATH.
	Agents map[string][]string `yaml:"agents"`
}

// Dispatch controls per-task git isolation.
type Dispatch struct {
	WorktreeMode bool   `yaml:"worktree_mode"`
	BaseBranch   string `yaml:"base_branch"`
	// WorktreeSetup is a shell command run inside each fresh worktree before
	// the agent starts, e.g. `pnpm install --frozen-lockfile` (#324). Go only.
	WorktreeSetup string `yaml:"worktree_setup"`
	// IsolateCompose gives each dispatched task its own docker compose
	// project (COMPOSE_PROJECT_NAME), so parallel worktrees do not recreate
	// or remove each other's containers (#343). On by default. Go only.
	IsolateCompose bool `yaml:"isolate_compose"`
	// TDD tells every dispatched agent to work test-first (the orch-tdd
	// skill), and has the local verify send back a change that touches no
	// test file. Off by default. Go only.
	TDD bool `yaml:"tdd"`
	// Sandbox confines every dispatched agent with Landlock to its worktree,
	// the project's database, its CLI's own config and read-only toolchains
	// (#481). Linux only; `orch run` refuses to start when it is on and the
	// kernel cannot enforce it. Off by default. Go only.
	Sandbox bool `yaml:"sandbox"`
	// MinFreeDiskMB holds back a new dispatch in worktree mode while the
	// project's disk has less free space than this (#497). 0, the default
	// for a config without the key, never holds one. Go only.
	MinFreeDiskMB int `yaml:"min_free_disk_mb"`
	// MinFreeMemMB holds back a new dispatch while the machine has less
	// available memory than this, in MB: agents hold hundreds of MB each, and
	// several projects' runs add up. 0, the default for a config without the
	// key, never holds one. Linux and macOS. Go only.
	MinFreeMemMB int `yaml:"min_free_mem_mb"`
	// UnestimatedTimeoutM is the timeout, in minutes, of a task with no
	// estimateHours — every task `orch sync issues` creates (#529). 0, the
	// default for a config without the key, means 60. Go only.
	UnestimatedTimeoutM int `yaml:"unestimated_timeout_m"`
	// SandboxAllow are extra paths a sandboxed agent may read and write, `~/`
	// meaning $HOME: what a hook or tool of the operator's own needs.
	SandboxAllow []string `yaml:"sandbox_allow"`
}

// VCSProviderLocal is vcs.provider's value for a repository with no forge:
// each finished task is squash-merged into the base branch locally, nothing
// is pushed and no PR is opened (#455).
const VCSProviderLocal = "local"

// VCS drives PR creation and CI polling through the `gh` / `glab` CLIs, or,
// with Provider "local", merges finished tasks into the base here.
type VCS struct {
	Provider     string `yaml:"provider"`
	Host         string `yaml:"host"`
	AutoPR       bool   `yaml:"auto_pr"`
	CIMaxRetries int    `yaml:"ci_max_retries"`
	// PRBase is the branch a local work branch's pull request is opened
	// against; "" is origin's default branch (F31).
	PRBase          string `yaml:"pr_base"`
	CIPollIntervalS int    `yaml:"ci_poll_interval_s"`
}

// GitHub configures the CI workflow `orch init` generates.
type GitHub struct {
	TestCommand string `yaml:"test_command"`
	AutoMerge   bool   `yaml:"auto_merge"`
}

// Notifications are fire-and-forget webhooks. An empty URL disables that
// channel; a failing webhook never surfaces into the dispatch loop.
type Notifications struct {
	SlackWebhook   string `yaml:"slack_webhook"`
	DiscordWebhook string `yaml:"discord_webhook"`
	TimeoutS       int    `yaml:"timeout_s"`
	// BudgetAlerts announces a provider's budget window at BudgetAlertPct of
	// its cap and again when it reaches the cap. On by default, which costs
	// nothing without a webhook. Go only.
	BudgetAlerts   bool    `yaml:"budget_alerts"`
	BudgetAlertPct float64 `yaml:"budget_alert_pct"`
	// Progress is the report `orch run` sends every few minutes (#625).
	Progress ProgressReport `yaml:"progress"`
}

// MinProgressEveryMin is the floor of notifications.progress.every_min. One
// minute: the report is a heartbeat a person reads in a channel, and anything
// shorter is a flood there; the loop's own budget alerts check once a minute
// for the same reason. Go only.
const MinProgressEveryMin = 1

// MaxProgressEveryMin is its ceiling, a day: past any run, and far below
// where the interval overflows and every tick is due.
const MaxProgressEveryMin = 24 * 60

// ProgressReport is the periodic progress report of a live `orch run`: done
// and total, what runs, what is blocked and why, spend, ETA and the budget,
// every EveryMin minutes to the webhooks and the run's output (#625).
//
// Off when the key is absent, like report_findings: a channel only gets it
// after the operator said yes, asked once by `orch init` or `orch start`, never
// by `orch run`. `orch notify progress on|off` turns it on and off, and a
// running `orch run` follows the change.
type ProgressReport struct {
	Enabled bool `yaml:"enabled"`
	// EveryMin is the interval in minutes, at least MinProgressEveryMin.
	EveryMin int `yaml:"every_min"`
	// OnlyOnChange skips a report when nothing changed since the last one.
	// Off: a fixed heartbeat is how "quiet" is told apart from "orch died".
	OnlyOnChange bool `yaml:"only_on_change"`
	// Asked reports whether config.yaml (or dashboard.yaml) writes
	// notifications.progress.enabled at all. Absent is "never asked", which
	// `orch run` points out when a webhook is set; an explicit false is "said
	// no", which it does not. Not a key: Load sets it.
	Asked bool `yaml:"-"`
}

// Presentation renames statuses for display. Internal status values never
// change — this is the label the client reads.
type Presentation struct {
	StatusLabels map[string]string `yaml:"status_labels"`
	Branding     Branding          `yaml:"branding"`
}

// Branding is the white-label block (F3.5): what an agency puts on the
// snapshot, the stakeholder bundle and the PDF so a client sees their own
// name rather than ours.
//
// Every field is optional and the zero value changes nothing — a project
// without this block produces the same bytes it produced before the block
// existed, which is the property that makes it safe to add to a document with
// a frozen schema.
type Branding struct {
	// Name replaces the project name in a client-facing header. The project's
	// own `meta.project` stays what it is; this is what the client reads.
	Name string `yaml:"name"`
	// Logo is a path to a local image file, or a `data:` URI already. A path
	// is read and embedded at build time — the document must stand alone, so
	// nothing in it may point at a file the viewer cannot reach.
	Logo string `yaml:"logo"`
	// AccentColor is `#rgb` or `#rrggbb`. Anything else is a config error
	// rather than a silently ignored value: a colour that does not apply is
	// invisible, and the operator would go looking in the wrong place.
	AccentColor string `yaml:"accent_color"`
	// Footer is one line at the bottom of the page — an agency's name, a
	// confidentiality note.
	Footer string `yaml:"footer"`
}

// Configured reports whether anything was set. The zero block is the "no
// branding" case every caller has to distinguish, so it has a name rather
// than four comparisons repeated at each site.
func (b Branding) Configured() bool {
	return b.Name != "" || b.Logo != "" || b.AccentColor != "" || b.Footer != ""
}

// Publish is new in Go (blueprint F2). Nothing reads it yet; it ships now so
// a project's config does not need rewriting when `orch publish` lands, and
// so the key is reserved against a name collision.
type Publish struct {
	// IntervalS is how often `orch publish --watch` re-exports while a run
	// is in flight.
	IntervalS int `yaml:"interval_s"`
	// To is the destination: "dir", "git" or "cloud".
	To string `yaml:"to"`
	// Dir is the output directory for `to: dir`.
	Dir string `yaml:"dir"`
	// GitBranch is the branch pushed for `to: git` — typically gh-pages.
	GitBranch string `yaml:"git_branch"`
}

// DefaultSyncIssuesLabel is the label `orch sync issues` reads when neither
// --label nor `sync.issues_label` says otherwise.
//
// Namespaced on purpose: `orch:task` is a label a human adds to say "this
// issue is work for orch", and the prefix keeps it from colliding with the
// `bug` / `enhancement` labels a repo already uses for its own triage.
const DefaultSyncIssuesLabel = "orch:task"

// Sync configures `orch sync`, which brings work in from a tracker.
//
// New in Go: Python has no `sync` verb, so this key is not a port and no
// Python config file has ever contained it.
type Sync struct {
	// IssuesLabel is the GitHub issue label `orch sync issues` ingests
	// when --label is not passed.
	IssuesLabel string `yaml:"issues_label"`
}

// Tunnel configures the dashboard's optional public URL, a Cloudflare quick
// tunnel (internal/tunnel). There is nothing to choose: `enabled: true` is
// the whole configuration, and the removed provider keys are refused at load
// (removedTunnelKeys in load.go).
type Tunnel struct {
	Enabled bool `yaml:"enabled"`
	// URLParseTimeoutS is how long to wait for cloudflared's URL line before
	// reporting url_parse_timeout; 0 means 30.
	URLParseTimeoutS int `yaml:"url_parse_timeout_s"`
}

// Telemetry controls the anonymous, opt-in usage ping G8.6 (F4.9) adds —
// see internal/telemetry's own package doc for exactly what one event
// carries (never a path, a prompt, a task id, or a project id/name) and
// docs/TELEMETRY.md for the field list as shipped documentation.
//
// Off by default (Enabled's zero value). The standard `DO_NOT_TRACK`
// environment variable always overrides Enabled — see
// internal/telemetry.DoNotTrack — so there is no config knob for it: an
// environment variable a project's own config.yaml cannot see is the
// point.
type Telemetry struct {
	Enabled bool `yaml:"enabled"`
	// Endpoint overrides internal/telemetry's own default (empty until a
	// real collector exists — see that package's defaultEndpoint). Most
	// projects never set this; it exists for a self-hosted collector or a
	// future default once one is chosen.
	Endpoint string `yaml:"endpoint"`
}
