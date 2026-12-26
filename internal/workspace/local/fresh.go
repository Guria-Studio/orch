package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The most files and folders one Fresh call looks at.
const (
	MaxFreshFiles = 32
	MaxFreshDirs  = 256
)

// freshSettle is how old a modification time must be to stand for what it was
// read with. File systems keep it in steps of up to two seconds, so a younger
// one can be shared by an edit that has not happened yet.
const freshSettle = 2 * time.Second

// freshTimeout is how long one Fresh call goes on to a next item, and
// maxFreshEntries the largest folder it lists. Variables only so tests can
// lower them.
var (
	freshTimeout    = 5 * time.Second
	maxFreshEntries = 5000
)

// Fresh says which of req's files and folders of root have another stamp than
// the one req carries, and nothing of the others. It looks at MaxFreshFiles
// files and MaxFreshDirs folders at most, files first, and starts on none after
// freshTimeout; a read already started then is not interrupted. Truncated says
// that some were not looked at, FilesSeen and DirsSeen where it stopped. Only a
// root that is not admitted fails the call: a missing item is Gone, and one
// that leaves root or cannot be read is left out.
func (f Files) Fresh(ctx context.Context, root string, req workspace.FreshRequest) (workspace.FreshResult, error) {
	ctx, cancel := context.WithTimeout(ctx, freshTimeout)
	defer cancel()
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.FreshResult{}, err
	}
	defer func() { _ = r.Close() }()

	res := workspace.FreshResult{Files: []workspace.FreshFileChange{}, Dirs: []workspace.FreshDirChange{}}
	// stop is whether item i of a list is past its cap or past the call's time.
	stop := func(i, limit int) bool {
		if i < limit && ctx.Err() == nil {
			return false
		}
		res.Truncated = true
		return true
	}
	for i, it := range req.Files {
		if stop(i, MaxFreshFiles) {
			break
		}
		res.FilesSeen++
		if c, ok := f.freshFile(r, it); ok {
			res.Files = append(res.Files, c)
		}
	}
	for i, it := range req.Dirs {
		if stop(i, MaxFreshDirs) {
			break
		}
		res.DirsSeen++
		if c, ok := f.freshDir(r, it); ok {
			res.Dirs = append(res.Dirs, c)
		}
	}
	return res, nil
}

// freshFile is what to answer for it, ok false for nothing: its stamp is the
// one sent, or it is not a file r lets be read.
func (f Files) freshFile(r *os.Root, it workspace.FreshFile) (c workspace.FreshFileChange, ok bool) {
	c.Path = it.Path
	p, err := CleanRel(it.Path, false)
	if err != nil {
		return c, false
	}
	now := f.freshNow()
	info, err := r.Stat(p)
	switch {
	case isGone(err), err == nil && info.IsDir():
		c.Gone = true
		return c, true
	case err != nil, !info.Mode().IsRegular(): // opening a pipe would wait for its writer
		return c, false
	}
	c.Stamp = freshStamp(now, info.ModTime(), "-"+strconv.FormatInt(info.Size(), 10))
	if c.Stamp == it.Stamp {
		return c, false
	}
	// The bytes are read after the stat, so an edit in between is in the
	// version, and its own stamp is answered by the next call.
	file, err := r.Open(p)
	if err != nil {
		return c, false
	}
	defer func() { _ = file.Close() }()
	c.Version, err = freshVersion(file, info.Size())
	return c, err == nil
}

// freshVersion is the version of a file that had size bytes when it was
// stat'ed, "" when it is over MaxRead. One that was over it then is not read;
// one that grew over it since is read one byte past it, to know.
func freshVersion(file io.Reader, size int64) (string, error) {
	if size > MaxRead {
		return "", nil
	}
	b, err := io.ReadAll(io.LimitReader(file, MaxRead+1))
	if err != nil || len(b) > MaxRead {
		return "", err
	}
	return FileVersion(b), nil
}

// freshDir is freshFile for a folder.
func (f Files) freshDir(r *os.Root, it workspace.FreshDir) (c workspace.FreshDirChange, ok bool) {
	c.Path = it.Path
	p, err := CleanRel(it.Path, true)
	if err != nil {
		return c, false
	}
	now := f.freshNow()
	info, err := r.Stat(p)
	switch {
	case isGone(err), err == nil && !info.IsDir():
		c.Gone = true
		return c, true
	case err != nil:
		return c, false
	}
	names, err := freshNames(r, p)
	if err != nil {
		return c, false
	}
	if len(names) > maxFreshEntries {
		c.Stamp = freshStamp(now, info.ModTime(), "")
	} else {
		sum := sha256.Sum256([]byte(strings.Join(names, "")))
		c.Stamp = hex.EncodeToString(sum[:])
	}
	return c, c.Stamp != it.Stamp
}

// freshNames is the listing of the folder p as List shows it, sorted, each
// name with its folder flag and no two listings joining to the same text (a
// name has no NUL). It stops reading at more than maxFreshEntries names.
func freshNames(r *os.Root, p string) ([]string, error) {
	dir, err := r.Open(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	items, err := dir.ReadDir(maxFreshEntries + 2) // one past the limit, and .git, which does not count
	if err != nil && !errors.Is(err, io.EOF) {     // io.EOF is an empty folder
		return nil, err
	}
	names := make([]string, 0, len(items))
	for _, it := range items {
		if it.Name() == ".git" {
			continue
		}
		kind := "\x00f"
		if it.IsDir() {
			kind = "\x00d"
		}
		names = append(names, it.Name()+kind)
	}
	slices.Sort(names)
	return names, nil
}

// freshStamp is a modification time as a stamp, in nanoseconds, with extra
// after it. It ends in "~" when mod is less than freshSettle before now, or
// ahead of it: another edit could still have that time.
func freshStamp(now, mod time.Time, extra string) string {
	s := strconv.FormatInt(mod.UnixNano(), 10) + extra
	if now.Sub(mod) < freshSettle {
		s += "~"
	}
	return s
}

// freshNow is this side's clock. It is read before an item's stat: read after
// a slow one, it could settle a time that was still young when it was read.
func (f Files) freshNow() time.Time {
	if f.opts.Clock != nil {
		return f.opts.Clock()
	}
	return time.Now()
}

// isGone is whether err says that nothing is at a path: no such entry, or one
// of its folders is a file now.
func isGone(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
