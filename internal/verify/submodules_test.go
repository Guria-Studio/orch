package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/contract"
)

// With dispatch.sandbox a submodule's settings are the agent's: the diffs
// against the work tree do not run git there, whatever .gitmodules says.
func TestSandboxedDiffsStayOutOfSubmodules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, sandboxed := range []bool{true, false} {
		dir, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
		git := func(at string, args ...string) {
			t.Helper()
			args = append([]string{"-C", at, "-c", "user.email=t@t.test", "-c", "user.name=t", "-c", "advice.addEmbeddedRepo=false"}, args...)
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		sub := filepath.Join(dir, "sub")
		put := func(path, body string) {
			t.Helper()
			path = filepath.Join(dir, path)
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git(dir, "init", "-q", "-b", "main")
		put("a", "a\n")
		git(dir, "add", "-A")
		git(dir, "commit", "-q", "-m", "base")
		git(dir, "checkout", "-q", "-b", "task")
		put("sub/a", "a\n")
		git(sub, "init", "-q")
		git(sub, "add", "a")
		git(sub, "commit", "-q", "-m", "a")
		put(".gitmodules", "[submodule \"s\"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n")
		git(dir, "add", "-A")
		git(dir, "commit", "-q", "-m", "link")
		git(sub, "config", "filter.x.clean", "touch "+ran+"; cat")
		put("sub/.git/info/attributes", "* filter=x\n")
		put("sub/a", "a\n")

		v := Verifier{Base: "main", Sandboxed: sandboxed}
		ctx := context.Background()
		for name, call := range map[string]func(){
			"the reviewed diff": func() { _, _ = v.diff(ctx, dir) },
			"a diff from a tree": func() {
				own := v
				own.own.from = "main^{tree}"
				_, _ = own.diff(ctx, dir)
				_, _ = own.screened(ctx, dir, "")
			},
			"changedFiles": func() { v.changedFiles(ctx, "T1", dir, "") },
			"describe":     func() { v.describe(ctx, "T1", dir) },
			"outsideScope": func() {
				v.outsideScope(ctx, contract.VerifyRequest{TaskID: "T1", Dir: dir, ScopeFiles: []string{"a"}, StartCommit: "main"})
			},
		} {
			_ = os.Remove(ran)
			put("sub/a", "a\n")
			call()
			// With the sandbox off git looks into the submodule, as before.
			if _, err := os.Stat(ran); (err == nil) == sandboxed {
				t.Errorf("sandboxed=%v, %s: the filter ran = %v", sandboxed, name, err == nil)
			}
		}
	}
}
