package main

import "context"

// grepEngine searches a git working tree with `git grep` (F3.2 fills it). It
// is the engine Search.Start picks when the root has a .git entry.
func grepEngine(ctx context.Context, job searchJob, emit func(SearchFile) bool) (string, error) {
	return "", nil
}
