package main

import (
	"context"
	"maps"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Trust for the commands a project runs (F27.3, D5), beside the one for a
// folder's agent commands (agenttrust.go). `orch run` executes what the
// project's own files name (local.RunCommands): a cloned repository's are its
// author's. So the host that would start the run refuses it with
// run.untrusted_commands {folder, hash, commands} until the start carries the
// hash of that list (local.Runs.Start, on this Mac and in a server's daemon);
// the window shows the commands and asks, and allowing them calls
// TrustRunCommands, which keeps the hash in desktop.json (trustedRuns). A list
// that changed has another hash and is asked about again.
//
// What is allowed is those command lines, not the files they call, and only
// for that folder: trustKey resolves a local one's symlinks and task
// worktrees, and a server's is kept under its qualified root, so each Mac asks
// for itself and the same path on two servers is two answers. A daemon of
// another build serves no run.start at all (daemon/control.go), so none that
// would ignore the hash is ever asked to start a run.

// trustedRun is the hash of the commands the person allowed a run of root to
// execute, "" if none.
func (p *Projects) trustedRun(root string) string {
	key := trustKey(root)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.TrustedRuns[key]
}

// trustRun keeps hash as the commands allowed for root's runs, and saves.
func (p *Projects) trustRun(root, hash string) error {
	key := trustKey(root)
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	t := maps.Clone(p.settings.TrustedRuns)
	if t == nil {
		t = map[string]string{}
	}
	t[key] = hash
	p.settings.TrustedRuns = t
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// askedRun is err, a host's answer to starting root's run, for the window: a
// run.untrusted_commands names root as the page does, not by its path on a
// server, and its hash becomes the one TrustRunCommands may allow for root.
// Any other error is err.
func (p *Projects) askedRun(root string, err error) error {
	code, params := codeOf(err)
	if code != "run.untrusted_commands" {
		return err
	}
	p.mu.Lock()
	if p.askedRuns == nil {
		p.askedRuns = map[string]string{}
	}
	p.askedRuns[root] = params["hash"]
	p.mu.Unlock()
	return codedErr(code, err.Error(), "folder", root, "hash", params["hash"], "commands", params["commands"])
}

// TrustRunCommands is bound: allows the runs of root to execute the commands
// with that hash (run.untrusted_commands). Only the hash StartRun last refused
// for root is taken, so the person never allows a list they were not shown; any
// other is refused, as is a folder that is not added, and nothing is saved.
// The host checks the list again at the next start.
func (p *Projects) TrustRunCommands(root, hash string) error {
	if _, _, remote, err := p.router.folder(root); err != nil {
		return err
	} else if !remote {
		dir, err := local.Admit(context.Background(), p.roots, root)
		if err != nil {
			return err
		}
		_ = dir.Close() // opened only to be admitted
	}
	p.mu.RLock()
	asked := p.askedRuns[root]
	p.mu.RUnlock()
	if hash == "" || hash != asked {
		// Without its commands the page cannot ask with it: it says that
		// nothing was started, and the next start shows the list of now.
		return workspace.NewCoded("run.untrusted_commands", "these are not the commands last shown for "+root+": start the run again to see them", "folder", root)
	}
	return p.trustRun(root, hash)
}
