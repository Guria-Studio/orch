package engine

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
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
		// Only secrets are read from the commits, and only where there is a push.
		stops := func(rule string) bool { return g.Mode(rule) == "block" }
		if stops(guard.RuleSecrets) && s.Opts.LocalMerge || stops(guard.RuleDebug) ||
			stops(guard.RuleProtected) && len(g.ProtectedPaths) > 0 {
			s.logger().Error("reading the task's net diff failed; its work is not landed or pushed", "task", id, "err", err)
			out.GuardBlock = "the pre-PR guard could not read the task's changes, so nothing was landed or pushed: " + err.Error()
			return
		}
		// The commits are what a push publishes, and are read all the same.
		s.logger().Warn("reading the task's net diff failed; the pre-PR guard checks only its commits, for secrets",
			"task", id, "err", err)
		diff = ""
	}
	found, err := s.scanWork(ctx, id, d.Cwd, diff)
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

// secretWithheld is the ReviewUnavailable of work that is not sent to a
// reviewer for what the guard would block it for.
const secretWithheld = "the change looks like it holds a secret, so it was not sent for review"

// withholdSecrets keeps a change with a secret away from the reviewer, another
// provider (guard.secrets: block; warn and off are the person's call, and
// nothing is asked). It reads the work as the guard will, and every line of
// what the reviewer would be sent: a removed or a context line, the task's text
// and the spec's section too, which the guard does not block for. A change that
// cannot be read is not sent, as it is not pushed.
func (s *Scheduler) withholdSecrets(d Dispatch) func(context.Context, string, string) string {
	if s.Opts.Cfg.Guard.Mode(guard.RuleSecrets) != "block" {
		return nil
	}
	return func(ctx context.Context, sent, brief string) string {
		id := d.Req.TaskID
		own, err := s.Worktree.Diff(ctx, id)
		if err != nil {
			own = "" // as the guard does: the commits are still read
		}
		found, err := s.scanWork(ctx, id, d.Cwd, own)
		if err != nil {
			s.logger().Error("reading the task's commits failed; its work is not sent for review", "task", id, "err", err)
			return secretWithheld
		}
		secret := func(f guard.Finding) bool { return f.Rule == guard.RuleSecrets }
		if !guard.MaySend(sent, brief) || slices.ContainsFunc(found, secret) || slices.ContainsFunc(guard.Scan(sent), secret) {
			return secretWithheld
		}
		return ""
	}
}

// scanWork scans diff, a task's net work, and, where a push would publish
// them, each commit of dir's branch that is neither in the base nor on origin.
// Both are commits orch read itself, as the agent can make any ref.
func (s *Scheduler) scanWork(ctx context.Context, taskID, dir, diff string) ([]guard.Finding, error) {
	var revs []string
	if !s.Opts.LocalMerge && fileExists(filepath.Join(dir, ".git")) {
		// --ignore-missing: origin has branches this clone never fetched.
		revs = []string{"HEAD", "--ignore-missing", "--not"}
		if base := s.reviewBase(ctx, taskID); base != "" {
			revs = append(append(revs, base), s.Worktree.(baseKeeper).Published(taskID)...)
		} else {
			revs = append(revs, s.baseBranch(), "--remotes")
		}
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
		found, err = s.scanWork(ctx, taskID, dir, diff)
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
	SetAside(ctx context.Context, taskID string) (string, error)
}

// setWorkAside removes the task's worktree and keeps its work off the branch,
// which the next attempt may go on over.
func (s *Scheduler) setWorkAside(ctx context.Context, taskID string) {
	w, ok := s.Worktree.(asideWorktree)
	if !ok {
		s.removeWorktree(ctx, taskID)
		return
	}
	aside, err := w.SetAside(ctx, taskID)
	if err != nil {
		s.logger().Error("setting the failed attempt's work aside failed; the guard still keeps it from being pushed",
			"task", taskID, "err", err)
	}
	if aside == "" {
		return
	}
	if n, ok := s.Backend.(noteAdder); ok {
		note := state.Note{Author: "orch", Body: "the failed attempt's work was set aside, and is on the branch " + aside + " here"}
		if err := n.AddNote(ctx, taskID, note); err != nil {
			s.logger().Error("noting where the work was set aside failed", "task", taskID, "branch", aside, "err", err)
		}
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

// markedWorktree is a worktree manager that can name the files where a task's
// branch adds conflict markers against base.
type markedWorktree interface {
	Marked(ctx context.Context, taskID, base string) ([]string, error)
}

// unresolvedMarkers is why a task's branch must not be published: it adds the
// markers of an unresolved merge of its base, "" when it does not. An agent
// that commits the merge itself leaves nothing unmerged.
func (s *Scheduler) unresolvedMarkers(ctx context.Context, taskID string) string {
	wt, ok := s.Worktree.(markedWorktree)
	if !ok {
		return ""
	}
	files, err := wt.Marked(ctx, taskID, s.baseBranch())
	if err != nil {
		return "the task's work could not be checked for conflict markers, so it was not published: " + err.Error()
	}
	if len(files) == 0 {
		return ""
	}
	return "the task's work adds the conflict markers of an unresolved merge with " + s.baseBranch() +
		", so it was not published; resolve them in " + strings.Join(files, ", ") + " on the task's branch. " +
		"If they are meant to be there, look at the work and take it with `orch task salvage --id " + taskID +
		" --accept " + s.Worktree.BranchName(taskID) + "`"
}

// guardSection names, for the PR body, what the guard warned about.
func guardSection(warnings []string) string {
	if len(warnings) == 0 {
		return ""
	}
	return "\n\n**The pre-PR guard warns** (debug leftovers or secrets; guard.* in config.yaml):\n- " +
		strings.Join(warnings, "\n- ")
}
