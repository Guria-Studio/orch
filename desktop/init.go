package main

import (
	"fmt"
	"slices"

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
		return o.Init(callCtx(), path)
	}
	p.change.Lock()
	defer p.change.Unlock()
	projects, others := p.portfolioRoots()
	switch {
	case slices.Contains(projects, root):
		return "", fmt.Errorf("%s is already an orch project", root)
	case !slices.Contains(others, root):
		return "", fmt.Errorf("%s is not one of the folders added to orch", root)
	}

	// The body lives in the workspace seam: this Mac's orch, run by argv in a
	// folder the local host admits (internal/workspace/local/init.go).
	out, err := local.New(local.Options{Roots: p.roots, OrchBin: orchBin()}).Orch().Init(callCtx(), root)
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
