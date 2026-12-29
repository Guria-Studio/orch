package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/verify"
)

// A curation whose lessons no longer parse, or outgrow what a prompt
// carries, is sent back even when it touched only .orch/knowledge/ (#452).
func TestCurateScopeSendsBackBrokenAndOverCapLessons(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=o@example.com", "-c", "user.name=o", "-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed git arguments in a test
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, ".orch", "knowledge", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "--initial-branch=main")
	write("ok.md", "---\nid: ok\ntitle: fine\nsource: operator\ncreated: \"2026-10-01\"\n---\nshort\n")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "orch/knowledge-curate-x")

	scope := curateScope{base: "main"}
	verify := func() string {
		git("add", "-A")
		git("commit", "-q", "--allow-empty", "-m", "work")
		return scope.Verify(context.Background(), engine.VerifyRequest{Dir: dir}).Failure
	}
	write("ok.md", "---\nid: ok\ntitle: still fine\nsource: operator\ncreated: \"2026-10-01\"\n---\nshorter\n")
	if got := verify(); got != "" {
		t.Fatalf("a lessons-only change within the cap was sent back: %s", got)
	}

	write("long.md", "---\nid: long\ntitle: long\nsource: operator\ncreated: \"2026-10-01\"\n---\n"+strings.Repeat("a line\n", 16))
	if got := verify(); !strings.Contains(got, ".orch/knowledge/long.md is over the cap (16 lines") {
		t.Errorf("an over-cap lesson passed: %q", got)
	}

	write("long.md", "no front matter\n")
	if got := verify(); !strings.Contains(got, "A lesson no longer parses") {
		t.Errorf("a broken lesson passed: %q", got)
	}
}

// Under dispatch.sandbox the curation's diff does not run git in a submodule.
func TestCurateScopeStaysOutOfSubmodules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	sub := filepath.Join(dir, "sub")
	git := func(at string, args ...string) {
		t.Helper()
		args = append([]string{"-C", at, "-c", "user.email=t@t.test", "-c", "user.name=t", "-c", "advice.addEmbeddedRepo=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(dir, "init", "-q", "--initial-branch=main")
	put(filepath.Join(sub, "a"), "a\n")
	git(sub, "init", "-q")
	git(sub, "add", "a")
	git(sub, "commit", "-q", "-m", "a")
	put(filepath.Join(dir, ".gitmodules"), "[submodule \"s\"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n")
	git(dir, "add", "-A")
	git(dir, "commit", "-q", "-m", "base")
	git(sub, "config", "filter.x.clean", "touch "+ran+"; cat")
	put(filepath.Join(sub, ".git", "info", "attributes"), "* filter=x\n")

	for _, sandboxed := range []bool{true, false} {
		_ = os.Remove(ran)
		put(filepath.Join(sub, "a"), "a\n")
		scope := curateScope{base: "main", flags: verify.Verifier{Sandboxed: sandboxed}.OutsideSubmodules()}
		scope.Verify(context.Background(), engine.VerifyRequest{Dir: dir})
		if _, err := os.Stat(ran); (err == nil) == sandboxed {
			t.Errorf("sandboxed=%v: the filter ran = %v", sandboxed, err == nil)
		}
	}
}
