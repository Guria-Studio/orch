package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// binarySniff is how much of a side is searched for a NUL byte: the same 8 KiB
// git itself looks at to call a file binary.
const binarySniff = 8 << 10

// worktreeReadTimeout is the deadline of reading one side from a live
// worktree: opening the folder and the file, its stat and its bytes.
const worktreeReadTimeout = 10 * time.Second

// maxWorktreeReads is how many worktree reads may be outstanding at once,
// counting the ones a deadline gave up on that have not returned yet.
const maxWorktreeReads = 8

// worktreeReadChunk is how much a worktree read takes between two looks at
// its context.
const worktreeReadChunk = 64 << 10

// worktreeReads holds a slot for each worktree read running. Go cannot
// interrupt an open, stat or read(2) stuck on a dead mount: a read its
// deadline gave up on keeps its slot until it returns, so a stuck filesystem
// holds at most maxWorktreeReads goroutines and open files, and the calls
// after them time out without starting another read.
var worktreeReads = make(chan struct{}, maxWorktreeReads)

// worktreeReadContext is the context a worktree read runs under; a test swaps
// it for one it cancels itself.
var worktreeReadContext = func() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), worktreeReadTimeout)
}

// readWorktree is the read worktreeSide runs; a test swaps it for one that
// blocks.
var readWorktree = (*GitService).readWorktreeFile

// statWorktreeFile is the stat of an opened worktree file; a test swaps it
// for one that fails.
var statWorktreeFile = (*os.File).Stat

// taskDiffSides reads e's two sides: the merge-base's and the task's (the
// worktree's file when src is live, head's otherwise). TaskDiffFile has
// already checked src and that mergeBase and head are full shas; they are
// checked again here, so a caller that skips it still cannot pass an option.
//
// Each side is read through git's MaxOut at MaxRead+1 bytes, or through the
// worktree's os.Root at the same size, so a side over MaxRead is TooLarge
// and a NUL byte in its first 8 KiB makes it Binary. Neither ships text.
// Every refusal is coded (git.*, desktop/frontend/src/i18n/parts/taskdiff.ts).
func (g *GitService) taskDiffSides(ctx context.Context, projectRoot string, src workspace.TaskSource, e workspace.TaskDiffEntry, mergeBase, head string) (workspace.TaskDiffSides, error) {
	live := src.Kind == "worktree"
	if err := checkDiffShas(src, mergeBase, head); err != nil {
		return workspace.TaskDiffSides{}, err
	}
	if !live && src.Kind != "branch" && src.Kind != "remote" {
		return workspace.TaskDiffSides{}, codedErr("git.bad_source", "a task diff has nothing to read from a source of kind "+strconv.Quote(src.Kind), "kind", src.Kind)
	}
	if e.Status != "A" && e.Status != "M" && e.Status != "D" && e.Status != "R" {
		return workspace.TaskDiffSides{}, codedErr("git.bad_status", strconv.Quote(e.Status)+" is not a change status", "status", e.Status)
	}
	path, err := diffPath(e.Path)
	if err != nil {
		return workspace.TaskDiffSides{}, err
	}
	oldPath := path
	if e.Status == "R" && e.OldPath != "" {
		if oldPath, err = diffPath(e.OldPath); err != nil {
			return workspace.TaskDiffSides{}, err
		}
	}

	var sides workspace.TaskDiffSides
	gitDir := projectRoot
	if live {
		gitDir = src.Root
	}
	if e.Status == "A" {
		sides.Base = workspace.DiffSide{Missing: true}
	} else if sides.Base, err = g.gitSide(ctx, gitDir, mergeBase, oldPath); err != nil {
		return workspace.TaskDiffSides{}, err
	}
	switch {
	case e.Status == "D":
		sides.Head = workspace.DiffSide{Missing: true}
	case live:
		sides.Head, err = g.worktreeSide(ctx, src.Root, path)
	default:
		sides.Head, err = g.gitSide(ctx, gitDir, head, path)
	}
	if err != nil {
		return workspace.TaskDiffSides{}, err
	}
	return sides, nil
}

// diffPath is gitRelPath with its refusal coded.
func diffPath(rel string) (string, error) {
	c, err := gitRelPath(rel)
	if err != nil {
		return "", codedErr("git.bad_path", strconv.Quote(rel)+" is not a file the task diff can show: "+err.Error(), "path", rel)
	}
	return c, nil
}

// gitSide is the file rel at commit sha, as `git show --no-textconv` prints
// it, kept up to MaxRead+1 bytes under gitReadTimeout.
func (g *GitService) gitSide(ctx context.Context, dir, sha, rel string) (workspace.DiffSide, error) {
	o, err := g.git(ctx, dir, true, gitReadTimeout, MaxRead+1, nil, "show", "--no-textconv", sha+":"+rel)
	if err != nil {
		return workspace.DiffSide{}, err
	}
	if !o.Capped && o.Code != 0 {
		return workspace.DiffSide{}, codedErr("git.show_failed", "git could not read "+rel+" at "+sha+": "+failure(o), "path", rel, "commit", sha)
	}
	return sideOf(o.Stdout, o.Capped), nil
}

// worktreeSide is the file rel of the worktree at root, read by readWorktree
// on its own goroutine under worktreeReadContext: the method returns at the
// deadline whether or not the read has, and the read gets the same context,
// so it stops at the next point it can look. The read waits for a slot of
// worktreeReads first, and holds it until it returns.
func (g *GitService) worktreeSide(ctx context.Context, root, rel string) (workspace.DiffSide, error) {
	wctx, cancel := worktreeReadContext()
	defer cancel()
	select {
	case worktreeReads <- struct{}{}:
	case <-wctx.Done():
		return workspace.DiffSide{}, errReadTimeout(rel)
	}
	type result struct {
		side workspace.DiffSide
		err  error
	}
	done := make(chan result, 1)
	read := readWorktree
	go func() {
		defer func() { <-worktreeReads }()
		side, err := read(g, wctx, root, rel)
		done <- result{side, err}
	}()
	select {
	case r := <-done:
		// A read that stopped on its context's end is the timeout, however
		// it worded it (admit's Roots may hand back the context's own
		// error): when it returns as the deadline passes, both cases are
		// ready and select may take this one.
		if cerr := wctx.Err(); cerr != nil && errors.Is(r.err, cerr) {
			return workspace.DiffSide{}, errReadTimeout(rel)
		}
		return r.side, r.err
	case <-wctx.Done():
		return workspace.DiffSide{}, errReadTimeout(rel)
	case <-ctx.Done():
		return workspace.DiffSide{}, errReadTimeout(rel)
	}
}

// readWorktreeFile reads rel through the worktree's os.Root, so a path, or a
// symlink on it, that leaves the worktree is refused. A file that is no
// longer there is Missing, not an error: the list is a moment old. A file
// over MaxRead is read only as far as the binary sniff. ctx is looked at
// between steps and between chunks; a read(2) already stuck is not
// interrupted (worktreeSide bounds those).
func (g *GitService) readWorktreeFile(ctx context.Context, root, rel string) (workspace.DiffSide, error) {
	if ctx.Err() != nil {
		return workspace.DiffSide{}, errReadTimeout(rel)
	}
	r, err := g.admit(ctx, root)
	if err != nil {
		return workspace.DiffSide{}, err
	}
	defer func() { _ = r.Close() }()
	// O_NONBLOCK: opening a FIFO for reading would wait for a writer for ever;
	// this way it opens at once and the regular-file check refuses it.
	f, err := r.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return workspace.DiffSide{Missing: true}, nil
	}
	if err != nil {
		if leavesRoot(r, rel) {
			return workspace.DiffSide{}, codedErr("git.outside_worktree", rel+" leads outside the task's worktree", "path", rel)
		}
		return workspace.DiffSide{}, errReadFailed(rel, err)
	}
	defer func() { _ = f.Close() }()
	if ctx.Err() != nil {
		return workspace.DiffSide{}, errReadTimeout(rel)
	}
	fi, err := statWorktreeFile(f)
	if err != nil {
		return workspace.DiffSide{}, errReadFailed(rel, err)
	}
	if !fi.Mode().IsRegular() {
		return workspace.DiffSide{}, codedErr("git.not_regular", rel+" is not a regular file", "path", rel)
	}
	limit, tooLarge := MaxRead+1, fi.Size() > MaxRead
	if tooLarge {
		limit = binarySniff
	}
	b, err := readChunked(ctx, f, limit)
	if ctx.Err() != nil {
		return workspace.DiffSide{}, errReadTimeout(rel)
	}
	if err != nil {
		return workspace.DiffSide{}, errReadFailed(rel, err)
	}
	return sideOf(b, tooLarge), nil
}

// readChunked is up to limit bytes of r, read a chunk at a time while ctx
// lasts.
func readChunked(ctx context.Context, r io.Reader, limit int) ([]byte, error) {
	lr := io.LimitReader(r, int64(limit))
	b := make([]byte, 0, min(limit, worktreeReadChunk))
	chunk := make([]byte, worktreeReadChunk)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := lr.Read(chunk)
		b = append(b, chunk[:n]...)
		if errors.Is(err, io.EOF) {
			return b, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// leavesRoot says whether a failed open of rel was os.Root refusing a way
// out: a folder on the way resolves outside r, or rel itself is a symlink
// that did not open (one to a missing file is Missing before this). Only the
// message depends on it; the refusal is os.Root's.
func leavesRoot(r *os.Root, rel string) bool {
	if containedIn(r, rel) != nil {
		return true
	}
	fi, err := r.Lstat(rel)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func errReadTimeout(rel string) error {
	return codedErr("git.read_timeout", "reading "+rel+" from the task's worktree took too long", "path", rel)
}

// errReadFailed is git.read_failed for rel, keeping cause for errors.Is and
// the English text; the page gets the code and params only.
func errReadFailed(rel string, cause error) error {
	c := workspace.NewCoded("git.read_failed", fmt.Sprintf("%s could not be read from the task's worktree: %v", rel, cause), "path", rel)
	return &causedCoded{Coded: c, cause: cause}
}

// causedCoded is a *workspace.Coded that also unwraps to the error behind it. Its text
// is the Coded's, so codeOf still reads the code, and it marshals as the
// Coded's fields alone ({"code", "params"}), as Wails sends an error.
type causedCoded struct {
	*workspace.Coded
	cause error
}

func (e *causedCoded) Unwrap() []error { return []error{e.Coded, e.cause} }

// sideOf classifies b, the first bytes of a side: capped says more followed.
// Binary and TooLarge are worked out apart, so a large binary is both; text
// ships only when the side is neither.
func sideOf(b []byte, capped bool) workspace.DiffSide {
	sniff := b[:min(len(b), binarySniff)]
	side := workspace.DiffSide{
		Binary:   bytes.IndexByte(sniff, 0) >= 0,
		TooLarge: capped || len(b) > MaxRead,
	}
	if side.Binary || side.TooLarge {
		return side
	}
	side.Text = string(b)
	return side
}
