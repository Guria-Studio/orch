package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The file tree's context menu: create, rename, duplicate, paste and (in
// trash.go) move to the Trash. Every method resolves paths through the same
// os.Root as List/Read, so nothing leaves the folder (.., an absolute path, a
// symlink out); none of them overwrites anything.

// CleanRel is rel as a clean slash path inside the folder: no absolute path,
// no leaving it with "..". "" and "." are the folder itself, which only
// allowRoot lets through.
func CleanRel(rel string, allowRoot bool) (string, error) {
	rel = filepath.ToSlash(rel)
	if strings.ContainsRune(rel, 0) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%q is not a path inside the folder", rel)
	}
	c := path.Clean(rel) // "" -> "."
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("%q leaves the folder", rel)
	}
	if c == "." && !allowRoot {
		return "", errors.New("the project's folder itself cannot be changed")
	}
	return c, nil
}

// cleanName is a new file or folder name: not empty, one path element.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("the name is empty")
	case name == "." || name == "..":
		return "", fmt.Errorf("%q is not a valid name", name)
	case strings.ContainsAny(name, "/\\\x00"):
		return "", errors.New("a name cannot contain / or \\")
	}
	return name, nil
}

func exists(r *os.Root, p string) (bool, error) {
	_, err := r.Lstat(p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func isDirIn(r *os.Root, p string) error {
	info, err := r.Stat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", p)
	}
	return nil
}

// Create is a new empty file or folder called name inside the folder rel (""
// is the project's root). It fails if the name is taken, and returns the new
// path.
func (f Files) Create(ctx context.Context, root, rel, name string, isDir bool) (string, error) {
	dir, err := CleanRel(rel, true)
	if err != nil {
		return "", err
	}
	name, err = cleanName(name)
	if err != nil {
		return "", err
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	if err := isDirIn(r, dir); err != nil {
		return "", err
	}
	dest := path.Join(dir, name)
	if ok, err := exists(r, dest); err != nil {
		return "", err
	} else if ok {
		return "", fmt.Errorf("%s already exists", name)
	}
	if isDir {
		err = r.Mkdir(dest, 0o755)
	} else {
		var out *os.File
		if out, err = r.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
			err = out.Close()
		}
	}
	if err != nil {
		return "", err
	}
	return dest, nil
}

// Rename gives rel newName in the same folder. It fails if that name is taken
// (changing only the case of a name is fine) and refuses the project's
// folder. Returns the new path.
func (f Files) Rename(ctx context.Context, root, rel, newName string) (string, error) {
	src, err := CleanRel(rel, false)
	if err != nil {
		return "", err
	}
	newName, err = cleanName(newName)
	if err != nil {
		return "", err
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	srcInfo, err := r.Lstat(src)
	if err != nil {
		return "", err
	}
	dest := path.Join(path.Dir(src), newName)
	if dest == src {
		return src, nil
	}
	if destInfo, err := r.Lstat(dest); err == nil {
		if !os.SameFile(srcInfo, destInfo) { // same file: a case-only rename on a case-insensitive disk
			return "", fmt.Errorf("%s already exists", newName)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := r.Rename(src, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// copyName is name's nth copy: "a copy.txt", "a copy 2.txt"; a folder or a
// dotfile has no extension to keep.
func copyName(name string, isDir bool, n int) string {
	stem, ext := name, ""
	if !isDir {
		if ext = path.Ext(name); ext == name {
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	if n <= 1 {
		return stem + " copy" + ext
	}
	return fmt.Sprintf("%s copy %d%s", stem, n, ext)
}

// Duplicate copies rel next to itself as "name copy.ext", then "name copy
// 2.ext"...; never overwrites. Symlinks inside a folder are left out and
// listed; a symlink itself cannot be duplicated.
func (f Files) Duplicate(ctx context.Context, root, rel string) (workspace.CopyResult, error) {
	src, err := CleanRel(rel, false)
	if err != nil {
		return workspace.CopyResult{}, err
	}
	return f.copyInto(ctx, root, src, path.Dir(src), true)
}

// Paste copies srcRel (what Copy remembered) into the folder dirRel of the
// same project, under its own name, or "name copy.ext" if that is taken. A
// folder cannot go into itself.
func (f Files) Paste(ctx context.Context, root, srcRel, dirRel string) (workspace.CopyResult, error) {
	src, err := CleanRel(srcRel, false)
	if err != nil {
		return workspace.CopyResult{}, err
	}
	dir, err := CleanRel(dirRel, true)
	if err != nil {
		return workspace.CopyResult{}, err
	}
	return f.copyInto(ctx, root, src, dir, false)
}

func (f Files) copyInto(ctx context.Context, root, src, dir string, alwaysCopy bool) (workspace.CopyResult, error) {
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.CopyResult{}, err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(src)
	if err != nil {
		return workspace.CopyResult{}, err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return workspace.CopyResult{}, fmt.Errorf("%s is a symlink; not copied", src)
	case !info.IsDir() && !info.Mode().IsRegular():
		return workspace.CopyResult{}, fmt.Errorf("%s is not a regular file or folder", src)
	}
	if err := isDirIn(r, dir); err != nil {
		return workspace.CopyResult{}, err
	}
	if info.IsDir() && (dir == src || strings.HasPrefix(dir, src+"/")) {
		return workspace.CopyResult{}, fmt.Errorf("cannot copy %s into itself", path.Base(src))
	}
	name := path.Base(src)
	dest := path.Join(dir, name)
	use := alwaysCopy // a pasted copy keeps its name if the name is free
	if !alwaysCopy {
		taken, err := exists(r, dest)
		if err != nil {
			return workspace.CopyResult{}, err
		}
		use = taken
	}
	for n := 1; use; n++ {
		if n > 10000 {
			return workspace.CopyResult{}, fmt.Errorf("no free name for %s", name)
		}
		dest = path.Join(dir, copyName(name, info.IsDir(), n))
		taken, err := exists(r, dest)
		if err != nil {
			return workspace.CopyResult{}, err
		}
		use = taken
	}
	res := workspace.CopyResult{Path: dest}
	if info.IsDir() {
		err = copyTreeIn(r, src, dest, info.Mode(), &res.Skipped)
		for i, s := range res.Skipped {
			res.Skipped[i] = path.Join(dest, s)
		}
	} else {
		err = copyFileIn(r, src, dest, info.Mode())
	}
	if err != nil {
		return workspace.CopyResult{}, err
	}
	return res, ctx.Err()
}

// copyFileIn copies src to dest, both inside r, failing rather than overwriting.
func copyFileIn(r *os.Root, src, dest string, mode os.FileMode) error {
	in, err := r.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := r.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return r.Chmod(dest, mode.Perm())
}

// copyTreeIn copies the folder src to dest, both inside r; symlinks are left
// out and their paths, relative to src, appended to skipped.
func copyTreeIn(r *os.Root, src, dest string, mode os.FileMode, skipped *[]string) error {
	d, err := r.Open(src)
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return err
	}
	if err := r.Mkdir(dest, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		from, to := path.Join(src, e.Name()), path.Join(dest, e.Name())
		info, err := r.Lstat(from)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			*skipped = append(*skipped, e.Name())
		case info.IsDir():
			var sub []string
			err = copyTreeIn(r, from, to, info.Mode(), &sub)
			for _, s := range sub {
				*skipped = append(*skipped, path.Join(e.Name(), s))
			}
			if err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFileIn(r, from, to, info.Mode()); err != nil {
				return err
			}
		}
	}
	return r.Chmod(dest, mode.Perm()|0o700)
}
