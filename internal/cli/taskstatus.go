package cli

import (
	"cmp"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// newTaskStatusCmd ports `orch task-status` (orchestrator/orch.py's
// _run_task_status_subcommand) — the single-writer helper
// scripts/task-{start,finish,block,reset}.sh shell into. Exit codes match
// Python exactly: 0 success, 1 config/layout error, 2 unknown task id, 3
// illegal transition.
func newTaskStatusCmd(flags *projectFlags) *cobra.Command {
	var author, note string
	cmd := &cobra.Command{
		Use:   "task-status TASK_ID STATUS",
		Short: "Single-writer helper — updates task status via the active backend",
		// Plumbing (#547): the task scripts call it; `orch task set` is the
		// operator's way. Hidden from --help, never removed.
		Hidden: true,
		Args:   cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskID, rawStatus := args[0], args[1]
			ctx := cmd.Context()

			// argparse's `choices=[...]` rejects an unrecognized status
			// before the handler runs, at its own usage-error exit (2) —
			// there's no cobra equivalent for a positional arg, so this
			// is checked here instead, at the same exit code.
			status, err := model.ParseStatus(rawStatus)
			if err != nil {
				return withExitCode(2, err)
			}

			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			p, err := project.OpenWith(ctx, paths, cfg)
			if err != nil {
				return err
			}
			defer func() { _ = p.Close() }()

			// A task-status call against a project that was never
			// `orch status`'d yet still has to find its row — bootstrap is
			// idempotent (INSERT OR IGNORE), so the only way this fails is
			// a real database problem, which is exactly what the caller
			// needs to see rather than a confusing "task not found" from
			// the SetStatus call right below.
			if err := p.Backend.Bootstrap(ctx, loadDAG(paths)); err != nil {
				return fmt.Errorf("bootstrap: %w", err)
			}

			err = p.SetStatus(ctx, taskID, status, project.Note{Author: statusAuthor(author, status), Body: note})
			switch {
			case err == nil:
				return nil
			case errors.Is(err, project.ErrTaskNotFound):
				return withExitCode(2, fmt.Errorf("unknown task id: %q", taskID))
			case errors.Is(err, project.ErrIllegalTransition):
				return withExitCode(3, fmt.Errorf("illegal transition: %w", err))
			default:
				return err
			}
		},
	}
	cmd.Flags().StringVar(&author, "author", "", "Comment author (default: orch; to todo, operator, or agent inside a task)")
	cmd.Flags().StringVar(&note, "note", "", "Free-form comment appended to the task")
	return cmd
}

// statusAuthor is task-status's note author. Every status but todo keeps
// "orch" by default, which is not quoted to dependent tasks
// (prompt.AgentComment); todo says who asked (noteAuthor).
func statusAuthor(flag string, to model.Status) string {
	if to == model.StatusTodo {
		return noteAuthor(flag, project.OperatorAuthor)
	}
	return cmp.Or(flag, prompt.EngineAuthor)
}
