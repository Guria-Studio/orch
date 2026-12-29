package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Under the sandbox the reader of a task's files starts no transport for an
// object its repository lacks.
func TestSandboxedGitReadStartsNothing(t *testing.T) {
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
		{"config", "protocol.ssh.allow", "always"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	Sandbox(true)
	t.Cleanup(func() { Sandbox(false) })
	_, _ = gitRead(dir, "cat-file", "blob", strings.Repeat("1", 40))
	if _, err := os.Stat(mark); err == nil {
		t.Error("the transport ran")
	}
}
