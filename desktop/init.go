package main

import (
	"fmt"
	"slices"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// orchCommand is the orch CLI the app runs; tests replace it with a path.
// The default, plain "orch", means the app's own: orchBin resolves it to the
// bundled build, else PATH's (localorch.go).
var orchCommand = "orch"

// InitOrch is bound: it makes root, a folder the person added that is not an
// orch project yet, one with `orch init` (which writes tasks.json,
// .orchestrator/, AGENTS.md, .mcp.json, scripts/task-*.sh, specs/ and a CI
// workflow there, and allows orch's tools in .claude/settings.json; the
// window lists them before asking), then serves it as a project. It returns
// what orch printed.
func (p *Projects) InitOrch(root string) (string, error) {
	return p.initWith(root, func(o workspace.Orch, path string) (string, error) {
		return o.Init(callCtx(), path)
	})
}

// InitOrchWithRecipe is bound: InitOrch with a recipe (`orch init --recipe`).
// An orch too old for them answers init.recipe_unsupported and writes nothing.
func (p *Projects) InitOrchWithRecipe(root string, opts workspace.RecipeOptions) (string, error) {
	return p.initWith(root, func(o workspace.Orch, path string) (string, error) {
		return o.InitWithRecipe(callCtx(), path, opts)
	})
}

// RecipeModels is bound: the models the CLIs of root's host list (`orch recipe
// models`), for the recipes' pickers.
func (p *Projects) RecipeModels(root string) (workspace.RecipeModels, error) {
	host, _, remote, err := p.router.folder(root)
	if err != nil {
		return workspace.RecipeModels{}, err
	}
	if !remote {
		return p.localOrch().RecipeModels(callCtx())
	}
	o := host.Orch()
	if o == nil {
		return workspace.RecipeModels{}, badTarget(root)
	}
	return o.RecipeModels(callCtx())
}

// localOrch is this Mac's orch behind the seam, run by argv in a folder the
// local host admits (internal/workspace/local/init.go).
func (p *Projects) localOrch() workspace.Orch {
	return local.New(local.Options{Roots: p.roots, OrchBin: orchBin()}).Orch()
}

// initWith initializes root with do, on the host that holds it.
func (p *Projects) initWith(root string, do func(o workspace.Orch, path string) (string, error)) (string, error) {
	// A remote root is initialized by its server's orch (C10; F7.3 fills it).
	host, path, remote, err := p.router.folder(root)
	if err != nil {
		return "", err
	}
	if remote {
		o := host.Orch()
		if o == nil {
			return "", badTarget(root)
		}
		return do(o, path)
	}
	p.change.Lock()
	defer p.change.Unlock()
	projects, others := p.portfolioRoots()
	switch {
	case slices.Contains(projects, root):
		return "", fmt.Errorf("%s is already an orch project", root)
	case !slices.Contains(others, root):
		return "", errNotAdded(root)
	}

	out, err := do(p.localOrch(), root)
	if err != nil {
		return out, err
	}

	// The same folders, opened again: root is a project now.
	p.mu.RLock()
	paths := slices.Clone(p.settings.Projects)
	p.mu.RUnlock()
	h, closeAll, err := open(paths)
	p.install(h, closeAll, err)
	return out, err
}
