package local

import (
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// With dispatch.sandbox on, a task's folder is the agent's, its git files
// included, so orch runs no git in it. runGit is where every caller arrives.
var errSandboxedFolder = workspace.NewCoded("git.sandboxed_folder", "With the sandbox on, orch runs no git in a task's folder. Compare the task's branch from its task page.")

// sandboxedTask reports whether dir is in a task's folder, in either layout,
// of a project with dispatch.sandbox on.
func sandboxedTask(dir string) bool {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for d := dir; d != filepath.Dir(d); d = filepath.Dir(d) {
		project, ok := strings.CutSuffix(filepath.Dir(d), ".worktrees")
		if !ok {
			continue
		}
		if sandboxOn(filepath.Clean(project)) {
			return true
		}
	}
	return false
}

// sandboxOn reports whether the project at root has dispatch.sandbox on.
func sandboxOn(root string) bool {
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return false
	}
	// A config that does not load may be the one that says sandbox.
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	return err != nil || res.Config.Dispatch.Sandbox
}
