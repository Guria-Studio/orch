package engine

import (
	"context"
	"fmt"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/model"
)

// acpAgent is the agent of an acp route that would run in dir, as the person's
// approvals see it now,
// the config read again: the bridge reads it again too. False for any other
// route.
func (s *Scheduler) acpAgent(ctx context.Context, route model.RouteEntry, dir string) (acpgate.Agent, bool) {
	if route.Backend != model.BackendACP {
		return acpgate.Agent{}, false
	}
	id, _ := acp.SplitSpec(route.CLIModel)
	a, err := acpgate.Inspect(ctx, s.Opts.Cwd, dir, s.Opts.ConfigPath, id)
	if err != nil {
		a = acpgate.Broken(s.Opts.Cwd, id, err)
	}
	return a, true
}

// acpHandOver is what the bridge of an agent that is not held in dir is handed:
// the pin, for where it cannot read the records (dispatch.sandbox), and for a
// package runner the folder to start in, made here, outside the sandbox.
func (s *Scheduler) acpHandOver(ctx context.Context, route model.RouteEntry, dir string) (string, *acp.RunnerDir, error) {
	a, ok := s.acpAgent(ctx, route, dir)
	if !ok || a.Held() {
		return "", nil, nil
	}
	if !a.Runner {
		return a.Pin, nil, nil
	}
	runner, err := acp.NewRunnerDir()
	if err != nil {
		return "", nil, fmt.Errorf("a folder to start the package runner in: %w", err)
	}
	return a.Pin, runner, nil
}

// warnUnheldACP warns once about an agent nobody approved, where nothing is
// held for it.
func (s *Scheduler) warnUnheldACP(ctx context.Context, route model.RouteEntry, dir string) {
	if a, ok := s.acpAgent(ctx, route, dir); ok && !a.Held() && !a.Approved && a.Problem == "" {
		s.warnOnce("acp:"+a.Agent, fmt.Sprintf("warning: ACP agent %s is not approved, and orch allows everything it asks for. `%s` shows what runs.",
			a.Agent, a.ApproveCommand))
	}
}
