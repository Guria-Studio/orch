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
// settings file orch cannot read.

// holdReason is why task is held on route, "" when it is not.
func (s *Scheduler) holdReason(ctx context.Context, task model.Task, route model.RouteEntry) string {
	if a, ok := s.acpAgent(ctx, route); ok && a.Held() {
		return a.Why()
	}
	if route.Backend != model.BackendClaude {
		return ""
	}
	dirs := []string{s.Opts.Cwd}
	if dir, ok := s.retryWorktree[task.ID]; ok && s.Opts.WorktreeMode {
		dirs = append(dirs, dir)
	}
	for _, dir := range dirs {
		if why := unreadableSettings(dir); why != "" && acpgate.Required(s.Opts.Cwd) {
			return why
		}
	}
	return s.worktreeHeld[task.ID]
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
		s.warnUnheldACP(ctx, route)
		if route.Backend == model.BackendClaude {
			if why := unreadableSettings(s.Opts.Cwd); why != "" {
				s.warnOnce(why, "warning: "+why)
			}
		}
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

// worktreeHolds is holds for a worktree just made, whose own settings could not
// be looked at before it was there. A worktree that is not kept is remembered
// for the rest of the run.
func (s *Scheduler) worktreeHolds(id string, route model.RouteEntry, workdir string, kept bool) bool {
	if route.Backend != model.BackendClaude {
		return false
	}
	why := unreadableSettings(workdir)
	if why == "" {
		return false
	}
	if !acpgate.Required(s.Opts.Cwd) {
		s.warnOnce(why, "warning: "+why)
		return false
	}
	if !kept {
		why += " in the branch its worktree starts from, then run again"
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
