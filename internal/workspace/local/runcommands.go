package local

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/collide"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// RunCommands is every command root's own files make `orch run` execute
// (F27.3, D5), in a fixed order, each with its config key and under the
// conditions of the code that runs it: internal/worktree, internal/verify,
// internal/collide and `orch acp run`. It reads files and runs nothing, and
// does not look at PATH. A project with none has an empty list; what cannot be
// read is an error, never an empty list.
func RunCommands(root string) ([]workspace.RunCommand, error) {
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return nil, fmt.Errorf("run commands: %w", err)
	}
	// config.Load is what the run reads; a config that is there and does not
	// open must not read as one that names nothing.
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the project's own config path
	switch {
	case err == nil:
		_ = f.Close() // opened only to see that it does
	case !errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("run commands: %w", err)
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, fmt.Errorf("run commands: %w", err)
	}
	cfg := res.Config

	var out []workspace.RunCommand
	add := func(key, command string) {
		if command != "" {
			out = append(out, workspace.RunCommand{Key: key, Command: command})
		}
	}

	// knowledge.curate_every ends `orch run` with a curation that forces
	// worktree mode (internal/cli/knowledgecurate.go): worktree_setup and the
	// semantic checks run then, verify does not (it has its own gate).
	worktrees := cfg.Dispatch.WorktreeMode || cfg.Knowledge.CurateEvery > 0
	if worktrees {
		add("dispatch.worktree_setup", cfg.Dispatch.WorktreeSetup)
	}

	if v := cfg.Verify; v.Enabled && cfg.Dispatch.WorktreeMode {
		for i, c := range v.Commands {
			add(fmt.Sprintf("verify.commands[%d]", i), c)
		}
		if len(v.Commands) == 0 {
			detected, err := detectedChecks(paths.Root)
			if err != nil {
				return nil, fmt.Errorf("run commands: %w", err)
			}
			for _, c := range detected {
				add("verify.detected", c)
			}
		}
		if v.App.Start != "" {
			add("verify.app.start", v.App.Start)
			add("verify.app.url", v.App.URL) // a shell expands it
			add("verify.app.stop", v.App.Stop)
		}
		for i, c := range v.E2E {
			add(fmt.Sprintf("verify.e2e[%d]", i), c)
		}
	}

	if worktrees {
		for _, r := range cfg.SemanticChecks {
			if r.Kind == collide.KindCommand && r.Mode != collide.ModeOff {
				add(fmt.Sprintf("semantic_checks[%s].run", r.Name), r.Run)
			}
		}
	}

	// Every agent: which one a route uses can change from task to task.
	for _, id := range slices.Sorted(maps.Keys(cfg.ACP.Agents)) {
		argv := cfg.ACP.Agents[id]
		if len(argv) == 0 {
			continue // runs nothing: `orch acp run` refuses it
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false) // the person reads `&&`, not \u0026
		if err := enc.Encode(argv); err != nil {
			return nil, fmt.Errorf("run commands: acp.agents.%s: %w", id, err)
		}
		add("acp.agents."+id, strings.TrimSuffix(b.String(), "\n"))
	}
	return out, nil
}

// detectedChecks are the checks verify runs without verify.commands, as
// verify.Verifier.commands words them, for every package: which ones a task's
// change touches is not known before it.
func detectedChecks(root string) ([]string, error) {
	st, err := ci.Detect(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range st.Packages {
		for _, c := range []string{p.Install, p.Lint, p.Typecheck, p.Test, p.Build} {
			if c == "" {
				continue
			}
			if p.Dir != "." {
				c = "cd '" + strings.ReplaceAll(p.Dir, "'", `'\''`) + "' && " + c
			}
			out = append(out, c)
		}
	}
	return out, nil
}
