package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// orchCommand is the orch CLI the app runs; tests replace it.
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

	bin, err := exec.LookPath(orchCommand)
	if err != nil {
		return "", fmt.Errorf("orch is not installed (or not on your PATH): %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "init", root, "--project-name", filepath.Base(root)) // #nosec G204 -- the orch CLI on a folder the person added
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("orch init failed: %w: %s", err, strings.TrimSpace(lastLines(string(out), 8)))
	}

	// The same folders, opened again: root is a project now.
	p.mu.RLock()
	paths := slices.Clone(p.settings.Projects)
	p.mu.RUnlock()
	h, closeAll, err := open(paths)
	p.install(h, closeAll, err)
	return string(out), err
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
