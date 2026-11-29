package cli_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

// `orch task answer` answers the question an agent asked with orch_ask, by
// number or in the operator's own words, and refuses a task with none.
func TestTaskAnswer(t *testing.T) {
	root, common := newTestProject(t)
	run := func(args ...string) int { return cli.Run("test", append(args, common...)) }
	if rc := run("task", "answer", "--id", "F2.T2", "anything"); rc == 0 {
		t.Fatal("answered a task with no question")
	}

	ctx := context.Background()
	paths, err := config.ResolvePaths(root, "parity-project", "")
	if err != nil {
		t.Fatal(err)
	}
	db, _, err := state.Open(ctx, paths.SQLitePath(config.Config{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	backend := state.NewSQLite(db, "parity-project", root)
	if err := project.Ask(ctx, backend, "F2.T2", "Which port?", []string{"8000", "8080"}, "claude/sonnet"); err != nil {
		t.Fatal(err)
	}

	var rc int
	out := captureStdout(t, func() { rc = run("task", "answer", "--id", "F2.T2") })
	if rc != 0 || !strings.Contains(out, "F2.T2 asks: Which port?") || !strings.Contains(out, "2. 8080") {
		t.Fatalf("task answer with no answer: rc=%d\n%s", rc, out)
	}
	if rc := run("task", "answer", "--id", "F2.T2", "--option", "3"); rc == 0 {
		t.Fatal("answered with an option the question does not have")
	}
	if rc := run("task", "answer", "--id", "F2.T2", "--option", "2"); rc != 0 {
		t.Fatalf("task answer --option 2: rc = %d", rc)
	}
	got, err := backend.Task(ctx, "F2.T2")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.StatusTodo {
		t.Errorf("status %s, want todo", got.Status)
	}
	if notes := prompt.OperatorNotes(got.Comments); len(notes) != 1 || !strings.Contains(notes[0], "Which port?") || !strings.Contains(notes[0], "8080") {
		t.Errorf("operator notes %q, want the question and option 2", notes)
	}
}
