package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/sandbox"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// sandboxPolicy is what a task's agent may touch under dispatch.sandbox
// (#481): its worktree, the database `orch done` writes, the parts of the git
// directory its commits write, dispatch.sandbox_allow, and read-only the rest
// of that directory, the project root (config.yaml, the .claude settings
// passed with --settings), its prompt and orch itself, which the agent runs
// for `orch done` and `orch mcp`. The system and toolchain paths are
// sandbox.For's. The git directory is the project's, never read from the
// worktree, whose pointers the agent writes; "" without a repository.
func (s *Scheduler) sandboxPolicy(backend model.Backend, workdir, gitDir, promptPath, runnerDir string) *sandbox.Policy {
	o := sandboxOptions(s.Opts.Cfg, backend, s.dbDir())
	o.Writable = append(o.Writable, runnerDir)
	o.Workdir, o.WorktreeDir = workdir, gitDir
	o.GitDir, _ = worktree.CommonDir(s.Opts.Cwd)
	o.Readable = []string{s.Opts.Cwd, filepath.Dir(promptPath)}
	if self, err := os.Executable(); err == nil {
		o.Readable = append(o.Readable, filepath.Dir(self))
	}
	p := sandbox.For(o)
	return &p
}

// sandboxOptions is what every dispatch of a run shares.
func sandboxOptions(cfg config.Config, backend model.Backend, dbDir string) sandbox.Options {
	home, _ := os.UserHomeDir()
	writable := []string{dbDir}
	for _, p := range cfg.Dispatch.SandboxAllow {
		if rest, ok := strings.CutPrefix(p, "~/"); ok && home != "" {
			p = filepath.Join(home, rest)
		}
		writable = append(writable, p)
	}
	return sandbox.Options{Backend: backend, Writable: writable, Home: home, PathEnv: os.Getenv("PATH"), TempDir: os.TempDir()}
}

// SandboxRefusal is why a run with dispatch.sandbox on must not start on the
// repository at root, nil when it may or root is in none. It says how to fix
// it.
func SandboxRefusal(paths config.Paths, cfg config.Config, worktreeMode bool) error {
	common, err := worktree.CommonDir(paths.Root)
	if err != nil || !cfg.Dispatch.Sandbox {
		return nil // no git repository, so nothing of git's to keep
	}
	if !worktreeMode {
		return errors.New("dispatch.sandbox needs dispatch.worktree_mode in a git repository: without it the agent works in the project's own checkout. " +
			"Set dispatch.worktree_mode: true, or dispatch.sandbox: false")
	}
	for _, backend := range model.Backends {
		o := sandboxOptions(cfg, backend, filepath.Dir(paths.SQLitePath(cfg)))
		o.GitDir = common
		if covering := sandbox.For(o).Covering; len(covering) > 0 {
			return fmt.Errorf("dispatch.sandbox cannot keep agents from writing %s: it is inside, or holds, %s, which they may write. "+
				"Move the project out of it, or take it out of dispatch.sandbox_allow, or set dispatch.sandbox: false", common, strings.Join(covering, ", "))
		}
	}
	return nil
}

// sandboxLaunch readies the git directory for a sandboxed agent in workdir and
// returns the worktree's own folder in it: "" outside a linked worktree.
func (s *Scheduler) sandboxLaunch(workdir, promptPath string) (string, error) {
	if workdir == s.Opts.Cwd {
		return "", nil // no repository: SandboxRefusal keeps the others out
	}
	common, err := worktree.CommonDir(s.Opts.Cwd)
	if err != nil {
		return "", nil
	}
	c, err := worktree.Confine(s.Opts.Cwd, workdir)
	if err != nil {
		return "", err
	}
	// The launcher skips a folder that is not there, and the agent cannot
	// make one here.
	for _, name := range []string{"logs", "lfs"} {
		if err := os.MkdirAll(filepath.Join(common, name), 0o750); err != nil {
			return "", err
		}
	}
	// What orch will not collect is said, not dropped in silence.
	if _, err := os.Lstat(filepath.Join(workdir, ".gitmodules")); err == nil {
		f, err := os.OpenFile(promptPath, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- the prompt the engine just wrote
		if err != nil {
			return "", err
		}
		_, err = f.WriteString("\nSubmodules: orch does not collect uncommitted work inside one. Commit it there and in the parent repository.\n")
		return c.GitDir, errors.Join(err, f.Close())
	}
	return c.GitDir, nil
}

// confinedEnd is what orch does when a sandboxed agent ends, before anything
// reads its work: stop what is left of its process group, check the
// worktree's pointers and clear what the agent's git could not. The error is
// why orch must leave the work as it is.
func (s *Scheduler) confinedEnd(d Dispatch) error {
	if !s.Opts.Cfg.Dispatch.Sandbox || d.Cwd == s.Opts.Cwd {
		return nil
	}
	if _, err := worktree.CommonDir(s.Opts.Cwd); err != nil {
		return nil
	}
	if _, err := worktree.Confine(s.Opts.Cwd, d.Cwd); err != nil {
		return err
	}
	if wt, ok := s.Worktree.(finishedWorktree); ok {
		if err := wt.ClearFinished(d.Req.TaskID); err != nil {
			s.logger().Warn("clearing what a finished git operation left failed", "task", d.Req.TaskID, "err", err)
		}
	}
	return nil
}

type finishedWorktree interface{ ClearFinished(taskID string) error }
