package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// pathsTimeout bounds one Paths call; maxPaths bounds what it returns and
// pathsMaxOut what `git ls-files` may print. All three report truncation in
// PathList.Truncated.
const pathsTimeout = 10 * time.Second

// maxPaths and pathsMaxOut are variables only so tests can lower them.
var (
	maxPaths    = 100_000
	pathsMaxOut = 16 << 20 // bytes of `git ls-files` output kept
)

// hasSkippedSegment reports whether a slash path has a .git or node_modules
// segment: such files are never listed, even when git tracks them.
func hasSkippedSegment(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if strings.EqualFold(seg, ".git") || seg == "node_modules" {
			return true
		}
	}
	return false
}

// listPaths is every file of root (r, which it closes), for quick open: `git ls-files` when root has
// a .git entry (the rule Git.Status uses; a linked worktree's .git file counts),
// else, or in a sandboxed task's folder, a walk of it confined by its os.Root. Both skip .git and
// node_modules, list each path once, and stop at maxPaths or when ctx ends,
// setting Truncated.
func listPaths(ctx context.Context, r *os.Root, git *GitService, root string) (PathList, error) {
	defer func() { _ = r.Close() }()
	if _, err := r.Lstat(".git"); err == nil && !sandboxedTask(root) {
		return gitPaths(ctx, git, root)
	}
	return walkPaths(ctx, r), nil
}

// gitPaths reads `git ls-files -z` as it streams, so hitting maxPaths stops git
// instead of waiting for the rest.
func gitPaths(parent context.Context, git *GitService, root string) (PathList, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	out := PathList{Paths: []string{}, Source: "git"}
	seen := map[string]struct{}{} // unmerged entries repeat in ls-files
	full := false
	add := func(raw []byte) {
		if len(raw) == 0 || full {
			return
		}
		p := string(raw)
		if hasSkippedSegment(p) {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		if len(out.Paths) >= maxPaths {
			full, out.Truncated = true, true
			cancel()
			return
		}
		seen[p] = struct{}{}
		out.Paths = append(out.Paths, p)
	}
	var carry []byte // a path split across two reads
	onOut := func(b []byte) {
		for len(b) > 0 && !full {
			i := bytes.IndexByte(b, 0)
			if i < 0 {
				carry = append(carry, b...)
				return
			}
			if len(carry) > 0 {
				carry = append(carry, b[:i]...)
				add(carry)
				carry = carry[:0]
			} else {
				add(b[:i])
			}
			b = b[i+1:]
		}
	}
	o, err := git.gitCtx(ctx, root, true, pathsTimeout, pathsMaxOut, nil, onOut,
		"ls-files", "--cached", "--others", "--exclude-standard", "-z")
	switch code, _ := workspace.CodeOf(err); {
	case full:
		return out, nil // we stopped git on purpose
	case errors.Is(err, errGitMissing):
		return PathList{}, err
	case parent.Err() != nil || code == "git.timeout":
		out.Truncated = true
		return out, nil
	case err != nil:
		return PathList{}, err
	case o.Code != 0:
		return PathList{}, fmt.Errorf("git ls-files: %s", failure(o))
	}
	out.Truncated = o.Capped
	return out, nil
}

// walkPaths lists the files below the root, in walk order. An unreadable
// folder is passed over, as Find does.
func walkPaths(ctx context.Context, r *os.Root) PathList {
	out := PathList{Paths: []string{}, Source: "walk"}
	_ = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.IsDir() {
			if skipFind[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil || len(out.Paths) >= maxPaths {
			out.Truncated = true
			return fs.SkipAll
		}
		out.Paths = append(out.Paths, p)
		return nil
	})
	return out
}
