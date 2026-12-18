package local

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"runtime"
	"strings"
	"sync"
	"unicode"
)

// walkProbe is how much of the start of a file is looked at for a NUL byte:
// the editor's rule for "this is not text" (files.go, git.go).
const walkProbe = 8 << 10

// walkReaders is the size of the reader pool: min(8, GOMAXPROCS).
func walkReaders() int {
	return max(1, min(8, runtime.GOMAXPROCS(0)))
}

// walkEngine searches a folder that is not a git repository by walking it
// through the job's *os.Root. It never leaves the root (the root refuses a path
// that escapes it, and a symlink is not followed at all), skips .git and
// node_modules, and reads only regular text files of at most MaxRead bytes.
// Results arrive in any order; emit is called from this goroutine only.
func walkEngine(ctx context.Context, job searchJob, emit func(SearchFile) bool) (string, error) {
	if job.Query == "" || job.Root == nil {
		return "", nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	paths := make(chan string)
	found := make(chan SearchFile)

	walkDone := make(chan struct{})
	go func() {
		defer close(walkDone)
		defer close(paths)
		// Its only error is ctx's, which the caller already sees.
		_ = fs.WalkDir(job.Root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				// An unreadable entry is skipped, not fatal for the search.
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != "." && (d.Name() == ".git" || d.Name() == "node_modules") {
					return fs.SkipDir
				}
				return nil
			}
			if d.Name() == ".git" || !d.Type().IsRegular() {
				return nil // a symlink, a socket, a device, a .git file
			}
			select {
			case paths <- p:
			case <-ctx.Done():
				return ctx.Err()
			}
			return nil
		})
	}()

	var readers sync.WaitGroup
	for range walkReaders() {
		readers.Add(1)
		go func() {
			defer readers.Done()
			q := []rune(job.Query)
			for p := range paths {
				if ctx.Err() != nil {
					continue // drain so the walker is never stuck on send
				}
				f, ok := searchWalkFile(job, p, q)
				if !ok {
					continue
				}
				select {
				case found <- f:
				case <-ctx.Done():
				}
			}
		}()
	}
	go func() {
		readers.Wait()
		close(found)
	}()

	stopped := false
	for f := range found {
		if stopped || ctx.Err() != nil {
			continue
		}
		if !emit(f) {
			stopped = true
			cancel()
		}
	}
	<-walkDone
	return "", nil
}

// searchWalkFile reads p through the root and returns its matching lines.
func searchWalkFile(job searchJob, p string, q []rune) (SearchFile, bool) {
	f, err := job.Root.Open(p)
	if err != nil {
		return SearchFile{}, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxRead {
		return SearchFile{}, false
	}
	// One byte more than the cap catches a file that grew since the Stat.
	data, err := io.ReadAll(io.LimitReader(f, MaxRead+1))
	if err != nil || len(data) > MaxRead {
		return SearchFile{}, false
	}
	if bytes.IndexByte(data[:min(len(data), walkProbe)], 0) >= 0 {
		return SearchFile{}, false
	}

	var matches []SearchMatch
	for n, rest := 1, data; len(rest) > 0; n++ {
		var line []byte
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i], rest[i+1:]
		} else {
			line, rest = rest, nil
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if !lineMatches(string(line), job.Query, q, job.MatchCase) {
			continue
		}
		text, col, ranges := snippet(string(line), job.Query, job.MatchCase)
		matches = append(matches, SearchMatch{Line: n, Column: col, Text: text, Ranges: ranges})
	}
	if len(matches) == 0 {
		return SearchFile{}, false
	}
	return SearchFile{Path: p, Matches: matches}, true
}

// lineMatches reports whether line contains the literal query. Without
// matchCase runes are compared under unicode.SimpleFold.
func lineMatches(line, query string, q []rune, matchCase bool) bool {
	if matchCase {
		return strings.Contains(line, query)
	}
	lr := []rune(line)
	for i := 0; i+len(q) <= len(lr); i++ {
		ok := true
		for j, r := range q {
			if !foldEqual(lr[i+j], r) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// foldEqual is a == b under simple case folding.
func foldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}
