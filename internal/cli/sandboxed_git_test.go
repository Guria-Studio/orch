package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/guard"
)

// Loading a project with the sandbox on makes every git of the command, and
// of its children, read objects as stored and forbids the read-only ones any
// transport; with it off nothing is set.
func TestLoadingASandboxedProjectSetsHowGitReads(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	_ = os.Unsetenv("GIT_NO_REPLACE_OBJECTS")
	guard.Sandbox(false) // another test of this package may have left it on
	t.Cleanup(func() { guard.Sandbox(false) })
	root := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("tasks.json", "{}\n")
	put("scripts/task-start.sh", "")
	sh := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output() // #nosec G204 -- a temp repo
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	sh("init", "-q")
	put("a", "stored\n")
	put("b", "swapped\n")
	stored, swapped := sh("hash-object", "-w", "a"), sh("hash-object", "-w", "b")
	sh("replace", stored, swapped)
	read := func() string {
		t.Helper()
		if _, _, err := loadProjectConfig(&projectFlags{root: root}); err != nil {
			t.Fatal(err)
		}
		out, err := gitOut(context.Background(), root, "cat-file", "-p", stored)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	put(".orchestrator/config.yaml", "dispatch:\n  sandbox: false\n")
	if got := read(); got != "swapped" || guard.ReadOnly(nil) != nil {
		t.Errorf("sandbox off: %q, read-only env set: %v", got, guard.ReadOnly(nil) != nil)
	}
	put(".orchestrator/config.yaml", "dispatch:\n  sandbox: true\n")
	if got := read(); got != "stored" || guard.ReadOnly(nil) == nil {
		t.Errorf("sandbox on: %q, read-only env set: %v", got, guard.ReadOnly(nil) != nil)
	}
}
