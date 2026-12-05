package main

import (
	"context"
	"time"
)

// pathsTimeout bounds one Paths call; maxPaths bounds what it returns.
// Both report truncation in PathList.Truncated.
const (
	pathsTimeout = 10 * time.Second
	maxPaths     = 100_000
)

// listPaths is the files of root. This is the stub F2.2 replaces (git
// ls-files, else a walk that skips .git and node_modules): it lists the first
// level only. Keep the signature.
func listPaths(ctx context.Context, files *Files, git *Git, root string) (PathList, error) {
	entries, err := files.List(root, "")
	if err != nil {
		return PathList{}, err
	}
	out := PathList{Paths: []string{}, Source: "walk"}
	for _, e := range entries {
		if e.Dir || e.Name == "node_modules" {
			continue
		}
		if ctx.Err() != nil || len(out.Paths) >= maxPaths {
			out.Truncated = true
			break
		}
		out.Paths = append(out.Paths, e.Path)
	}
	return out, nil
}
