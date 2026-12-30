package worktree

// dispatch.sandbox: the agent cannot write git's configuration, but it owns
// its worktree and that worktree's git directory. Orch's git there is told
// where the repository is, and runs only while those files are git's own.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/guard"
)

// Confined is how orch's git runs in a sandboxed task's worktree.
type Confined struct {
	// Common is the repository's git directory, GitDir the worktree's.
	Common, GitDir string
	// Env names the directories, Config the settings, as key and value.
	Env    []string
	Config []string
}

// Confine checks, without running git in it, that wt is a worktree of the
// repository at root as git made it, and says how orch's git runs there.
func Confine(root, wt string) (Confined, error) {
	c := Confined{}
	common, err := CommonDir(root)
	if err != nil {
		return c, err
	}
	gitDir, err := checkPointers(common, wt)
	if err == nil {
		err = checkWorktreeConfig(root, common, gitDir)
	}
	if err != nil {
		// A folder is named for deletion only when it says it is this
		// worktree's: the pointer that led there is the agent's.
		drop := ""
		for _, dir := range []string{gitDir, filepath.Join(common, "worktrees", filepath.Base(wt))} {
			if back, berr := pointer(filepath.Join(dir, "gitdir"), ""); dir != "" && berr == nil && back == filepath.Join(realPath(wt), ".git") {
				drop = ", delete " + dir
				break
			}
		}
		return c, fmt.Errorf("worktree: orch ran no git in %s: %w. Copy what you need from it, move it away%s, and set the task to todo", wt, err, drop)
	}
	c = Confined{Common: common, GitDir: gitDir, Config: hooksConfig(root),
		Env: []string{"GIT_DIR=" + gitDir, "GIT_COMMON_DIR=" + common, "GIT_WORK_TREE=" + wt}}
	// Git does not look inside a submodule or a nested repository, whose
	// settings are the agent's. Each name in .gitmodules, which would
	// otherwise decide, is overridden too.
	c.Config = append(c.Config, "diff.ignoreSubmodules", "dirty", "submodule.recurse", "false")
	modules := filepath.Join(wt, ".gitmodules")
	// Git follows a link here, to settings that would decide over these.
	if info, err := os.Lstat(modules); err == nil && !info.Mode().IsRegular() { // #nosec G703 -- a fixed name in a worktree path orch builds; nothing is read through it
		return Confined{}, fmt.Errorf("worktree: orch ran no git in %s: its .gitmodules is not a regular file", wt)
	} else if err == nil {
		for _, kv := range listConfig(root, modules) {
			key, _, _ := strings.Cut(kv, "\n")
			if name, ok := strings.CutSuffix(key, ".path"); ok && strings.HasPrefix(name, "submodule.") {
				c.Config = append(c.Config, name+".ignore", "dirty")
			}
		}
	}
	return c, nil
}

// CommonDir is the git directory of the repository at root, resolved.
func CommonDir(root string) (string, error) {
	out, err := ask(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("worktree: finding the git directory of %s: %w", root, err)
	}
	return realPath(strings.TrimSpace(out)), nil
}

// ask runs a git command in the project's own checkout, which no agent writes.
func ask(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommands
	cmd.Dir, cmd.Env = root, guard.NoMonitor(os.Environ())
	out, err := cmd.Output()
	return string(out), err
}

// listConfig is file's own settings, each "key\nvalue".
func listConfig(root, file string) []string {
	out, err := ask(root, "config", "--file", file, "--no-includes", "-z", "--list")
	if err != nil {
		return []string{"include.path\nunreadable"}
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
}

// hooksConfig makes a relative core.hooksPath (husky's .husky/_) name the
// project's own checkout, not the one the agent writes.
func hooksConfig(root string) []string {
	out, err := ask(root, "config", "--type=path", "--get", "core.hooksPath")
	dir := strings.TrimSuffix(out, "\n")
	if err != nil || dir == "" || filepath.IsAbs(dir) {
		return nil
	}
	return []string{"core.hooksPath", filepath.Join(root, dir)}
}

func realPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return filepath.Clean(p)
}

// readSmall reads a short regular file. The open does not wait on a pipe, the
// check is made on what was opened and the read is bounded, so a file swapped
// while orch reads it can neither hang it nor fill its memory.
func readSmall(file string) ([]byte, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) // #nosec G304 G703 -- a file of the worktree's git folder, checked below
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<16 {
		return nil, fmt.Errorf("%s is not a small regular file", file)
	}
	return io.ReadAll(io.LimitReader(f, 1<<16))
}

// pointer reads a one-line file naming a path, relative to the file's folder.
func pointer(file, prefix string) (string, error) {
	data, err := readSmall(file)
	if err != nil {
		return "", err
	}
	to, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), prefix)
	if !ok || to == "" {
		return "", fmt.Errorf("%s does not read as git writes it", file)
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(file), to)
	}
	return realPath(to), nil
}

// checkPointers returns the git directory of the worktree wt.
func checkPointers(common, wt string) (string, error) {
	if info, err := os.Lstat(wt); err != nil || !info.IsDir() { // #nosec G703 -- the worktree path orch builds; only its kind is asked
		return "", errors.New("it is not a folder")
	}
	gitDir, err := pointer(filepath.Join(wt, ".git"), "gitdir: ")
	if err != nil {
		return "", err
	}
	if filepath.Dir(gitDir) != filepath.Join(common, "worktrees") {
		return "", fmt.Errorf("its .git names %s, not a worktree of this repository", gitDir)
	}
	for file, want := range map[string]string{"gitdir": filepath.Join(realPath(wt), ".git"), "commondir": common} {
		got, err := pointer(filepath.Join(gitDir, file), "")
		if err != nil {
			return gitDir, err
		}
		if got != want {
			return gitDir, fmt.Errorf("%s names %s instead of %s", filepath.Join(gitDir, file), got, want)
		}
	}
	// Where orch's git writes for this task: a link would lead it elsewhere.
	branch := "refs/heads/orch/" + filepath.Base(wt)
	own, _ := filepath.Rel(common, gitDir)
	for _, rel := range []string{own + "/index", own + "/HEAD", own + "/config.worktree", own + "/logs/HEAD", branch, "logs/" + branch} {
		at := common
		for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
			at = filepath.Join(at, part)
			info, err := os.Lstat(at)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil || info.Mode()&fs.ModeSymlink != 0 {
				return gitDir, fmt.Errorf("%s is a symbolic link or cannot be read", at)
			}
		}
	}
	return gitDir, nil
}

// checkWorktreeConfig allows the worktree's config.worktree, which git reads
// when extensions.worktreeConfig is on, only what the project's own has and
// the sparse checkout settings.
func checkWorktreeConfig(root, common, gitDir string) error {
	file := filepath.Join(gitDir, "config.worktree")
	if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := readSmall(file); err != nil {
		return err
	}
	var main []string
	if pathExists(filepath.Join(common, "config.worktree")) {
		main = listConfig(root, filepath.Join(common, "config.worktree"))
	}
	for _, kv := range listConfig(root, file) {
		key, _, _ := strings.Cut(kv, "\n")
		sparse := key == "core.sparsecheckout" || key == "core.sparsecheckoutcone" || key == "index.sparse"
		if strings.HasPrefix(key, "include") || !sparse && !slices.Contains(main, kv) {
			return fmt.Errorf("%s sets %s", file, key)
		}
	}
	return nil
}

// confine is what a git command of the Manager's gains when the sandbox is
// on: args, and the environment and settings to add to it.
func (m *Manager) confine(taskID string, args []string) ([]string, []string, []string, error) {
	g := slices.Index(args, "git")
	if !m.Sandboxed || g < 0 {
		return args, nil, nil, nil
	}
	if len(args) < g+3 || args[g+1] != "-C" || filepath.Dir(args[g+2]) != Dir(m.root) {
		return args, nil, hooksConfig(m.root), nil // from root, `worktree add` too
	}
	c, err := Confine(m.root, args[g+2])
	if err != nil {
		return nil, nil, nil, err
	}
	args = slices.Clone(args)
	for i, a := range args {
		if a == "--ignore-submodules=none" {
			args[i] = "--ignore-submodules=dirty"
		}
	}
	// `add -A` looks inside a submodule whatever the settings say: they are
	// left out, so what is not committed in one is not collected.
	if n := len(args); args[n-2] == "add" && args[n-1] == "-A" {
		staged, err := m.run(taskID, append(slices.Clone(args[:n-2]), "ls-files", "-z", "--stage")...)
		if err != nil {
			return nil, nil, nil, err
		}
		var links []string
		for _, e := range strings.Split(staged, "\x00") {
			if _, path, ok := strings.Cut(e, "\t"); ok && strings.HasPrefix(e, "160000 ") {
				links = append(links, ":(exclude,top,literal)"+path)
			}
		}
		if len(links) > 0 {
			args = append(append(args, "--", "."), links...)
		}
	}
	return args, c.Env, c.Config, nil
}

// ClearFinished removes what a rebase or cherry-pick that ended leaves behind
// in a sandboxed task's worktree: the agent cannot lock packed-refs, so git
// cannot delete these, and the next merge would refuse. Nothing is touched
// while an operation is in progress.
func (m *Manager) ClearFinished(taskID string) error {
	wt := m.WorktreePath(taskID)
	c, err := Confine(m.root, wt)
	if err != nil {
		return err
	}
	for _, state := range []string{"rebase-merge", "rebase-apply", "sequencer"} {
		if pathExists(filepath.Join(c.GitDir, state)) {
			return nil
		}
	}
	unmerged, err := m.run(taskID, "git", "-C", wt, "ls-files", "-u")
	if err != nil || unmerged != "" {
		return err
	}
	for _, name := range []string{"CHERRY_PICK_HEAD", "REVERT_HEAD", "REBASE_HEAD", "AUTO_MERGE"} {
		if err := os.Remove(filepath.Join(c.GitDir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
