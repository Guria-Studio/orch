package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/hooks"
	"github.com/Guria-Studio/orch/internal/project"
)

// runHooks are the person's hooks for one `orch run` (F30), from their own
// hooks file and never from the project.
type runHooks struct {
	runner *hooks.Runner
	base   hooks.Payload
}

// loadRunHooks reads the hooks file and says on w how many of its hooks are
// approved for the project at root. nil when there are none.
func loadRunHooks(w io.Writer, root string) *runHooks {
	path, err := hooks.Path()
	if err != nil {
		return nil
	}
	list, warnings := hooks.Load(path)
	for _, warning := range warnings {
		_, _ = fmt.Fprintln(w, "warning: "+warning)
	}
	if len(list) == 0 {
		return nil
	}
	approved := func(string) bool { return false }
	file, err := approvals.Path()
	if err != nil {
		_, _ = fmt.Fprintln(w, "warning: no hook runs: "+err.Error())
	} else {
		reader := approvals.NewReader(file, root, func(why string) { _, _ = fmt.Fprintln(w, "warning: "+why) })
		approved = reader.Hook
	}
	yes := 0
	for _, h := range list {
		if hash, err := h.Hash(); err == nil && approved(hash) {
			yes++
		}
	}
	_, _ = fmt.Fprintf(w, "hooks: %d approved, %d waiting\n", yes, len(list)-yes)
	if yes < len(list) {
		_, _ = fmt.Fprintln(w, "warning: a hook that waits does not run; see it and approve it with orch approve hooks")
	}
	status, err := hooks.StatusPath()
	if err != nil {
		status = ""
	}
	return &runHooks{runner: hooks.NewRunner(list, approved, status, slog.Default())}
}

// wrap has run announce to the hooks as well.
func (h *runHooks) wrap(run *engine.ProjectRun, p *project.Project) {
	h.base = hooks.Payload{Project: p.Paths.ID, ProjectRoot: p.Paths.Root, RunID: run.RunID}
	run.Wrap = func(n engine.Notifier) engine.Notifier {
		return hooks.Wrap(n, h.runner.Fire, h.base, func(ctx context.Context, taskID string) bool {
			task, err := p.Backend.Task(context.WithoutCancel(ctx), taskID)
			if err != nil {
				return false
			}
			_, asked := project.OpenQuestion(task.Status, task.Comments)
			return asked
		})
	}
}

// ended fires run_ended with how the run returned.
func (h *runHooks) ended(code int, err error) {
	p := h.base
	switch {
	case code == engine.ExitInterrupted:
		p.Status = "interrupted"
	case err != nil || code != 0:
		p.Status = "failed"
	default:
		p.Status = "completed"
	}
	h.runner.Fire(hooks.RunEnded, p)
}
