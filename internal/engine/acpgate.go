package engine

import (
	"context"
	"fmt"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/model"
)

// acpAgent is the agent of an acp route as the person's approvals see it now,
// the config read again: the bridge reads it again too. False for any other
// route.
func (s *Scheduler) acpAgent(ctx context.Context, route model.RouteEntry) (acpgate.Agent, bool) {
	if route.Backend != model.BackendACP {
		return acpgate.Agent{}, false
	}
	id, _ := acp.SplitSpec(route.CLIModel)
	a, err := acpgate.Inspect(ctx, s.Opts.Cwd, s.Opts.Cwd, s.Opts.ConfigPath, id)
	if err != nil {
		a = acpgate.Agent{Agent: id, Required: acpgate.Required(s.Opts.Cwd), Problem: err.Error()}
	}
	return a, true
}

// acpHolds reports whether task waits for the person to approve the ACP agent
// of route (internal/acpgate): it costs no attempt, and goes once approved.
// Where nothing is held, an unapproved agent is warned about once.
func (s *Scheduler) acpHolds(ctx context.Context, task model.Task, route model.RouteEntry) bool {
	a, ok := s.acpAgent(ctx, route)
	if !ok || !a.Held() {
		delete(s.acpWaiting, task.ID)
		if ok && !a.Approved && a.Problem == "" && !s.acpWarned[a.Agent] {
			if s.acpWarned == nil {
				s.acpWarned = map[string]bool{}
			}
			s.acpWarned[a.Agent] = true
			s.acpSay(fmt.Sprintf("warning: ACP agent %s is not approved, and orch allows everything it asks for. `%s` shows what runs.",
				a.Agent, a.ApproveCommand))
		}
		return false
	}
	why := a.Why()
	if s.acpWaiting[task.ID] == why {
		return true
	}
	if s.acpWaiting == nil {
		s.acpWaiting = map[string]string{}
	}
	s.acpWaiting[task.ID] = why
	s.acpSay(task.ID + " waits: " + why)
	return true
}

// acpSay puts a line where the run's person reads, else in the log.
func (s *Scheduler) acpSay(line string) {
	if s.Notices == nil {
		s.logger().Warn(line)
		return
	}
	_, _ = fmt.Fprintln(s.Notices, line)
}
