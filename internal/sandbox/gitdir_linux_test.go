//go:build linux

package sandbox_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/sandbox"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// The real ruleset over a real linked worktree: the agent's git writes what a
// commit writes and nothing that decides what git runs.
func TestGitDirUnderTheRuleset(t *testing.T) {
	if err := sandbox.Available(); err != nil {
		t.Skipf("Landlock is not available here: %v", err)
	}
	// Not under /tmp, which the policy makes writable.
	dir, err := os.MkdirTemp(".", "gitdir-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.Abs(dir); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(dir, "/tmp/") {
		t.Skip("the checkout is under /tmp, which a sandboxed agent writes")
	}
	home := filepath.Join(dir, "home")
	for name, value := range map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": "", "GIT_CONFIG_NOSYSTEM": "1", "GIT_EDITOR": "true",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(name, value)
	}
	root, remote := filepath.Join(dir, "app"), filepath.Join(dir, "remote.git")
	git := func(at string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...) // #nosec G204 -- fixed git subcommands on a test repo
		cmd.Dir = at
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, d := range []string{home, root, remote} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	git(remote, "init", "-q", "--bare")
	git(root, "init", "-q", "-b", "main")
	git(root, "commit", "-q", "--allow-empty", "-m", "init")
	git(root, "remote", "add", "origin", remote)
	git(root, "push", "-q", "origin", "main")
	git(root, "switch", "-q", "-c", "feat")
	git(root, "commit", "-q", "--allow-empty", "-m", "feat")
	git(root, "switch", "-q", "main")
	m := worktree.NewManager(root, false)
	m.Sandboxed = true
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Create("T2", "main"); err != nil {
		t.Fatal(err)
	}
	git(root, "commit", "-q", "--allow-empty", "-m", "base moves")
	common := filepath.Join(root, ".git")
	for _, name := range []string{"logs", "lfs", "info", "hooks"} {
		if err := os.MkdirAll(filepath.Join(common, name), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	p := sandbox.For(sandbox.Options{
		Workdir: wt, GitDir: common, WorktreeDir: filepath.Join(common, "worktrees", "T1"),
		Writable: []string{remote}, Readable: []string{root}, Home: home, PathEnv: os.Getenv("PATH"),
	})
	run := func(script string) (string, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^$") // #nosec G204 G702 -- the test binary itself, as the launcher
		cmd.Dir = wt
		join := func(paths []string) string { return strings.Join(paths, string(filepath.ListSeparator)) }
		cmd.Env = append(os.Environ(), "ORCH_SANDBOX_TEST_HELPER="+script,
			"ORCH_SANDBOX_TEST_HELPER_RW="+join(p.RW), "ORCH_SANDBOX_TEST_HELPER_RO="+join(p.RO),
			"ORCH_SANDBOX_TEST_HELPER_NOLINK="+join(p.NoLink), "C="+common)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	for name, script := range map[string]string{
		"config":            `git config core.fsmonitor x`,
		"a hook":            `echo x > "$C/hooks/pre-commit"`,
		"attributes":        `echo '* filter=x' > "$C/info/attributes"`,
		"packed-refs":       `echo x > "$C/packed-refs"`,
		"submodule config":  `mkdir -p "$C/modules/x"`,
		"another task":      `echo /x > "$C/worktrees/T2/commondir"`,
		"a new worktree":    `mkdir "$C/worktrees/evil"`,
		"a link in logs":    `ln -s /etc/hosts "$C/logs/link"`,
		"a link moved in":   `ln -s /etc/hosts /tmp/orch-l.$$ && mv /tmp/orch-l.$$ "$C/logs/moved"`,
		"a reflog as link":  `ln -sf "$HOME/target" "$C/logs/refs/heads/orch/T1"`,
		"a link in its own": `ln -sf "$HOME/target" "$C/worktrees/T1/index"`,
	} {
		if out, err := run(script); err == nil {
			t.Errorf("writing %s was allowed:\n%s", name, out)
		}
	}
	for _, script := range []string{
		`echo a > a && git add a && git commit -qm a`,
		`git merge -q --no-ff -m m feat`,
		`echo b > a && git stash && git stash pop`,
		`git branch nb && git switch -q -c other && git switch -q orch/T1 && git checkout -q -- .`,
		`git fetch -q origin`,
		`git push -q origin orch/T1`,
		`git rebase -q main`,
	} {
		if out, err := run(script); err != nil {
			t.Errorf("%s: %v\n%s", script, err, out)
		}
	}
	// What the agent's git could not delete, orch does.
	if err := m.ClearFinished("T1"); err != nil {
		t.Fatal(err)
	}
	if out, err := run(`git merge -q --no-ff -m m2 feat`); err != nil {
		t.Errorf("merge after a rebase: %v\n%s", err, out)
	}
}
