package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/sandbox"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// runAsSandboxLauncher makes this test binary stand in for `orch
// sandbox-exec` when Spawn wraps a dispatch in it: the --rw and --ro pairs
// become the policy and sandbox.Exec applies it for real. It returns only
// when the binary was not started as the launcher.
func runAsSandboxLauncher() {
	if len(os.Args) < 2 || os.Args[1] != sandbox.Command {
		return
	}
	var p sandbox.Policy
	args := os.Args[2:]
	for len(args) >= 2 && args[0] != "--" {
		switch args[0] {
		case "--rw":
			p.RW = append(p.RW, args[1])
		case "--rw-nolink":
			p.NoLink = append(p.NoLink, args[1])
		default:
			p.RO = append(p.RO, args[1])
		}
		args = args[2:]
	}
	// Where there is no Landlock, a test of what orch does around the agent
	// runs it unconfined, leaving a child in its group if asked.
	if os.Getenv(unconfinedEnv) != "" {
		if file := os.Getenv(unconfinedEnv + "_CHILD"); file != "" {
			child := exec.Command("sleep", "60")
			if child.Start() == nil {
				_ = os.WriteFile(file, []byte(strconv.Itoa(child.Process.Pid)), 0o600) // #nosec G703 -- the test's own file
			}
		}
		bin, err := exec.LookPath(args[1])
		if err == nil {
			err = syscall.Exec(bin, args[1:], os.Environ()) // #nosec G204 G702 -- the test's own argv
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(126)
	}
	err := sandbox.Exec(p, args[1:])
	fmt.Fprintln(os.Stderr, err)
	os.Exit(126)
}

const unconfinedEnv = "ORCH_TEST_UNCONFINED"

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) // #nosec G204 -- fixed git subcommands on a test repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// covered reports whether path falls under one of paths.
func covered(paths []string, path string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		return path == p || strings.HasPrefix(path, p+string(filepath.Separator))
	})
}

// A worktree's policy writes the worktree and the parts of the git directory
// its commits land in, reads the project root, and opens the dispatched
// CLI's config only; sandbox_allow's ~/ is $HOME.
func TestSandboxPolicyCoversTheWorktreeAndItsGitDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// git answers with the resolved git dir, and macOS's temp dir is behind a
	// symlink. The policy may name either spelling (Landlock opens each path),
	// so the test starts from the resolved one.
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(t.TempDir(), "F1.T1")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "orch/F1.T1", wt)

	s := &Scheduler{Opts: SchedulerOptions{
		Cwd:      repo,
		StateDir: filepath.Join(repo, ".orchestrator", "state", "p"),
		Cfg:      config.Config{Dispatch: config.Dispatch{SandboxAllow: []string{"~/.orca"}}},
	}}
	prompt := filepath.Join(s.Opts.StateDir, "prompts", "run", "F1.T1.txt")
	gitDir := filepath.Join(repo, ".git", "worktrees", "F1.T1")
	p := s.sandboxPolicy(model.BackendClaude, wt, gitDir, prompt, "")

	for _, name := range []string{"objects", "refs", "logs", "lfs", "reftable", "worktrees/F1.T1"} {
		if path := filepath.Join(repo, ".git", name); !covered(p.NoLink, path) {
			t.Errorf("%s is not writable; NoLink = %v", path, p.NoLink)
		}
	}
	for _, name := range []string{"config", "config.worktree", "hooks/pre-commit", "info/attributes", "modules/lib/config", "packed-refs", "HEAD", "worktrees/other/commondir"} {
		if path := filepath.Join(repo, ".git", name); covered(p.RW, path) || covered(p.NoLink, path) || !covered(p.RO, path) {
			t.Errorf("%s is not read-only; RW = %v, NoLink = %v", path, p.RW, p.NoLink)
		}
	}
	for _, path := range []string{wt, s.Opts.StateDir, filepath.Join(home, ".orca"), filepath.Join(home, ".claude")} {
		if !covered(p.RW, path) {
			t.Errorf("%s is not writable; RW = %v", path, p.RW)
		}
	}
	for _, path := range []string{repo, filepath.Dir(prompt)} {
		if !covered(p.RO, path) {
			t.Errorf("%s is not readable; RO = %v", path, p.RO)
		}
	}
	if covered(p.RW, filepath.Join(home, ".codex")) || covered(p.RO, filepath.Join(home, ".codex")) {
		t.Errorf("a claude agent reaches ~/.codex; RW = %v", p.RW)
	}
	codex := s.sandboxPolicy(model.BackendCodex, wt, gitDir, prompt, "")
	if !covered(codex.RW, filepath.Join(home, ".codex")) || covered(codex.RW, filepath.Join(home, ".claude")) {
		t.Errorf("codex's policy has the wrong CLI config; RW = %v", codex.RW)
	}
}

// With a policy, Spawn runs orch's launcher with the provider's argv after
// "--", in its own process group, writing the same log: the launcher execs
// the CLI in place, so the pid and descriptors are the CLI's.
func TestSpawnWrapsTheCLIInTheSandboxLauncher(t *testing.T) {
	if err := sandbox.Available(); err != nil {
		t.Skipf("Landlock is not available here, so the launcher cannot run: %v", err)
	}
	fake := fakeDir(t, model.BackendClaude, "S-1", "confined output\n", 0, "")
	t.Setenv(FakeProviderEnv, fake)
	d := claudeDispatch(t, "S-1")
	policy := &sandbox.Policy{RW: []string{d.Cwd}, RO: []string{"/usr", "/bin", "/lib", "/lib64", "/etc", fake}}

	sp, err := Spawn(context.Background(), SpawnRequest{
		Provider: d.Provider, Req: d.Req, PromptPath: d.PromptPath, LogPath: d.LogPath, Cwd: d.Cwd,
		Sandbox: policy,
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	exit, _, _ := sp.Wait(10 * time.Second)

	self, _ := os.Executable()
	args := sp.cmd.Args
	dash := slices.Index(args, "--")
	if len(args) < 3 || args[0] != self || args[1] != sandbox.Command || dash < 0 || dash == len(args)-1 {
		t.Fatalf("argv = %q, want %s %s … -- <cli argv>", args, self, sandbox.Command)
	}
	if want := sandbox.Wrap(self, *policy, args[dash+1:]); !slices.Equal(args, want) {
		t.Errorf("argv = %q, want %q", args, want)
	}
	if sp.cmd.SysProcAttr == nil || !sp.cmd.SysProcAttr.Setpgid {
		t.Error("the launcher is not in its own process group")
	}
	if exit != 0 || !strings.Contains(ReadLog(d.LogPath), "confined output") {
		t.Errorf("exit = %d, log = %q; want 0 and the CLI's output", exit, ReadLog(d.LogPath))
	}
}

// Without a policy nothing is wrapped.
func TestSpawnWithoutSandboxRunsTheCLIDirectly(t *testing.T) {
	t.Setenv(FakeProviderEnv, fakeDir(t, model.BackendClaude, "S-2", "ok\n", 0, ""))
	d := claudeDispatch(t, "S-2")
	sp, err := Spawn(context.Background(), SpawnRequest{
		Provider: d.Provider, Req: d.Req, PromptPath: d.PromptPath, LogPath: d.LogPath, Cwd: d.Cwd,
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	sp.Wait(10 * time.Second)
	if slices.Contains(sp.cmd.Args, sandbox.Command) {
		t.Errorf("argv = %q, wrapped with no policy", sp.cmd.Args)
	}
}

// sandboxedRun is a reap fixture over a real repository with dispatch.sandbox
// on, its one agent still running for a second after the dispatch.
func sandboxedRun(t *testing.T) (f *reapFixture, wt, gitDir string) {
	t.Helper()
	t.Setenv(unconfinedEnv, "1")
	f = newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{WorktreeMode: true, BaseBranch: "main"})
	write(t, filepath.Join(os.Getenv(FakeProviderEnv), "claude", "C-1"+fakeSleepExt), "1")
	root := f.s.Opts.Cwd
	gitRun(t, "", "init", "-q", "-b", "main", root)
	write(t, filepath.Join(root, "README.md"), "initial\n")
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", "initial")
	write(t, filepath.Join(root, ".gitmodules"), "")
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", "modules")
	m := worktree.NewManager(root, false)
	m.Sandboxed = true
	f.s.Worktree = NewWorktreeManager(m)
	f.s.Opts.Cfg.Dispatch.Sandbox = true
	common, err := worktree.CommonDir(root)
	if err != nil {
		t.Fatal(err)
	}
	return f, m.WorktreePath("C-1"), filepath.Join(common, "worktrees", "C-1")
}

func TestSandboxedDispatchAndItsEnd(t *testing.T) {
	left := filepath.Join(t.TempDir(), "child")
	t.Setenv(unconfinedEnv+"_CHILD", left)
	f, wt, _ := sandboxedRun(t)
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, e := range f.s.inFlight {
		env := strings.Join(e.Dispatch.Env, "\n")
		for _, want := range []string{"=gc.auto", "=maintenance.auto"} {
			if !strings.Contains(env, want) {
				t.Errorf("the agent's environment lacks %s", want)
			}
		}
		prompted, err := os.ReadFile(e.Dispatch.PromptPath)
		if err != nil || !strings.Contains(string(prompted), "Submodules: ") {
			t.Errorf("the prompt does not say what is left out (%v)", err)
		}
		if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(left)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("what the agent left in its group is still running")
		}
	}
}

func TestSandboxedTaskWithChangedPointersIsBlockedAndKept(t *testing.T) {
	f, wt, gitDir := sandboxedRun(t)
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wt, "work.txt"), "work\n")
	write(t, filepath.Join(gitDir, "commondir"), t.TempDir()+"\n")
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if notes := strings.Join(f.backend.notes, "\n"); !strings.Contains(notes, "C-1=blocked: worktree: orch ran no git") {
		t.Errorf("no block says why:\n%s", notes)
	}
	if _, err := os.Stat(filepath.Join(wt, "work.txt")); err != nil {
		t.Errorf("the work is gone: %v", err)
	}
}

// outsideTmp is a folder a sandboxed agent does not write by itself: a temp
// folder where those are not under /tmp (macOS), else one in the checkout.
func outsideTmp(t *testing.T) string {
	t.Helper()
	inTmp := func(p string) bool { return strings.HasPrefix(p, "/tmp/") || strings.HasPrefix(p, "/private/tmp/") }
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err == nil && inTmp(dir) {
		if dir, err = os.MkdirTemp(".", "repo-"); err == nil {
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			dir, err = filepath.Abs(dir)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if inTmp(dir) {
		t.Skip("the checkout is under /tmp, which a sandboxed agent writes")
	}
	return dir
}

func TestSandboxRefusal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := outsideTmp(t)
	t.Setenv("TMPDIR", t.TempDir())
	gitRun(t, "", "init", "-q", root)
	paths := config.Paths{Root: root}
	cfg := config.Config{Dispatch: config.Dispatch{Sandbox: true}}
	if err := SandboxRefusal(paths, cfg, true); err != nil {
		t.Errorf("an ordinary project is refused: %v", err)
	}
	if err := SandboxRefusal(paths, cfg, false); err == nil || !strings.Contains(err.Error(), "dispatch.worktree_mode") {
		t.Errorf("without worktrees: %v", err)
	}
	for name, allow := range map[string]string{"the whole project": root, "git's hooks": filepath.Join(root, ".git", "hooks")} {
		cfg.Dispatch.SandboxAllow = []string{allow}
		if err := SandboxRefusal(paths, cfg, true); err == nil || !strings.Contains(err.Error(), "dispatch.sandbox_allow") {
			t.Errorf("sandbox_allow naming %s: %v", name, err)
		}
	}
	cfg.Dispatch.SandboxAllow = nil
	t.Setenv("TMPDIR", root)
	if err := SandboxRefusal(paths, cfg, true); err == nil {
		t.Error("a repository under the temp dir is accepted")
	}
	cfg.Dispatch.Sandbox = false
	if err := SandboxRefusal(paths, cfg, false); err != nil {
		t.Errorf("with the sandbox off: %v", err)
	}
}

// With the sandbox off the agent gets no git setting and no note about
// submodules, and its task ends as before.
func TestDispatchWithoutSandboxAddsNothing(t *testing.T) {
	f, _, _ := sandboxedRun(t)
	f.s.Opts.Cfg.Dispatch.Sandbox = false
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(f.s.Opts.Cwd, false))
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.s.inFlight) != 1 {
		t.Fatalf("in flight = %d", len(f.s.inFlight))
	}
	for _, e := range f.s.inFlight {
		env := strings.Join(e.Dispatch.Env, "\n")
		for _, never := range []string{"gc.auto", "maintenance.auto"} {
			if strings.Contains(env, never) {
				t.Errorf("the agent's environment has %s", never)
			}
		}
		prompted, err := os.ReadFile(e.Dispatch.PromptPath)
		if err != nil || strings.Contains(string(prompted), "Submodules: ") {
			t.Errorf("the prompt has the note (%v)", err)
		}
	}
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if notes := strings.Join(f.backend.notes, "\n"); !strings.Contains(notes, "C-1=done") {
		t.Errorf("the task did not end done:\n%s", notes)
	}
}
