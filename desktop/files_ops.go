package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// The file tree's context menu: create, rename, duplicate, paste, move to the
// Trash, reveal and open with. Every method resolves paths through the same
// os.Root as List/Read/Import, so nothing leaves the folder (.., an absolute
// path, a symlink out); none of them overwrites anything.

// CopyResult is where a duplicate or a paste landed.
type CopyResult struct {
	Path    string   `json:"path"`              // relative to the folder
	Skipped []string `json:"skipped,omitempty"` // symlinks inside a copied folder, left out
}

// OpenApp is an app the tree's "Open in..." menu offers.
type OpenApp struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Caps is what this OS can do for the tree's menu.
type Caps struct {
	Reveal bool      `json:"reveal"` // show in the Finder
	Trash  bool      `json:"trash"`  // move to the Trash
	Apps   []OpenApp `json:"apps"`   // only the ones installed
}

// openers are the apps OpenWith knows, by id. "" for app is the system's
// default handler; dir means the app is given the file's folder.
var openers = []struct {
	id, label, app string
	dir            bool
}{
	{"default", "Default app", "", false},
	{"terminal", "Terminal", "Terminal", true},
	{"vscode", "Visual Studio Code", "Visual Studio Code", false},
}

// Seams for the tests: where the Trash is, which folders hold apps, and how a
// command is run (always an argv, never a shell string).
var (
	trashDir = func() (string, error) {
		if runtime.GOOS != "darwin" {
			return "", errors.New("moving to the Trash is only supported on macOS")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".Trash"), nil
	}
	appDirs = func() []string {
		dirs := []string{"/Applications", "/System/Applications", "/System/Applications/Utilities"}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, "Applications"))
		}
		return dirs
	}
	runCommand = func(name string, args ...string) error {
		return exec.Command(name, args...).Run() // #nosec G204 -- fixed binary, the path is one argv element
	}
)

func appInstalled(app string) bool {
	for _, d := range appDirs() {
		if _, err := os.Stat(filepath.Join(d, app+".app")); err == nil {
			return true
		}
	}
	return false
}

// Capabilities is bound: what the context menu can offer here.
func (f *Files) Capabilities() Caps {
	c := Caps{Apps: []OpenApp{}}
	if runtime.GOOS != "darwin" {
		return c
	}
	c.Reveal = true
	_, err := trashDir()
	c.Trash = err == nil
	for _, o := range openers {
		if o.app == "" || appInstalled(o.app) {
			c.Apps = append(c.Apps, OpenApp{ID: o.id, Label: o.label})
		}
	}
	return c
}

// cleanRel is rel as a clean slash path inside the folder: no absolute path,
// no leaving it with "..". "" and "." are the folder itself, which only
// allowRoot lets through.
func cleanRel(rel string, allowRoot bool) (string, error) {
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

// Create is bound: a new empty file or folder called name inside the folder
// rel ("" is the project's root). It fails if the name is taken, and returns
// the new path.
func (f *Files) Create(root, rel, name string, isDir bool) (string, error) {
	dir, err := cleanRel(rel, true)
	if err != nil {
		return "", err
	}
	name, err = cleanName(name)
	if err != nil {
		return "", err
	}
	r, err := f.open(root)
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

// Rename is bound: rel gets newName in the same folder. It fails if that name
// is taken (changing only the case of a name is fine) and refuses the
// project's folder. Returns the new path.
func (f *Files) Rename(root, rel, newName string) (string, error) {
	src, err := cleanRel(rel, false)
	if err != nil {
		return "", err
	}
	newName, err = cleanName(newName)
	if err != nil {
		return "", err
	}
	r, err := f.open(root)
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

// Duplicate is bound: copies rel next to itself as "name copy.ext", then
// "name copy 2.ext"...; never overwrites. Symlinks inside a folder are left
// out and listed; a symlink itself cannot be duplicated.
func (f *Files) Duplicate(root, rel string) (CopyResult, error) {
	src, err := cleanRel(rel, false)
	if err != nil {
		return CopyResult{}, err
	}
	return f.copyInto(root, src, path.Dir(src), true)
}

// Paste is bound: copies srcRel (what Copy remembered) into the folder
// dirRel of the same project, under its own name, or "name copy.ext" if that
// is taken. A folder cannot go into itself.
func (f *Files) Paste(root, srcRel, dirRel string) (CopyResult, error) {
	src, err := cleanRel(srcRel, false)
	if err != nil {
		return CopyResult{}, err
	}
	dir, err := cleanRel(dirRel, true)
	if err != nil {
		return CopyResult{}, err
	}
	return f.copyInto(root, src, dir, false)
}

func (f *Files) copyInto(root, src, dir string, alwaysCopy bool) (CopyResult, error) {
	r, err := f.open(root)
	if err != nil {
		return CopyResult{}, err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(src)
	if err != nil {
		return CopyResult{}, err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return CopyResult{}, fmt.Errorf("%s is a symlink; not copied", src)
	case !info.IsDir() && !info.Mode().IsRegular():
		return CopyResult{}, fmt.Errorf("%s is not a regular file or folder", src)
	}
	if err := isDirIn(r, dir); err != nil {
		return CopyResult{}, err
	}
	if info.IsDir() && (dir == src || strings.HasPrefix(dir, src+"/")) {
		return CopyResult{}, fmt.Errorf("cannot copy %s into itself", path.Base(src))
	}
	name := path.Base(src)
	dest := path.Join(dir, name)
	use := alwaysCopy // a pasted copy keeps its name if the name is free
	if !alwaysCopy {
		taken, err := exists(r, dest)
		if err != nil {
			return CopyResult{}, err
		}
		use = taken
	}
	for n := 1; use; n++ {
		if n > 10000 {
			return CopyResult{}, fmt.Errorf("no free name for %s", name)
		}
		dest = path.Join(dir, copyName(name, info.IsDir(), n))
		taken, err := exists(r, dest)
		if err != nil {
			return CopyResult{}, err
		}
		use = taken
	}
	res := CopyResult{Path: dest}
	if info.IsDir() {
		err = copyTreeIn(r, src, dest, info.Mode(), &res.Skipped)
		for i, s := range res.Skipped {
			res.Skipped[i] = path.Join(dest, s)
		}
	} else {
		err = copyFileIn(r, src, dest, info.Mode())
	}
	if err != nil {
		return CopyResult{}, err
	}
	return res, nil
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

// Trash is bound: moves rel to the Trash (macOS: ~/.Trash, a taken name gets
// " (1)"...), so it can be put back by hand. It refuses the project's folder.
// ponytail: a plain rename, so no "Put Back" in the Finder and a project on
// another volume than the home folder is refused; NSFileManager's trashItem
// (cgo) would fix both.
func (f *Files) Trash(root, rel string) error {
	src, err := cleanRel(rel, false)
	if err != nil {
		return err
	}
	r, err := f.open(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(src)
	if err != nil {
		return err
	}
	tdir, err := trashDir()
	if err != nil {
		return err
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
		return nil
	}
	return fmt.Errorf("no free name in the Trash for %s", name)
}

// abs is rel's absolute path once it is known to resolve inside root.
func (f *Files) abs(root, rel string) (string, error) {
	c, err := cleanRel(rel, true)
	if err != nil {
		return "", err
	}
	r, err := f.open(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	if _, err := r.Lstat(c); err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(c)), nil
}

// Reveal is bound: shows rel ("" is the folder) in the Finder.
func (f *Files) Reveal(root, rel string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("showing in the Finder is only supported on macOS")
	}
	p, err := f.abs(root, rel)
	if err != nil {
		return err
	}
	return runCommand("open", "-R", p)
}

// OpenWith is bound: opens rel with one of the apps Capabilities lists
// ("default" is the system's handler for it). A terminal is opened on the
// file's folder.
func (f *Files) OpenWith(root, rel, app string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("opening with an app is only supported on macOS")
	}
	p, err := f.abs(root, rel)
	if err != nil {
		return err
	}
	for _, o := range openers {
		if o.id != app {
			continue
		}
		if o.app == "" {
			return runCommand("open", p)
		}
		if !appInstalled(o.app) {
			return fmt.Errorf("%s is not installed", o.label)
		}
		if info, err := os.Stat(p); o.dir && err == nil && !info.IsDir() {
			p = filepath.Dir(p)
		}
		return runCommand("open", "-a", o.app, p)
	}
	return fmt.Errorf("unknown app %q", app)
}
