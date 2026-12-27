package engine

import (
	"context"
	"fmt"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
)

// A held task waits for something only the person can do: it is not failed, it
// spends no attempt, the others go on, and it goes once that is done. Two
// things hold one: an ACP agent nobody approved (acpgate.go), and a claude
// settings file orch cannot read. Both are looked for in the project's folder
// and in the worktree the task works in.

// holdReason is why task is held on route, "" when it is not.
func (s *Scheduler) holdReason(ctx context.Context, task model.Task, route model.RouteEntry) string {
	if why := s.holdIn(ctx, route, s.Opts.Cwd); why != "" {
		return why
	}
	if dir, ok := s.retryWorktree[task.ID]; ok && s.Opts.WorktreeMode {
		if why := s.holdIn(ctx, route, dir); why != "" {
			return why + " (in the task's worktree)"
		}
	}
	return s.worktreeHeld[task.ID]
}

// holdIn is what would hold a task whose agent works in dir: what that agent,
// or the ACP bridge that starts it, would find there.
func (s *Scheduler) holdIn(ctx context.Context, route model.RouteEntry, dir string) string {
	if a, ok := s.acpAgent(ctx, route, dir); ok && a.Held() {
		return a.Why()
	}
	if route.Backend == model.BackendClaude {
		if why := unreadableSettings(dir); why != "" && acpgate.Required(s.Opts.Cwd) {
			return why
		}
	}
	return ""
}

// warnUnheld warns once of what, in dir, would hold a task where something is.
func (s *Scheduler) warnUnheld(ctx context.Context, route model.RouteEntry, dir string) {
	s.warnUnheldACP(ctx, route, dir)
	if route.Backend == model.BackendClaude {
		if why := unreadableSettings(dir); why != "" {
			s.warnOnce(why, "warning: "+why)
		}
	}
}

// unreadableSettings says which settings file of dir orch cannot read, and why.
func unreadableSettings(dir string) string {
	file, err := grants.Unreadable(dir)
	if err == nil {
		return ""
	}
	return fmt.Sprintf("orch cannot read %s (%s), so it cannot tell what claude takes from it: fix the file",
		approvals.Printable(file), approvals.Printable(err.Error()))
}

// holds is holdReason for a task about to start, said once; where nothing is
// held, what would be is warned about once.
func (s *Scheduler) holds(ctx context.Context, task model.Task, route model.RouteEntry) bool {
	why := s.holdReason(ctx, task, route)
	if why == "" {
		delete(s.waiting, task.ID)
		s.warnUnheld(ctx, route, s.Opts.Cwd)
		return false
	}
	s.hold(task.ID, why)
	return true
}

func (s *Scheduler) hold(id, why string) {
	if s.waiting[id] == why {
		return
	}
	if s.waiting == nil {
		s.waiting = map[string]string{}
	}
	s.waiting[id] = why
	s.say(id + " waits: " + why)
}

// worktreeHolds is holds for a worktree just made, which could not be looked
// at before it was there. A worktree that is not kept is remembered for the
// rest of the run.
func (s *Scheduler) worktreeHolds(ctx context.Context, id string, route model.RouteEntry, workdir string, kept bool) bool {
	why := s.holdIn(ctx, route, workdir)
	if why == "" {
		s.warnUnheld(ctx, route, workdir)
		return false
	}
	if !kept {
		why += " (in the task's worktree, made from its base branch: fix it there, then run again)"
		if s.worktreeHeld == nil {
			s.worktreeHeld = map[string]string{}
		}
		s.worktreeHeld[id] = why
	}
	s.hold(id, why)
	return true
}

func (s *Scheduler) warnOnce(key, line string) {
	if s.warned[key] {
		return
	}
	if s.warned == nil {
		s.warned = map[string]bool{}
	}
	s.warned[key] = true
	s.say(line)
}

// say puts a line where the run's person reads, else in the log.
func (s *Scheduler) say(line string) {
	if s.Notices == nil {
		s.logger().Warn(line)
		return
	}
	_, _ = fmt.Fprintln(s.Notices, line)
}
