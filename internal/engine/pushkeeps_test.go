package engine

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// A task sent back starts from the base: what its push replaces is kept, and
// the person is told where.
func TestAReplacedBranchIsReported(t *testing.T) {
	f := newCrashFixture(t, nil)
	f.nextRun(t, nil)
	ctx := context.Background()
	if err := f.db.Transition(ctx, "C-1", model.StatusTodo, state.Note{Author: "operator", Body: "start over"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'other\\n' > other.txt\n")

	f.nextRun(t, nil)

	events := f.events(t, "branch_salvaged")
	if len(events) != 1 {
		t.Fatalf("branch_salvaged events = %v", events)
	}
	branch, _ := events[0].Extra["branch"].(string)
	// #nosec G204 -- a temp repo this test made.
	out, err := exec.Command("git", "-C", f.s.Opts.Cwd, "ls-tree", "--name-only", branch).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "feature.txt") {
		t.Errorf("%s holds %q, %v", branch, out, err)
	}
	row, err := f.db.Task(ctx, "C-1")
	if err != nil {
		t.Fatal(err)
	}
	told := false
	for _, c := range row.Comments {
		told = told || branch != "" && strings.Contains(string(c), branch)
	}
	if !told {
		t.Errorf("no note names %q: %s", branch, row.Comments)
	}
}
