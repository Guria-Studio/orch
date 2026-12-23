package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The file tree's context menu. Create, rename, duplicate, paste and move to
// the Trash are the local side's (internal/workspace/local/files_ops.go and
// trash.go); Reveal, OpenWith and Capabilities act on this Mac's Finder and
// apps, so they stay here. Every path resolves through the same os.Root as
// List/Read/Import, so nothing leaves the folder (.., an absolute path, a
// symlink out); none of them overwrites anything. A remote root
// (remote://<id>/<path>) sends Create, Rename, Duplicate, Paste and Trash to
// its server (files.*), like List and Write do; Reveal and Open With act on
// this Mac, so they refuse it (localOnly).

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
		home, err := userHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".Trash"), nil
	}
	appDirs = func() []string {
		dirs := []string{"/Applications", "/System/Applications", "/System/Applications/Utilities"}
		if home, err := userHomeDir(); err == nil {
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

// Create is bound: a new empty file or folder called name inside the folder
// rel ("" is the project's root). It fails if the name is taken, and returns
// the new path.
func (f *Files) Create(root, rel, name string, isDir bool) (string, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return "", err
	} else if remote {
		return h.Files().Create(context.Background(), p, rel, name, isDir)
	}
	return f.localFiles("").Create(context.Background(), root, rel, name, isDir)
}

// Rename is bound: rel gets newName in the same folder. It fails if that name
// is taken (changing only the case of a name is fine) and refuses the
// project's folder. Returns the new path.
func (f *Files) Rename(root, rel, newName string) (string, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return "", err
	} else if remote {
		return h.Files().Rename(context.Background(), p, rel, newName)
	}
	return f.localFiles("").Rename(context.Background(), root, rel, newName)
}

// Duplicate is bound: copies rel next to itself as "name copy.ext", then
// "name copy 2.ext"...; never overwrites. Symlinks inside a folder are left
// out and listed; a symlink itself cannot be duplicated.
func (f *Files) Duplicate(root, rel string) (CopyResult, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return CopyResult{}, err
	} else if remote {
		return h.Files().Duplicate(context.Background(), p, rel)
	}
	return f.localFiles("").Duplicate(context.Background(), root, rel)
}

// Paste is bound: copies srcRel (what Copy remembered) into the folder
// dirRel of the same project, under its own name, or "name copy.ext" if that
// is taken. A folder cannot go into itself.
func (f *Files) Paste(root, srcRel, dirRel string) (CopyResult, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return CopyResult{}, err
	} else if remote {
		return h.Files().Paste(context.Background(), p, srcRel, dirRel)
	}
	return f.localFiles("").Paste(context.Background(), root, srcRel, dirRel)
}

// Transfer is bound: moves (or, with req.Copy, copies) req.Items into req.Dir
// in one batch, on this Mac or on the server of a remote root. A name clash
// with no Resolve entry does nothing and comes back in the result (C8, C11).
func (f *Files) Transfer(root string, req workspace.TransferRequest) (workspace.TransferResult, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return workspace.TransferResult{}, err
	} else if remote {
		return h.Files().Transfer(context.Background(), p, req)
	}
	tdir, err := trashDir()
	if err != nil {
		return workspace.TransferResult{}, err
	}
	return f.localFiles(tdir).Transfer(context.Background(), root, req)
}

// Trash is bound: moves rel to the Trash (macOS: ~/.Trash, a taken name gets
// " (1)"...), so it can be put back by hand. It refuses the project's folder.
// A remote root's goes to its server's trash (FR-52), never to this Mac's.
func (f *Files) Trash(root, rel string) error {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Files().Trash(context.Background(), p, rel)
	}
	tdir, err := trashDir()
	if err != nil {
		return err
	}
	return f.localFiles(tdir).Trash(context.Background(), root, rel)
}

// localOnly refuses a remote root for an action on this Mac's disk or apps:
// the server's folder is not here, and checking its qualified root against
// this Mac's folders would only answer files.not_added.
func (f *Files) localOnly(root, action string) error {
	if !strings.HasPrefix(root, remotePrefix) {
		return nil
	}
	if _, _, _, err := f.router.folder(root); err != nil {
		return err
	}
	return fmt.Errorf("%s works on this Mac's folders only, not on a server's", action)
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
	if err := f.localOnly(root, "showing in the Finder"); err != nil {
		return err
	}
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
	if err := f.localOnly(root, "opening with an app"); err != nil {
		return err
	}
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
