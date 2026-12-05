package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

// pathsTimeout bounds one Paths call and pathsMaxOut the bytes read from
// git ls-files; maxPaths bounds what it returns. Every one reports truncation
// in PathList.Truncated.
const (
	pathsTimeout = 10 * time.Second
	pathsMaxOut  = 16 << 20
)

// maxPaths is a variable only so a test can lower it.
var maxPaths = 100_000

// skippedPathSegment says whether a path segment is never listed: .git and
// node_modules, at any depth, tracked or not.
func skippedPathSegment(s string) bool { return s == ".git" || s == "node_modules" }

// listPaths is the files of root for quick open: `git ls-files` when root has
// a .git entry (a linked worktree's .git file counts, as for Git.Status), else
// a walk confined to the os.Root. Keep the signature.
func listPaths(ctx context.Context, files *Files, git *Git, root string) (PathList, error) {
	r, err := files.open(root)
	if err != nil {
		return PathList{}, err
	}
	defer func() { _ = r.Close() }()
	out := PathList{Paths: []string{}}
	seen := map[string]struct{}{}
	// add reports whether the listing can take more.
	add := func(p string) bool {
		if p == "" {
			return true
		}
		for _, seg := range strings.Split(p, "/") {
			if skippedPathSegment(seg) {
				return true
			}
		}
		if _, dup := seen[p]; dup {
			return true
		}
		if len(out.Paths) >= maxPaths {
			out.Truncated = true
			return false
		}
		seen[p] = struct{}{}
		out.Paths = append(out.Paths, p)
		return true
	}

	if _, err := r.Lstat(".git"); err == nil {
		out.Source = "git"
		o, err := git.gitCtx(ctx, root, true, pathsTimeout, pathsMaxOut, nil, nil,
			"ls-files", "--cached", "--others", "--exclude-standard", "-z")
		timedOut := false
		if err != nil {
			if code, _ := codeOf(err); code != "git.timeout" {
				return PathList{}, err
			}
			timedOut = true
		} else if o.Code != 0 {
			return PathList{}, fmt.Errorf("git ls-files: %s", failure(o))
		}
		data := o.Stdout
		if o.Capped || timedOut {
			out.Truncated = true
			// the last record may be cut mid-name: keep only whole ones
			if i := bytes.LastIndexByte(data, 0); i >= 0 {
				data = data[:i+1]
			} else {
				data = nil
			}
		}
		for _, rec := range bytes.Split(data, []byte{0}) {
			if !add(string(rec)) {
				break
			}
		}
		return out, nil
	}

	out.Source = "walk"
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil // an unreadable folder is passed over, not fatal
		}
		if ctx.Err() != nil {
			out.Truncated = true
			return fs.SkipAll
		}
		if d.IsDir() {
			if skippedPathSegment(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !add(p) {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return PathList{}, err
	}
	return out, nil
}
