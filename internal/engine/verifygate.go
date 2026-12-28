package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	bundle "github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// EventVerifyStarted records that an attempt's agent exited cleanly and orch
// is verifying its work: when it exited, and how long it ran. The attempt's
// outcome is written only after the verify, minutes later, so this is what
// says the agent is done meanwhile, and what is left if orch dies there
// (#992). `attempt` is the dispatch attempt, as on `dispatch` and `success`.
const EventVerifyStarted = "verify_started"

// EventVerifyFailed records a local verify that failed an attempt: the
// reason the agent reads, and the review's findings uncut (#463).
const EventVerifyFailed = "verify_failed"

// EventVerifyPassed records a local verify that passed an attempt: the
// commands it ran and the reviewer that read the diff (#463).
const EventVerifyPassed = "verify_passed"

// EventE2EReport records the E2E results of one verified attempt: the counts,
// and the report the dashboard opens.
const EventE2EReport = "e2e_report"

// defaultVerifyMaxAttempts is verify.max_attempts when it is unset or below 1.
const defaultVerifyMaxAttempts = 2

// Verifier checks an agent's work in its worktree after a clean exit and
// before the push (verify.enabled). It returns what failed, written for the
// agent's next attempt, or "" when the work passes. internal/verify is the
// implementation; its request and result types live in internal/contract so
// it does not import this package.
type Verifier interface {
	Verify(ctx context.Context, req VerifyRequest) VerifyResult
}

// VerifyResult is the verdict on one attempt's work.
type VerifyResult = contract.VerifyResult

// VerifyCommand is one check the verify ran.
type VerifyCommand = contract.VerifyCommand

// VerifyFinding is one review finding, as internal/ci's Finding has it.
type VerifyFinding = contract.VerifyFinding

// E2ESummary is an E2E run in counts, and where its full report is.
type E2ESummary = contract.E2ESummary

// VerifyRequest is one clean exit's work to verify.
type VerifyRequest = contract.VerifyRequest

// verifies reports whether a clean exit's work is checked before the push.
func (s *Scheduler) verifies() bool {
	return s.Verifier != nil && s.Worktree != nil && s.Opts.WorktreeMode
}

// verifyOutcome runs the local verify on a clean exit, from the dispatch's
// supervising goroutine: tests and a review take minutes, and the run loop
// must not wait on them. The work is committed first, so the review reads it
// as the diff the push would publish. A task landed here (vcs.provider:
// local) has the base merged into its worktree first when it moved and
// merges cleanly, so what is verified is what would land (#522). skipReview
// is the re-verify after the base moved again: the checks run, the LLM
// review that already read the agent's diff does not, unless the merge holds
// what it has not read (MergeResult.Unlike).
func (s *Scheduler) verifyOutcome(task model.Task, d Dispatch, attempt int, out *Outcome, skipReview bool) {
	if !out.Result.Success || out.NotCommitted != "" || !s.verifies() {
		return
	}
	ctx := context.Background()
	if out.NotCommitted = s.commitWork(ctx, d.Req.TaskID, d.Cwd); out.NotCommitted != "" {
		return
	}
	var baseMoved, unread bool
	if s.Opts.LocalMerge {
		baseMoved, unread = s.catchUpBase(ctx, d.Req.TaskID)
	}
	closesPackage, closesPhase := s.e2eMoment(d.Req.TaskID)
	req := VerifyRequest{
		TaskID: d.Req.TaskID, Attempt: attempt, Writer: d.Req.Route.Backend, WriterModel: d.Req.Route.CLIModel, Dir: d.Cwd, Env: d.Env,
		Title: task.Title, Description: task.Description, SpecRef: task.SpecRef,
		ArtifactsDir: E2EArtifactsDir(s.Opts.StateDir, s.Opts.RunID, d.Req.TaskID, attempt),
		SkipReview:   skipReview && !unread,
		Withhold:     s.withholdSecrets(d),
		BaseCommit:   s.reviewBase(ctx, d.Req.TaskID),
		DepsCommit:   s.depsCommit(d.Req.TaskID), // restored by reviewBase above

		ClosesPackage: closesPackage, ClosesPhase: closesPhase,
	}
	s.fillE2EMark(&req, d.Req.TaskID)
	if d.Req.Route.SmallTasks() {
		req.ScopeFiles = task.Files
		if k, ok := s.Worktree.(baseKeeper); ok {
			_, req.StartCommit = k.Commits(d.Req.TaskID) // restored by reviewBase above
		}
	}
	res := s.Verifier.Verify(ctx, req)
	s.recordOpinionSpend(ctx, d, attempt, res.Opinion)
	out.VerifyFailure, out.E2E, out.Verify = res.Failure, res.E2E, &res
	out.VerifyBaseMoved = out.VerifyBaseMoved || baseMoved
}

// recordExit records what the attempt cost and how its agent ended, from the
// supervising goroutine: the outcome is recorded only once the work is
// verified, and an orch that died before that lost both (#1006).
func (s *Scheduler) recordExit(d Dispatch, attempt int, out Outcome) {
	if s.Backend == nil {
		return
	}
	if err := s.Backend.RecordExit(context.Background(), s.Opts.RunID, d, out, attempt); err != nil {
		s.logger().Error("recording the agent's exit failed; it is tried again with the outcome", "task", d.Req.TaskID, "err", err)
	}
}

// recordVerifyStart records verify_started for an attempt verifyOutcome is
// about to verify. From the supervising goroutine, like the review's spend:
// waiting for the run loop would leave nothing written if orch died first.
func (s *Scheduler) recordVerifyStart(d Dispatch, attempt int, out Outcome) {
	if !out.Result.Success || out.NotCommitted != "" || !s.verifies() || s.Backend == nil {
		return
	}
	if err := s.Backend.AppendEngineEvent(context.Background(), s.Opts.RunID, EventVerifyStarted,
		d.Req.TaskID, string(d.Req.Route.Backend), map[string]any{
			"attempt":          attempt,
			"agent_exited_at":  utcSecond(out.StartedAt.Add(out.Duration)),
			"agent_duration_s": out.Duration.Seconds(),
		}); err != nil {
		s.logger().Error("recording the start of the verify failed", "task", d.Req.TaskID, "err", err)
	}
}

// baseChecker is the worktree manager's view of the base (#522):
// managerAdapter has it, test doubles that do not are treated as never
// behind, which is how every run behaved before.
type baseChecker interface {
	BehindBase(ctx context.Context, taskID, baseBranch string) (behind bool, conflicts []string, err error)
}

// baseMovedCleanly reports whether the base has commits the task's branch
// lacks and would merge into it without a conflict. A conflict is left to
// the land, which hands it to the agent (#438).
func (s *Scheduler) baseMovedCleanly(ctx context.Context, taskID string) bool {
	bc, ok := s.Worktree.(baseChecker)
	if !ok {
		return false
	}
	behind, conflicts, err := bc.BehindBase(ctx, taskID, s.baseBranch())
	if err != nil {
		s.logger().Warn("checking whether the base moved failed; verifying the work as it is", "task", taskID, "err", err)
		return false
	}
	return behind && len(conflicts) == 0
}

// catchUpBase merges a base that moved cleanly into the task's worktree, and
// reports whether it did, and whether the merge holds what orch's own would
// not (worktree.MergeResult.Unlike).
func (s *Scheduler) catchUpBase(ctx context.Context, taskID string) (moved, unread bool) {
	if !s.baseMovedCleanly(ctx, taskID) {
		return false, false
	}
	res, err := s.Worktree.MergeBase(ctx, taskID, s.baseBranch())
	if err != nil || len(res.Conflicts) > 0 {
		s.logger().Warn("merging the moved base into the worktree failed; verifying the work as it is",
			"task", taskID, "conflicts", res.Conflicts, "err", err)
		return false, false
	}
	s.logger().Info("the base moved while the task worked; merged it in before the verify", "task", taskID, "base", s.baseBranch())
	return res.Moved, res.Unlike
}

// reverifyBeforeLand catches a local land whose verify passed while the base
// moved on (#522): another task landed during the verify, and the verified
// tree is no longer the one that would land. The dispatch stays in flight —
// its slot and lock held, as through the first verify — while a goroutine
// merges the base in, runs the checks again without the review, and posts
// the outcome back for the reaper. Reports whether it did; the reaper then
// leaves the completion alone.
//
// Each round needs another land in between, and lands take turns in this
// reaper, so the rounds end when the other tasks do.
func (s *Scheduler) reverifyBeforeLand(ctx context.Context, c completion, entry *InFlight) bool {
	out := c.outcome
	id := entry.Task.ID
	if !s.Opts.LocalMerge || !s.verifies() || !out.Result.Success || out.Verify == nil ||
		out.VerifyFailure != "" || out.GuardBlock != "" || out.NotCommitted != "" {
		return false
	}
	if _, stopping := s.stopping[c.pid]; stopping || s.taskStatusIs(ctx, id, model.StatusBlocked) {
		return false
	}
	if !s.baseMovedCleanly(ctx, id) {
		return false
	}
	s.logger().Info("the base moved during the verify; verifying again with it merged in", "task", id, "base", s.baseBranch())
	reviewed := *out.Verify
	go func() {
		s.verifyOutcome(entry.Task, entry.Dispatch, entry.Attempt, &out, true)
		// A re-verify that did review keeps what it found.
		if v := out.Verify; v != nil && v.Failure == "" && v.Reviewer == "" && v.ReviewUnavailable == "" {
			// The pass stands on the attempt's own review.
			v.Reviewer, v.ReviewModel, v.ReviewUnavailable, v.Findings, v.ReviewDurationS =
				reviewed.Reviewer, reviewed.ReviewModel, reviewed.ReviewUnavailable, reviewed.Findings, reviewed.ReviewDurationS
			v.ReviewFallback, v.NotRead, v.SecondReviewer = reviewed.ReviewFallback, reviewed.NotRead, reviewed.SecondReviewer
			v.BriefLeftOut = reviewed.BriefLeftOut
			v.Opinion = reviewed.Opinion
		}
		s.done <- completion{pid: c.pid, outcome: out}
	}()
	return true
}

// recordVerify records a verified attempt's verdict: verify_passed, or
// verify_failed with the reason and the findings, sent back or not.
func (s *Scheduler) recordVerify(ctx context.Context, entry *InFlight, res *VerifyResult, baseMoved, sentBack bool) {
	if res == nil {
		return
	}
	manifest := s.recordEvidence(entry, res)
	if s.Backend == nil {
		return
	}
	id := entry.Task.ID
	event, extra := EventVerifyPassed, map[string]any{
		"attempt": s.verifyAttempts[id] + 1, "commands": res.Commands,
		"reviewer": res.Reviewer, "review_model": res.ReviewModel,
	}
	if res.Failure != "" {
		event, extra = EventVerifyFailed, map[string]any{
			"attempt": s.verifyAttempts[id] + 1, "reason": truncateReason(res.Failure), "sent_back": sentBack,
		}
	}
	e2eExtra(extra, *res)
	if res.Failure != "" {
		s.noteRejected(ctx, id, extra)
	}
	if res.ScopeUnchecked != "" {
		extra["scope_unchecked"] = res.ScopeUnchecked
	}
	if res.Opinion != nil {
		extra["judge"] = res.Opinion
	}
	if res.ReviewFallback != "" {
		extra["review_fallback"] = res.ReviewFallback
	}
	if len(res.NotRead) > 0 {
		extra["not_read"] = res.NotRead
	}
	if len(res.BriefLeftOut) > 0 {
		extra["brief_left_out"] = res.BriefLeftOut
	}
	if res.SecondReviewer != "" {
		extra["second_reviewer"] = res.SecondReviewer
	}
	if res.E2ERan && res.Failure == "" {
		extra["e2e_ran"] = true
	}
	if len(res.Findings) > 0 {
		extra["findings"] = res.Findings
	}
	if baseMoved {
		extra["base_moved"] = true
	}
	if res.ReviewUnavailable != "" {
		extra["review_unavailable"] = res.ReviewUnavailable
	}
	if res.ReviewDurationS > 0 {
		extra["review_duration_s"] = res.ReviewDurationS
	}
	if manifest != "" {
		extra["evidence"] = manifest
	}
	if rows, ok := s.reviewSpend(ctx, entry); ok {
		extra["review_spend"] = rows
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, event, id, string(entry.Route.Backend), extra); err != nil {
		s.logger().Error("recording the verify result failed", "task", id, "err", err)
	}
}

// reviewSpend is what the reviews of entry's attempt cost, one spend row each;
// false when they cannot be read, and the event then says nothing of them.
func (s *Scheduler) reviewSpend(ctx context.Context, entry *InFlight) ([]map[string]any, bool) {
	b, ok := s.Backend.(interface {
		AllSpend(context.Context, time.Time) ([]state.Spend, error)
	})
	if !ok || entry.Spawned == nil {
		return nil, false
	}
	spent, err := b.AllSpend(ctx, entry.Spawned.StartedAt.Truncate(time.Second))
	if err != nil {
		s.logger().Error("reading what the review cost failed", "task", entry.Task.ID, "err", err)
		return nil, false
	}
	rows := []map[string]any{}
	for _, row := range spent {
		if task, _, ok := state.ReviewedTask(row.TaskID); ok && task == entry.Task.ID {
			rows = append(rows, costFields(row))
		}
	}
	return rows, true
}

// recordEvidence writes a verified attempt's evidence manifest into the
// task's history (#520) and returns its path under the state directory, ""
// when it could not be written. Work that passed is kept on entry, for
// promoteEvidence once it is pushed.
func (s *Scheduler) recordEvidence(entry *InFlight, res *VerifyResult) string {
	if s.Opts.StateDir == "" {
		return ""
	}
	id := entry.Task.ID
	m := bundle.Build(s.Opts.StateDir, bundle.Attempt{
		TaskID: id, Title: entry.Task.Title, RunID: s.Opts.RunID, Attempt: entry.Attempt, At: s.now(),
		ArtifactsDir: E2EArtifactsDir(s.Opts.StateDir, s.Opts.RunID, id, entry.Attempt),
	}, *res)
	rel, err := bundle.Record(s.Opts.StateDir, m)
	if err != nil {
		s.logger().Error("writing the task's evidence failed", "task", id, "err", err)
		return ""
	}
	if m.Verdict != bundle.VerdictFailed {
		entry.Evidence = &m
	}
	return rel
}

// promoteEvidence makes the pushed attempt's manifest the task's evidence,
// at <state>/evidence/<task>/evidence.json (#520).
func (s *Scheduler) promoteEvidence(entry *InFlight) {
	if entry.Evidence == nil || s.Opts.StateDir == "" {
		return
	}
	if err := bundle.Promote(s.Opts.StateDir, *entry.Evidence); err != nil {
		s.logger().Error("writing the task's evidence failed", "task", entry.Task.ID, "err", err)
	}
}

// evidenceCommenter is a forge that keeps one marked comment on a PR;
// *vcs.GitHubProvider is one.
type evidenceCommenter interface {
	UpsertPRComment(prURL, marker, body string) error
}

var _ evidenceCommenter = (*vcs.GitHubProvider)(nil)

// commentEvidence posts the pushed attempt's evidence on its PR (#520
// §3.2): one comment, edited in place on every later push, so a CI retry
// does not add another. A forge that cannot comment, and a comment that
// fails, cost the summary, not the task.
func (s *Scheduler) commentEvidence(entry *InFlight, prURL string) {
	c, ok := s.VCS.(evidenceCommenter)
	if !ok || entry.Evidence == nil || !s.Opts.Cfg.Evidence.CommentsOnPRs() {
		return
	}
	if err := c.UpsertPRComment(prURL, bundle.CommentMarker, bundle.Comment(*entry.Evidence, s.Opts.Cwd)); err != nil {
		s.logger().Warn("posting the evidence comment on the PR failed", "task", entry.Task.ID, "pr", prURL, "err", err)
	}
}

// E2EArtifactsDir is where one attempt's E2E report and files are kept:
// <state>/e2e/<run>/<task>/attempt-<n>.
func E2EArtifactsDir(stateDir, runID, taskID string, attempt int) string {
	return filepath.Join(stateDir, "e2e", runID, taskID, fmt.Sprintf("attempt-%d", attempt))
}

// recordE2E records an attempt's E2E results, whatever its verdict.
func (s *Scheduler) recordE2E(ctx context.Context, entry *InFlight, e *E2ESummary) {
	if e == nil || s.Backend == nil {
		return
	}
	extra := map[string]any{
		"attempt": entry.Attempt,
		"passed":  e.Passed, "failed": e.Failed, "flaky": e.Flaky, "skipped": e.Skipped,
		"report": e.Report,
	}
	if e.Suite != "" {
		extra["suite"] = e.Suite
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventE2EReport, entry.Task.ID,
		string(entry.Route.Backend), extra); err != nil {
		s.logger().Error("recording the E2E report failed", "task", entry.Task.ID, "err", err)
	}
}

// commitWork commits what the agent left in its worktree, minus the files it
// was given (the feedback, a package's diff): those are not the branch's. It returns why it
// could not, "" when it could: a branch pushed then lacks the work, and the
// worktree is the only place that has it.
func (s *Scheduler) commitWork(ctx context.Context, taskID, workdir string) string {
	if err := worktree.RemoveAgentFiles(workdir); err != nil {
		s.logger().Error("worktree: removing orch's files for the agent failed", "task", taskID, "err", err)
	}
	if err := s.commitPending(ctx, taskID); err != nil {
		s.logger().Error("worktree: commit failed; the worktree is left as it is", "task", taskID, "worktree", workdir, "err", err)
		s.disown(taskID)
		why := err.Error()
		// What git or a hook said, without the command that fills a reason.
		var gitErr *worktree.Error
		if errors.As(err, &gitErr) && strings.TrimSpace(gitErr.Stderr) != "" {
			why = strings.TrimSpace(gitErr.Stderr)
		}
		return "the agent's work could not be committed, so it was not published. It is in " + workdir +
			"; fix this and set the task to todo, and it starts over with that work kept for `orch task salvage`: " + why
	}
	return ""
}

// commitPending commits the task's work, trying twice: a pre-commit hook that
// reformats files fails the commit it does that in, and passes the next one,
// which stages what it changed.
func (s *Scheduler) commitPending(ctx context.Context, taskID string) error {
	err := s.Worktree.CommitPending(ctx, taskID)
	if err == nil {
		return nil
	}
	s.logger().Warn("worktree: commit failed; trying once more, in case a hook fixed the files", "task", taskID, "err", err)
	return s.Worktree.CommitPending(ctx, taskID)
}

// disown leaves the task's worktree out of the cleanup at the end of the run.
func (s *Scheduler) disown(taskID string) {
	if ad, ok := s.Worktree.(worktreeAdopter); ok {
		ad.Disown(taskID)
	}
}

// verifyMax is how many times a task is sent back before it is blocked.
func (s *Scheduler) verifyMax() int {
	if s.Opts.Cfg.Verify.MaxAttempts < 1 {
		return defaultVerifyMaxAttempts
	}
	return s.Opts.Cfg.Verify.MaxAttempts
}

// sendBack returns a task whose work failed the local verify to its agent:
// the worktree is kept with the work committed in it, the failure is left in
// the feedback file the prompt points at, and the retry runs there at once.
// Nothing was pushed.
func (s *Scheduler) sendBack(ctx context.Context, entry *InFlight, out Outcome) error {
	id := entry.Task.ID
	s.verifyAttempts[id]++
	s.keepRejection(id, out)
	if err := writeFeedback(entry.Dispatch.Cwd, verifyFeedbackHeading, out.VerifyFailure); err != nil {
		s.logger().Error("writing the verify feedback failed; the retry runs without it", "task", id, "err", err)
	}
	s.retryWorktree[id] = entry.Dispatch.Cwd
	s.logger().Warn("the local verify failed; sending the task back to its agent",
		"task", id, "attempt", s.verifyAttempts[id], "of", s.verifyMax())

	if s.Backend != nil {
		// The agent has most likely reported the task done already, and done
		// only reopens to todo.
		if err := transitionThroughTodo(ctx, s.Backend, id, model.StatusTodo, "local verify failed; sent back to its agent"); err != nil {
			s.logger().Error("reopening the task failed", "task", id, "err", err)
		}
	}
	if err := s.Queue.MarkTodo(id); err != nil {
		s.logger().Error("resetting to todo failed", "task", id, "err", err)
	}
	s.retryQueue = append(s.retryQueue, RetryItem{
		Task:       entry.Task,
		Route:      entry.Route,
		Attempt:    entry.Attempt + 1,
		EarliestAt: s.now(),
	})
	return nil
}

// reviewUnavailableSection tells the PR's reader the local review did not
// run, so the PR is not mistaken for reviewed work (#539).
func reviewUnavailableSection(reason string) string {
	if reason == "" {
		return ""
	}
	return "\n\n**Not reviewed by orch's local verify**: " + reason + ". Review this change yourself."
}

// verifyBlockReason is the block reason once the send-backs are used up.
func verifyBlockReason(failure string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(failure), "\n")
	return truncateReason(fmt.Sprintf("local verify still failing after the agent's retries: %s", first))
}

// writeFeedback leaves what failed in workdir for the agent's next attempt,
// under the file name the prompt's feedback block points at.
func writeFeedback(workdir, heading, body string) error {
	path := filepath.Join(workdir, CIFeedbackFile)
	if err := os.WriteFile(path, []byte("# "+heading+"\n\n"+body), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
