package cli_test

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// However a person says todo, the next run starts the task clean; an agent's
// own move does not.
func TestOnlyAPersonsTodoIsAReset(t *testing.T) {
	const epoch = "2000-01-01T00:00:00Z"
	say := map[string][]string{
		"task-status": {"task-status", "F2.T2", "todo"},
		"task set":    {"task", "set", "--id", "F2.T2", "--status", "todo"},
		"reset":       {"reset", "--requeue", "--only", "F2.T2"},
		"app":         nil,
	}
	for name, args := range say {
		for _, inTask := range []string{"", "F2.T2"} {
			if args == nil && inTask != "" {
				continue // the app's request is a person's
			}
			t.Run(name+" in task "+inTask, func(t *testing.T) {
				t.Setenv("ORCH_TASK_ID", "")
				root, common := newTestProject(t)
				run := func(args ...string) {
					t.Helper()
					if out, err := runOrch(t, "", append(args, common...)...); err != nil {
						t.Fatalf("orch %v: %v\n%s", args, err, out)
					}
				}
				run("task-status", "F2.T2", "in-progress")
				t.Setenv("ORCH_TASK_ID", inTask)

				ctx := context.Background()
				paths, err := config.ResolvePaths(root, "parity-project", "")
				if err != nil {
					t.Fatal(err)
				}
				if args != nil {
					run(args...)
				}
				db, _, err := state.Open(ctx, paths.SQLitePath(config.Config{}))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close() })
				backend := state.NewSQLite(db, paths.ID, paths.Root)
				if args == nil {
					steer := project.Steer{Backend: backend, StateDir: t.TempDir(), Source: "dashboard"}
					if _, err := steer.Move(ctx, "F2.T2", model.StatusTodo, ""); err != nil {
						t.Fatal(err)
					}
				}
				rt, err := backend.Task(ctx, "F2.T2")
				if err != nil {
					t.Fatal(err)
				}
				if rt.Status != model.StatusTodo {
					t.Fatalf("status = %s", rt.Status)
				}
				if got, want := state.ResetSince(rt.Comments, epoch), inTask == ""; got != want {
					t.Errorf("reset = %v, want %v: %s", got, want, rt.Comments)
				}
			})
		}
	}
}
