package engine

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/project"
)

// guardOutcome runs the pre-PR guard (#484) on a clean exit's diff, from the
// dispatch's supervising goroutine like verifyOutcome, and after it: work the
// verify sends back is guarded on the attempt that passes.
func (s *Scheduler) guardOutcome(d Dispatch, out *Outcome) {
	g := s.Opts.Cfg.Guard
	on := func(rule string) bool { m := g.Mode(rule); return m == "block" || m == "warn" }
	if !out.Result.Success || out.NotCommitted != "" || out.VerifyFailure != "" || s.Worktree == nil || !s.Opts.WorktreeMode ||
		!on(guard.RuleSecrets) && !on(guard.RuleDebug) && (!on(guard.RuleProtected) || len(g.ProtectedPaths) == 0) {
		return
	}
	ctx := context.Background()
	id := d.Req.TaskID
	if out.NotCommitted = s.commitWork(ctx, id, d.Cwd); out.NotCommitted != "" {
		return
	}
	diff, err := s.Worktree.Diff(ctx, id)
	if err != nil {
		// The commits are what a push publishes, and are read all the same.
		s.logger().Warn("reading the task's net diff failed; the pre-PR guard checks only its commits, for secrets",
			"task", id, "err", err)
		diff = ""
	}
	found, err := s.scanWork(ctx, d.Cwd, diff)
	if err != nil {
		// A push would publish commits nobody read.
		s.logger().Error("reading the task's commits failed; its work is not pushed", "task", id, "err", err)
		out.GuardBlock = "the pre-PR guard could not read the task's commits, so nothing was pushed: " + err.Error()
		return
	}
	blocked, warned := guard.Sort(found, g.Mode)
	out.GuardWarnings = append(out.GuardWarnings, warned...)
	if len(out.GuardWarnings) > 0 {
		s.logger().Warn("the pre-PR guard found debug leftovers or secrets it only warns about",
			"task", id, "findings", strings.Join(out.GuardWarnings, "; "))
	}
	if len(blocked) > 0 {
		out.GuardBlock = "the pre-PR guard kept this work from being pushed (guard.* in config.yaml): " +
			strings.Join(blocked, "; ") + "; the work is committed in the task's local branch, and deleting it in a new commit is not enough: " +
			"rewrite the commit that holds it before unblocking the task"
	}
}

// scanWork scans diff, a task's net work, and, where a push would publish
// them, each commit of dir's branch that no remote has yet.
func (s *Scheduler) scanWork(ctx context.Context, dir, diff string) ([]guard.Finding, error) {
	var revs []string
	if !s.Opts.LocalMerge && fileExists(filepath.Join(dir, ".git")) {
		// --ignore-missing: a base branch that is only on the remote is no ref
		// here, and --remotes already leaves its commits out.
		revs = []string{"HEAD", "--ignore-missing", "--not", s.baseBranch(), "--remotes"}
	}
	return project.ScanWithHistory(ctx, dir, diff, s.Opts.Cfg.Guard, revs...)
}

// workToSetAside reports whether the work a failed attempt committed holds
// what the guard blocks: the next agent must not start from it, nor a push
// publish it.
func (s *Scheduler) workToSetAside(ctx context.Context, taskID, dir string) bool {
	g := s.Opts.Cfg.Guard
	if g.Mode(guard.RuleSecrets) != "block" && (g.Mode(guard.RuleProtected) != "block" || len(g.ProtectedPaths) == 0) {
		return false
	}
	diff, err := s.Worktree.Diff(ctx, taskID)
	var found []guard.Finding
	if err == nil {
		found, err = s.scanWork(ctx, dir, diff)
	}
	if err != nil {
		s.logger().Warn("reading the failed attempt's work failed; it is set aside", "task", taskID, "err", err)
		return true
	}
	blocked, _ := guard.Sort(found, g.Mode)
	return len(blocked) > 0
}

// asideWorktree is a worktree manager that can take a task's branch back to
// what was pushed, keeping what it held.
type asideWorktree interface {
	SetAside(ctx context.Context, taskID string) error
}

// setWorkAside removes the task's worktree and keeps its work off the branch,
// which the next attempt may go on over.
func (s *Scheduler) setWorkAside(ctx context.Context, taskID string) {
	w, ok := s.Worktree.(asideWorktree)
	if !ok {
		s.removeWorktree(ctx, taskID)
		return
	}
	if err := w.SetAside(ctx, taskID); err != nil {
		s.logger().Error("setting the failed attempt's work aside failed; the guard still keeps it from being pushed",
			"task", taskID, "err", err)
	}
}

// setAsideNote is what a reason says of work set aside. It never quotes it.
const setAsideNote = "its work was set aside: the guard found a secret or a protected file in it"

func withSetAside(reason string) string {
	tail := "; " + setAsideNote
	if r := []rune(reason); len(r)+len(tail) > reasonLimit {
		reason = string(r[:reasonLimit-len(tail)])
	}
	return reason + tail
}

// guardSection names, for the PR body, what the guard warned about.
func guardSection(warnings []string) string {
	if len(warnings) == 0 {
		return ""
	}
	return "\n\n**The pre-PR guard warns** (debug leftovers or secrets; guard.* in config.yaml):\n- " +
		strings.Join(warnings, "\n- ")
}
