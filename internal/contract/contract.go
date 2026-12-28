// Package contract holds the types the engine trades with the packages it
// drives or is driven by — internal/ci and internal/verify — so they can name
// them without importing the engine (#550). It is a leaf: besides model and
// providers it imports nothing of orch's. The engine re-exports each type
// under its old name (engine.Dispatch is contract.Dispatch).
package contract

import (
	"context"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
)

// Dispatch is one task's run: which provider, with what, and for how long.
type Dispatch struct {
	// Provider runs the task. Required.
	Provider providers.Provider
	// Req is handed to the provider's Argv.
	Req providers.Request
	// PromptPath, LogPath and Cwd are as in engine.SpawnRequest.
	PromptPath string
	LogPath    string
	Cwd        string
	// Timeout is the wall-clock budget, normally from engine.TimeoutFor.
	Timeout time.Duration
	// Env, when non-nil, replaces the inherited environment.
	Env Env
	// BaseCommit is the base orch read for this attempt's review, and
	// StartCommit where the agent's own work starts; "" without a worktree.
	// Both go in the dispatch event: a later run takes them from there.
	BaseCommit, StartCommit string
	// DepsCommit is where the branch stood with its dependencies merged in,
	// "" when none was; recorded as the two above.
	DepsCommit string
	// OriginID names the address the base was asked at, OriginLocal one on
	// this machine: recorded so a later run notices another one.
	OriginID    string
	OriginLocal bool
}

// Outcome is everything one completed dispatch produced.
type Outcome struct {
	// Result is the provider's verdict, with the engine's own reasons
	// stamped on top where it owns them (a timeout overrides whatever the
	// CLI managed to print).
	Result providers.Result
	// Failure is the retry-policy class. Empty on success.
	Failure providers.Failure
	// PID is the child's pid, which is also its process-group id.
	PID int
	// StartedAt and Duration feed the spend row.
	StartedAt time.Time
	Duration  time.Duration
	// TimedOut is true when the engine killed the child rather than the
	// child exiting on its own.
	TimedOut bool
	// ActiveAtTimeout is true when a timed-out child's log was still growing
	// as the timeout fired: it was working, not hung (#529).
	ActiveAtTimeout bool
	// LogPath is where the captured output landed.
	LogPath string
	// Stopped is true when the operator stopped the attempt (#356), and
	// Held when they also held the task. A stopped attempt is cancelled, not
	// failed: it is neither classified nor retried by the retry policy.
	Stopped, Held bool
	// VerifyFailure is what the local verify found wrong with a clean exit's
	// work (verify.enabled), for the agent's next attempt. Empty when the
	// work passed or was not verified.
	VerifyFailure string
	// E2E is the attempt's E2E run, when the verify collected one.
	E2E *E2ESummary
	// Verify is the local verify's whole result, nil when it did not run.
	Verify *VerifyResult
	// VerifyBaseMoved says the base had moved and was merged into the
	// worktree before that verify ran (#522), so a failure may be the
	// combination rather than the agent's work alone.
	VerifyBaseMoved bool
	// GuardBlock is why the pre-PR guard (#484) refused the work, and
	// GuardWarnings what it let through for the PR body to name. Neither
	// ever holds a matched secret.
	GuardBlock    string
	GuardWarnings []string
	// NotCommitted is why the agent's work could not be committed, so that it
	// is neither verified nor published, and its worktree is left as it is.
	NotCommitted string
	// ServerPause is why this attempt pauses its route's server at once, ""
	// when it does not, and ServerErr what the server's probe answered (F29).
	ServerPause string
	ServerErr   error
	// ServerOver says the attempt failed as its server would and is still the
	// task's own failure: it did so too many times in a row.
	ServerOver bool
}

// ShouldRetryWithFallback reports whether the reap loop should swap in the
// route's fallback_cli_model before retrying (FR-D-7). Port of the
// `should_retry_with_fallback` flag Python sets on a VERSION_DRIFT failure.
//
// Derived rather than stored: Python keeps it as a field on DispatchResult,
// and a field that must agree with Classify is a field that eventually does
// not.
func (o Outcome) ShouldRetryWithFallback(route model.RouteEntry) bool {
	return o.Failure == providers.FailureVersionDrift && route.FallbackCLIModel != nil
}

// Runner runs one dispatch outside the task loop. engine.OneShot is the
// implementation: the engine's spawn and supervision, its spend row and its
// budget gate.
type Runner interface {
	Run(ctx context.Context, d Dispatch) (Outcome, error)
}

// OverBudgetError is a Runner's refusal to start a provider that is over its
// budget window.
type OverBudgetError struct{ Backend, Reason string }

func (e *OverBudgetError) Error() string {
	return e.Backend + " is over its budget window: " + e.Reason
}

// VerifyResult is the verdict on one attempt's work.
type VerifyResult struct {
	// E2EFailed: an E2E command failed. E2ERan: every E2E command of the
	// moment ran and passed. NeedsPerson are the E2E test files changed after a
	// failure: the work is not sent back. All zero without verify.e2e_smoke.
	E2EFailed, E2ERan bool
	NeedsPerson       []string
	// E2EFailedTests are the failing tests the report names, "file › title".
	// NotRun are the ones that failed before and a pass did not show as passed;
	// NeedsPerson then holds their files.
	E2EFailedTests, NotRun []string
	// ScopeUnchecked says why a small task's file list was not checked (F31.3),
	// "" when it was or there is none.
	ScopeUnchecked string
	// Failure is what failed, written for the agent's next attempt; empty
	// when the work passes.
	Failure string
	// E2E summarises the E2E run, when verify.e2e_report collected one.
	E2E *E2ESummary
	// Commands are the checks that ran, in order, with how long each took.
	Commands []VerifyCommand
	// Opinion is the judge's, nil when it is off or was not asked. Nothing
	// reads it to decide anything.
	Opinion *JudgeOpinion
	// Reviewer and ReviewModel name who reviewed the diff; empty when no
	// review completed.
	Reviewer, ReviewModel string
	// Findings are the review's, blocking and minor.
	Findings []VerifyFinding
	// ReviewUnavailable says why a review that was asked for did not happen
	// (no other provider, or no answer that parsed after a retry). The work
	// is not failed for it, and not counted as reviewed either (#539).
	// DescribeReviewGaps words it; ShortReviewReason leaves the details out.
	ReviewUnavailable string
	// ReviewFallback says why Open Code Review did not run when another
	// provider reviewed in its place.
	ReviewFallback string
	// NotRead are the files of the change Open Code Review did not read, and
	// SecondReviewer who else read the change because of them.
	NotRead        []UnreadFile
	SecondReviewer string
	// BriefLeftOut are the files Open Code Review's background would have held
	// and does not, with why.
	BriefLeftOut []UnreadFile
	// ReviewDurationS is how long the review took, every try included and
	// completed or not; 0 when none was asked for.
	ReviewDurationS float64
	// HeadSHA and BaseSHA are the commit verified and where its branch
	// left the base; Diff is the change between them in numbers. Empty
	// when git could not say (#520).
	HeadSHA, BaseSHA string
	Diff             *DiffStat
	// Probes are verify.app.probes' results, in order, up to the first
	// that failed (#520).
	Probes []VerifyProbe
}

// UnreadFile is a file Open Code Review did not read, and why.
type UnreadFile struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// ReviewGap is why one provider gave no review.
type ReviewGap struct {
	Backend string
	// What happened, in orch's own words and the same for every task it
	// happens to: nothing a provider printed, and no ": ".
	What string
	// Detail is the rest, the provider's own message included.
	Detail string
}

// DescribeReviewGaps is a ReviewUnavailable: everything in orch's words
// first, then the details. In that order no detail, whatever a provider put in
// it, passes for orch's words in ShortReviewReason (#1002).
func DescribeReviewGaps(gaps []ReviewGap) string {
	var whats, details []string
	for _, g := range gaps {
		whats = append(whats, g.What)
		switch {
		case g.Detail == "":
		case len(gaps) == 1:
			details = append(details, g.Detail)
		default:
			details = append(details, g.Backend+": "+g.Detail)
		}
	}
	short := strings.Join(whats, "; then ")
	if len(details) == 0 {
		return short
	}
	return short + ": " + strings.Join(details, "; ")
}

// ShortReviewReason is a ReviewUnavailable without the details: the part in
// orch's own words.
func ShortReviewReason(reason string) string {
	short, _, _ := strings.Cut(reason, ": ")
	return short
}

// VerifyProbe is one content check against the task's app: the path, the
// status it answered, and, when it failed, why. Never the app's URL.
type VerifyProbe struct {
	Path   string `json:"path"`
	Status int    `json:"status"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// VerifyCommand is one check the verify ran.
type VerifyCommand struct {
	Command   string  `json:"command"`
	DurationS float64 `json:"duration_s"`
	// Kind is what sort of check it is: tests, typecheck, lint, build,
	// install, e2e, or "" when the command does not say (#520).
	Kind string `json:"kind,omitempty"`
}

// DiffStat is a change in numbers: files touched, lines added and removed,
// and the files that changed most, biggest first.
type DiffStat struct {
	Files      int      `json:"files"`
	Insertions int      `json:"insertions"`
	Deletions  int      `json:"deletions"`
	Top        []string `json:"top,omitempty"`
}

// VerifyFinding is one review finding, as internal/ci's Finding has it.
type VerifyFinding struct {
	Severity string `json:"severity"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	// Level and Category are Open Code Review's own words for a finding
	// (critical, high, medium, low; security, bug, …), "" from another
	// reviewer or when it gave none.
	Level    string `json:"level,omitempty"`
	Category string `json:"category,omitempty"`
	// HoldsSecret: the words this finding was cut from hold a known secret
	// format, so the judge is not asked about it. Never written down.
	HoldsSecret bool `json:"-"`
}

// E2ESummary is an E2E run in counts, and where its full report is.
type E2ESummary struct {
	Passed, Failed, Flaky, Skipped int
	// Report is the report file, under ArtifactsDir.
	Report string
	// Suite is which of the two ran: SuiteSmoke or SuiteFull, "" in a project
	// without verify.e2e_smoke.
	Suite string
}

// MaxFailedTests is how many failed E2E tests are recorded of a run.
const MaxFailedTests = 50

// The suites an E2E run can be of (verify.e2e_smoke).
const (
	SuiteSmoke = "smoke"
	SuiteFull  = "full"
)

// VerifyRequest is one clean exit's work to verify.
type VerifyRequest struct {
	TaskID string
	// Attempt is the task's dispatch attempt; the review's spend row is named
	// after it (#470).
	Attempt int
	// Writer is the backend that did the work; the review picks another.
	Writer model.Backend
	// WriterModel is the route's cli_model, "" for the CLI's default: the
	// model that wrote the work does not review it either.
	WriterModel string
	// ClosesPackage and ClosesPhase choose the E2E commands in a project with
	// verify.e2e_smoke, and are false without it. A package's closer runs the
	// smoke flows; ClosesPhase is the full suite, which a task also takes when
	// its phase lacks a closing task or its id says no package.
	ClosesPackage, ClosesPhase bool
	// E2EMarked: an E2E run of the task failed and none has passed since, so a
	// changed E2E test stops the verify. E2EFailedHead is the commit it failed
	// at, "" when unknown. Both are zero without verify.e2e_smoke.
	E2EMarked     bool
	E2EFailedHead string
	// E2EApproved are the changed test files a person let through, by path:
	// the blob they saw, "" for a removed file. Only those contents pass.
	E2EApproved map[string]string
	// E2EFailedSmoke and E2EFailedFull are the tests that failed since the last
	// good pass, by the suite they failed in: the mark ends only with a pass
	// that shows them as passed.
	E2EFailedSmoke, E2EFailedFull []string
	// ScopeFiles is the file list of a task whose attempt ran on a small route
	// (F31.3): a change outside it fails the verify. Empty on any other.
	ScopeFiles []string
	// Title, Description and SpecRef are the task's, for the reviewer to
	// check the change against (#539).
	Title, Description, SpecRef string
	// Dir is the task's worktree, with the work committed.
	Dir string
	// BaseCommit is the base as orch read it itself: the change is what the
	// branch adds since merge-base(BaseCommit, HEAD). No ref stands for it,
	// as the agent can move them all. "" compares against the base by name.
	BaseCommit string
	// StartCommit is where the agent's own work starts, "" when unknown: what
	// ScopeFiles is checked against.
	StartCommit string
	// DepsCommit is where the branch stood with the dependencies orch merged
	// into it and nothing of its own, "" when none was: the review leaves
	// that work out.
	DepsCommit string
	// Env is the agent's own environment: the task's ORCH_TASK_SLOT and
	// COMPOSE_PROJECT_NAME, so the checks and the app run as the task's.
	Env Env
	// ArtifactsDir is where this attempt's E2E report and the files its
	// tests left are kept, under the state directory.
	ArtifactsDir string
	// SkipReview runs the checks and the E2E without the LLM review: a
	// re-verify after the base moved (#522) re-checks the combination, and
	// the agent's diff it would read is the one already reviewed.
	SkipReview bool
	// Withhold, when set, is asked before the change is sent to a reviewer,
	// with what would be sent: the diff, uncut, and what the task asked for.
	// Anything but "" keeps it from being sent, and is the ReviewUnavailable.
	Withhold func(ctx context.Context, diff, brief string) string
}

// JudgeOpinion is what a decision model answered about a change (ARCH 009):
// the `judge` field of the verify events and of the evidence. It decides
// nothing.
type JudgeOpinion struct {
	// Provider is the destination asked (openrouter, typesafe, own, 9router)
	// and Model the model asked; ReportedModel is the one the answer names,
	// "" when it names none.
	Provider      string        `json:"provider"`
	Model         string        `json:"model"`
	ReportedModel string        `json:"reported_model,omitempty"`
	Answers       []JudgeAnswer `json:"answers,omitempty"`
	// Partial: the judge saw only a part of the change.
	Partial bool `json:"partial,omitempty"`
	// Unavailable is one of orch's fixed words (internal/judge's Failure) for
	// why there are no answers; it is set only when there are none.
	Unavailable string `json:"unavailable,omitempty"`
	// SecretIn names what held what looks like a secret, never the value:
	// title, description, spec section, criteria, file names, diff, a secret
	// file or a review finding.
	SecretIn    []string `json:"secret_in,omitempty"`
	DurationS   float64  `json:"duration_s,omitempty"`
	InputTokens int      `json:"input_tokens,omitempty"`
	// CostUSD means nothing without CostReported.
	CostUSD      float64 `json:"cost_usd,omitempty"`
	CostReported bool    `json:"cost_reported,omitempty"`
}

// The kinds of a JudgeAnswer.
const (
	JudgeCriterion = "criterion"
	JudgeTests     = "tests"
	JudgeFinding   = "finding"
	JudgeSteer     = "steer"
)

// JudgeAnswer is one question's answer.
type JudgeAnswer struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Text is the criterion or the finding asked about.
	Text string `json:"text"`
	// P is the probability of yes, and Answer yes, no, unsure or not_seen.
	P      float64 `json:"p"`
	Answer string  `json:"answer"`
	// Partial: a yes on a part of the change.
	Partial bool `json:"partial,omitempty"`
	// Held: a finding that was not asked about because it holds what looks
	// like a secret.
	Held bool `json:"held,omitempty"`
}
