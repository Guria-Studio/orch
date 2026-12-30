package dashboard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/guard"
)

// Under the sandbox runGit and the integration page starts no transport for an object the repository lacks.
func TestSandboxedMissingObjectStartsNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	dir, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "core.repositoryformatversion", "1"},
		{"config", "extensions.partialClone", "origin"},
		{"config", "remote.origin.url", "ssh://nobody.invalid/x"},
		{"config", "remote.origin.promisor", "true"},
		{"config", "core.sshCommand", "touch " + mark + "; false"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	guard.Sandbox(true)
	t.Cleanup(func() { guard.Sandbox(false) })
	missing := strings.Repeat("1", 40)
	_, _ = runGit(context.Background(), dir, "cat-file", "blob", missing)
	s := &Server{paths: config.Paths{Root: dir}}
	_, _ = s.integration(context.Background(), config.Config{})
	if _, err := os.Stat(mark); err == nil {
		t.Error("the transport ran")
	}
}
