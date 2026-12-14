package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Trash moves rel to Options.TrashDir (the Mac passes ~/.Trash; a taken name
// gets " (1)"...), so it can be put back by hand. It refuses the project's
// folder, and a host with no TrashDir cannot trash at all.
// ponytail: a plain rename, so no "Put Back" in the Finder and a project on
// another volume than the home folder is refused; NSFileManager's trashItem
// (cgo) would fix both.
func (f Files) Trash(ctx context.Context, root, rel string) error {
	src, err := CleanRel(rel, false)
	if err != nil {
		return err
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(src)
	if err != nil {
		return err
	}
	tdir := f.opts.TrashDir
	if tdir == "" {
		return errors.New("moving to the Trash is not supported here")
	}
	if err := os.MkdirAll(tdir, 0o700); err != nil {
		return err
	}
	// The parent resolved through the Root above; resolve it again for the
	// absolute rename so a swapped symlink cannot point it elsewhere.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realParent, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(path.Dir(src))))
	if err != nil {
		return err
	}
	if p, err := filepath.Rel(realRoot, realParent); err != nil || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the folder", rel)
	}
	from := filepath.Join(realParent, path.Base(src))
	name := path.Base(src)
	stem, ext := name, ""
	if !info.IsDir() {
		if ext = filepath.Ext(name); ext == name {
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	for i := 0; i < 10000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		to := filepath.Join(tdir, cand)
		if _, err := os.Lstat(to); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(from, to); err != nil {
			if errors.Is(err, syscall.EXDEV) {
				return errors.New("cannot move to the Trash: the project is on another volume than your home folder")
			}
			return err
		}
		return ctx.Err()
	}
	return fmt.Errorf("no free name in the Trash for %s", name)
}
