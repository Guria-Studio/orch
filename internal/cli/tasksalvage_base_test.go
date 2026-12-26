package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
)

// A ref moved onto the salvaged work hides nothing from `task salvage`: the
// commit recorded at the dispatch is what it is listed and guarded against.
func TestSalvageComparesWithTheRecordedBase(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=a", "-c", "user.email=a@b"}, args...)...) // #nosec G204 -- this test's own git commands
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	put := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("tasks.json", `{"tasks":[{"id":"T-1","phase":1,"title":"t","model":"claude/haiku","status":"todo"}]}`)
	put("scripts/task-start.sh", "#!/bin/sh\n")
	put(".orchestrator/config.yaml", "dispatch:\n  worktree_mode: true\n  base_branch: main\n")
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "initial")
	base := git("rev-parse", "HEAD")
	git("checkout", "-q", "-b", "orch/T-1")
	put("k.txt", "AKIA"+"INVENTEDKEY00000\n")
	git("add", "k.txt")
	git("commit", "-q", "-m", "work")
	git("checkout", "-q", "main")
	git("merge", "-q", "--ff-only", "orch/T-1") // main moved onto the work

	paths, err := resolveAndValidate(&projectFlags{root: root})
	if err != nil {
		t.Fatal(err)
	}
	p, err := project.Open(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Backend.Bootstrap(ctx, []model.Task{{ID: "T-1", Phase: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := p.RecordEvent(ctx, "T-1", "dispatch", map[string]any{"base_commit": base}); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = runOrch(t, "", "task", "salvage", "--id", "T-1", "--accept", "orch/T-1", "--project-root", root)
	if err == nil || !strings.Contains(err.Error(), "k.txt") {
		t.Fatalf("salvage --accept = %v, want the guard naming k.txt", err)
	}
}
