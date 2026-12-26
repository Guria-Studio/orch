package ci

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The cut list is read from the diff's headers, so the person's git settings
// must not change them.
func TestDiffPinsItsHeaders(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		// #nosec G204 -- this test's own fixed git subcommands.
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-qm", "c")
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	commit("one\n")
	git("checkout", "-q", "-b", "work")
	commit("two\n")
	git("config", "diff.noprefix", "true")
	diff, err := Diff(context.Background(), dir, "main")
	if err != nil || !strings.HasPrefix(diff, "diff --git a/a.go b/a.go\n") {
		t.Errorf("Diff = %q, %v", diff, err)
	}

	// The graft variable that keeps history as stored adds no hint to errors.
	git("checkout", "-q", "--orphan", "alone")
	commit("three\n")
	_, err = Diff(context.Background(), dir, "main")
	if err == nil || strings.Contains(err.Error(), "graft") {
		t.Errorf("error = %v", err)
	}
}
