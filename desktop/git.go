package main

import (
	"context"
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Git is the service behind the Source Control panel and the diff tab: the
// working tree's changes, a file's diff, stage / unstage (a file or a single
// hunk), discard with a confirmation, and commit.
//
// The work itself is the local host's (internal/workspace/local/git.go: the
// allow-list, the read hardening, the timeouts, the caps and the confinement
// through Admit). A root on a server goes to that server's client; a local
// root goes to local.GitService, built over this process's folders. What stays
// here is the routing, the task diff (until F6.4.T2 moves it) and the
// runner the search and the task diff share.
type Git struct {
	projects *Projects
	// router sends a remote root's calls to its server (arch 002, C9); nil
	// serves local roots only.
	router *router
	// run runs git; tests replace it to count or record calls. The local
	// service reads it at each call.
	run func(ctx context.Context, c gitCall) (gitOut, error)
	now func() time.Time
	// trash moves an untracked file to the Trash (Files.Trash); tests swap it.
	trash func(root, rel string) error

	core *local.GitService
}

// The runner's types, the real runner and what the task diff and the search
// still use of it, all from the local host.
type (
	gitCall = local.GitCall
	gitOut  = local.GitOut
)

const gitReadTimeout = local.GitReadTimeout

var (
	errGitMissing = local.ErrGitMissing
	runGit        = local.RunGit
	failure       = local.Failure
	gitRelPath    = local.GitRelPath
	containedIn   = local.ContainedIn
)

func newGit(p *Projects) *Git {
	f := &Files{projects: p}
	g := &Git{
		projects: p,
		run:      runGit,
		now:      time.Now,
		trash:    f.Trash,
	}
	g.core = local.NewGit(local.GitOptions{
		Admit: func(ctx context.Context, root string) (*os.Root, error) { return local.Admit(ctx, p.roots, root) },
		Roots: p.roots,
		// The closures read the fields at each call, so a test that swaps
		// g.run, g.now or g.trash after newGit is heard.
		Run:        func(ctx context.Context, c local.GitCall) (local.GitOut, error) { return g.run(ctx, c) },
		Now:        func() time.Time { return g.now() },
		Trash:      func(root, rel string) error { return g.trash(root, rel) },
		TrashReady: func() error { _, err := trashDir(); return err },
	})
	return g
}

func (g *Git) files() *Files { return &Files{projects: g.projects, router: g.router} }

// git runs one command in root through the local allow-list (local.GitArgs)
// and this Git's runner. The search and the task diff use it until they move.
func (g *Git) git(root string, read bool, timeout time.Duration, maxOut int, stdin []byte, args ...string) (gitOut, error) {
	return g.gitCtx(context.Background(), root, read, timeout, maxOut, stdin, nil, args...)
}

// gitCtx is git with a context and an optional stdout stream (gitCall.OnOut).
// Cancelling ctx kills the process. A write subcommand never runs as a read,
// and the hardened reads never run without the read hardening.
func (g *Git) gitCtx(ctx context.Context, root string, read bool, timeout time.Duration, maxOut int, stdin []byte, onOut func([]byte), args ...string) (gitOut, error) {
	full, err := local.GitArgs(read, args)
	if err != nil {
		return gitOut{}, err
	}
	return g.run(ctx, gitCall{Dir: root, Args: full, Stdin: stdin, Timeout: timeout, MaxOut: maxOut, OnOut: onOut})
}

// Status is bound: the working tree's changes in root, a folder the person
// added. A folder with no .git is not a repository (isRepo false, no error).
func (g *Git) Status(root string) GitStatus {
	if h, p, remote, err := g.router.folder(root); err != nil {
		st := GitStatus{Staged: []GitChange{}, Changes: []GitChange{}, Untracked: []GitChange{}, Conflicted: []GitChange{}}
		st.Error = err.Error()
		st.ErrorCode, _ = codeOf(err)
		return st
	} else if remote {
		return h.Git().Status(callCtx(), p)
	}
	return g.core.Status(callCtx(), root)
}

// Diff is bound: one file's diff, staged (index against HEAD) or not (working
// tree against index; an untracked file against nothing). context is the
// number of unchanged lines around each change (1 to 100).
func (g *Git) Diff(root, rel string, staged bool, context int) (GitDiff, error) {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return GitDiff{}, err
	} else if remote {
		return h.Git().Diff(callCtx(), p, rel, staged, context)
	}
	return g.core.Diff(callCtx(), root, rel, staged, context)
}

// Stage is bound: `git add -- paths`; a deleted file's deletion is staged.
func (g *Git) Stage(root string, paths []string) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().Stage(callCtx(), p, paths)
	}
	return g.core.Stage(callCtx(), root, paths)
}

// Unstage is bound: takes paths out of the index, keeping the working tree.
func (g *Git) Unstage(root string, paths []string) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().Unstage(callCtx(), p, paths)
	}
	return g.core.Unstage(callCtx(), root, paths)
}

// StageAll is bound: `git add -A`.
func (g *Git) StageAll(root string) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().StageAll(callCtx(), p)
	}
	return g.core.StageAll(callCtx(), root)
}

// UnstageAll is bound: empties the index into HEAD's state (the working tree
// is not touched).
func (g *Git) UnstageAll(root string) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().UnstageAll(callCtx(), p)
	}
	return g.core.UnstageAll(callCtx(), root)
}

// StageHunk is bound: stages one hunk of the working-tree diff of rel. The
// patch is rebuilt from a fresh diff of that file, never taken from the page;
// diffHash (from Diff, same context) must still match.
func (g *Git) StageHunk(root, rel string, hunkIndex int, diffHash string, context int) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().StageHunk(callCtx(), p, rel, hunkIndex, diffHash, context)
	}
	return g.core.StageHunk(callCtx(), root, rel, hunkIndex, diffHash, context)
}

// UnstageHunk is bound: takes one hunk of the staged diff out of the index.
func (g *Git) UnstageHunk(root, rel string, hunkIndex int, diffHash string, context int) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().UnstageHunk(callCtx(), p, rel, hunkIndex, diffHash, context)
	}
	return g.core.UnstageHunk(callCtx(), root, rel, hunkIndex, diffHash, context)
}

// PrepareDiscard is bound: step one of throwing a file's changes away. It
// starts nothing: it says what would be lost and returns the single-use token
// Discard needs, good for 60 seconds, for this root and path only.
func (g *Git) PrepareDiscard(root, rel string) (DiscardFacts, error) {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return DiscardFacts{}, err
	} else if remote {
		return h.Git().PrepareDiscard(callCtx(), p, rel)
	}
	return g.core.PrepareDiscard(callCtx(), root, rel)
}

// Discard is bound: step two. It needs the token PrepareDiscard gave for this
// very root and path, and refuses if the file changed since.
func (g *Git) Discard(root, rel, token string) error {
	if h, p, remote, err := g.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Git().Discard(callCtx(), p, rel, token)
	}
	return g.core.Discard(callCtx(), root, rel, token)
}

// Commit is bound: commits what is staged, with message as typed (no trailer,
// no sign-off). Hooks run as git runs them; --no-verify is never used.
func (g *Git) Commit(root, message string) GitCommitResult {
	if h, p, remote, err := g.router.folder(root); err != nil {
		res := GitCommitResult{Error: err.Error()}
		res.ErrorCode, res.ErrorParams = codeOf(err)
		return res
	} else if remote {
		return h.Git().Commit(callCtx(), p, message)
	}
	return g.core.Commit(callCtx(), root, message)
}
