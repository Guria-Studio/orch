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
//
// What verify detects without verify.commands is not known before the run: it
// looks in each task's worktree, a checkout of the whole repository at the base
// branch, and not in root. Then the list holds a "verify.detected" entry with
// an empty command (the only one that may), and after it, as a detail, what
// root holds now.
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
			// Verify detects in each task's worktree, which may hold what
			// this folder does not: the entry with no command stands for
			// that, so the list is never empty while verify can run
			// something.
			out = append(out, workspace.RunCommand{Key: "verify.detected"})
			for i, c := range detected {
				add(fmt.Sprintf("verify.detected[%d]", i), c)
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
		for i, c := range v.E2ESmoke {
			add(fmt.Sprintf("verify.e2e_smoke[%d]", i), c)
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

// detectedChecks are the checks detected in root now, as
// verify.Verifier.commands words them, for every package. A task's worktree
// may hold others, and which ones its change touches is not known before it.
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
