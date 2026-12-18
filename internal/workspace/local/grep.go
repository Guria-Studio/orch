package local

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
)

// searchMaxOut is how much of git grep's output one search reads (arch 001,
// Named caps). A var only so a test can reach it without 32 MiB of matches.
var searchMaxOut = 32 << 20

// grepEngine searches a git working tree with `git grep`. It is the engine
// Search.Start picks when the root has a .git entry. The query goes to git on
// stdin (-f-), never as an argument, so a query like "-p" is data.
func grepEngine(ctx context.Context, job searchJob, emit func(SearchFile) bool) (string, error) {
	args := []string{"grep", "--null", "--line-number", "--full-name", "--no-column", "--no-color", "-I", "--untracked", "--fixed-strings"}
	if !job.MatchCase {
		args = append(args, "--ignore-case")
	}
	args = append(args, "-f-", "--")

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	p := &grepParser{job: job, emit: emit, stop: cancel}
	out, err := job.Git.gitCtx(ctx, job.Path, true, searchTimeout, searchMaxOut, []byte(job.Query+"\n"), p.feed, args...)
	if err != nil {
		if ctx.Err() != nil {
			return "", nil // cancelled or stopped before git answered
		}
		return "", err
	}
	if !p.stopped {
		p.flush()
	}
	switch {
	case p.stopped, ctx.Err() != nil:
		return "", nil // the search was ended on purpose; the caller knows why
	case out.Capped:
		return "output", nil
	case out.Code == 0 || out.Code == 1: // 1: no match
		return "", nil
	}
	return "", errors.New(failure(out))
}

// grepParser turns git grep's stream (path NUL line NUL text, one per line)
// into SearchFiles: consecutive lines of one file make one.
type grepParser struct {
	job     searchJob
	emit    func(SearchFile) bool
	stop    context.CancelFunc
	buf     []byte // a line still being received
	cur     SearchFile
	skip    bool // cur's path is dropped: its lines are ignored
	stopped bool
}

// feed receives a chunk of stdout; the slice is only valid during the call.
func (p *grepParser) feed(chunk []byte) {
	if p.stopped {
		return
	}
	p.buf = append(p.buf, chunk...)
	for !p.stopped {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			return
		}
		p.line(p.buf[:i])
		p.buf = p.buf[i+1:]
	}
}

// line handles one "path NUL line NUL text".
func (p *grepParser) line(b []byte) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return
	}
	path, rest := string(b[:i]), b[i+1:]
	j := bytes.IndexAny(rest, "\x00:")
	if j < 0 {
		return
	}
	no, err := strconv.Atoi(string(rest[:j]))
	if err != nil {
		return
	}
	text := strings.TrimSuffix(strings.ToValidUTF8(string(rest[j+1:]), "�"), "\r")

	if path != p.cur.Path {
		p.flush()
		if p.stopped {
			return
		}
		p.cur = SearchFile{Path: path}
		p.skip = !p.allowed(path)
	}
	if p.skip {
		return
	}
	snip, col, ranges := snippet(text, p.job.Query, p.job.MatchCase)
	p.cur.Matches = append(p.cur.Matches, SearchMatch{Line: no, Column: col, Text: snip, Ranges: ranges})
}

// allowed is false for what a search never shows: anything under .git or
// node_modules, and a file the editor would not open (git has no size filter).
func (p *grepParser) allowed(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if seg == ".git" || seg == "node_modules" {
			return false
		}
	}
	info, err := p.job.Root.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() <= MaxRead
}

// flush emits the file being collected, if it has matches; a false from emit
// stops git.
func (p *grepParser) flush() {
	f := p.cur
	p.cur, p.skip = SearchFile{}, false
	if len(f.Matches) == 0 {
		return
	}
	if !p.emit(f) {
		p.stopped = true
		p.stop()
	}
}
