package main

import "context"

// walkEngine searches a folder that is not a git repository by walking it
// through the job's *os.Root (F3.3 fills it). It is the engine Search.Start
// picks when the root has no .git entry.
func walkEngine(ctx context.Context, job searchJob, emit func(SearchFile) bool) (string, error) {
	return "", nil
}
