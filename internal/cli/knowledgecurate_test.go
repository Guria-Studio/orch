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
		scope := curateScope{base: "main", sandbox: verify.Verifier{Sandboxed: sandboxed, Root: dir}}
		scope.Verify(context.Background(), engine.VerifyRequest{Dir: dir})
		if _, err := os.Stat(ran); (err == nil) == sandboxed {
			t.Errorf("sandboxed=%v: the filter ran = %v", sandboxed, err == nil)
		}
	}
}

// The curation's diff under the sandbox keeps to the git folder the worktree
// had when it was checked, and a wrong pointer is refused before it.
func TestSandboxedCurateScopeGitIsConfined(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	root, wt, other := filepath.Join(base, "p"), filepath.Join(base, "T1"), filepath.Join(base, "other")
	mark := filepath.Join(base, "ran")
	sh := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)
		if out, err := exec.Command(real, args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	sh("init", "-q", "-b", "main", root)
	put(filepath.Join(root, "f.txt"), "one\n", 0o600)
	sh("-C", root, "add", "f.txt")
	sh("-C", root, "commit", "-q", "-m", "base")
	sh("-C", root, "worktree", "add", "-q", wt, "-b", "task")
	put(filepath.Join(wt, "f.txt"), "the change\n", 0o600)
	sh("clone", "-q", root, other)
	sh("-C", other, "config", "filter.x.clean", "touch "+mark+"; cat")
	put(filepath.Join(other, ".git", "info", "attributes"), "* filter=x\n", 0o600)
	pointer := "gitdir: " + filepath.Join(other, ".git")

	// The pointer changes between the check and the diff.
	shim := t.TempDir()
	put(filepath.Join(shim, "git"), "#!/bin/sh\ncase \"$*\" in *diff*--name-only*) echo '"+pointer+"' > "+filepath.Join(wt, ".git")+";; esac\nexec "+real+" \"$@\"\n", 0o700)
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	scope := curateScope{base: "main", sandbox: verify.Verifier{Sandboxed: true, Root: root}}
	got := scope.Verify(context.Background(), engine.VerifyRequest{Dir: wt}).Failure
	if !strings.Contains(got, "outside .orch/knowledge/: f.txt.") {
		t.Errorf("the change was not listed: %q", got)
	}
	// Now the check itself finds the wrong pointer.
	if got := scope.Verify(context.Background(), engine.VerifyRequest{Dir: wt}).Failure; !strings.Contains(got, "orch ran no git") {
		t.Errorf("a wrong pointer: %q", got)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a program the worktree's settings name ran")
	}
}

// A curation of a sandboxed worktree runs no git in it before its pointers
// were checked.
func TestSandboxedCurateChecksBeforeAnyGit(t *testing.T) {
	root, wt := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"init", "-q", root}, {"init", "-q", wt}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte("#!/bin/sh\necho \"$*\" >> "+log+"\nexec "+real+" \"$@\"\n"), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	scope := curateScope{base: "main", sandbox: verify.Verifier{Sandboxed: true, Root: root}}
	got := scope.Verify(context.Background(), engine.VerifyRequest{Dir: wt}).Failure
	raw, err := os.ReadFile(log) // #nosec G304 -- the test's own log
	if !strings.Contains(got, "orch ran no git") || err != nil || strings.Contains(string(raw), "origin/main") {
		t.Errorf("%q, git ran:\n%s", got, raw)
	}
}
