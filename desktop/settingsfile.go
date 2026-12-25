package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// How the app's own files are written, and what happens to a settings file it
// cannot read: nothing overwrites it, it is renamed out of the way and the
// window says where it went.

// maxLinks bounds a chain of symlinks, as the kernel does.
const maxLinks = 40

// refusedSettings holds the paths of the settings files that did not load at
// startup and could not be moved aside; saveSettings writes none of them until
// the process ends. It is not lifted when the file loads again (permissions
// fixed, disk freed, repaired by hand): the app is still running on the empty
// settings it started with, which would replace the good file.
var refusedSettings sync.Map

// linkTarget is the file path names: path itself, or where its chain of
// symlinks ends, even when nothing is there yet.
func linkTarget(path string) (string, error) {
	for range maxLinks {
		fi, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		to, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(to) {
			// Relative to the folder the link is really in.
			dir, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", err
			}
			to = filepath.Join(dir, to)
		}
		path = to
	}
	return "", fmt.Errorf("%s: too many symlinks", path)
}

// writeFileAtomic replaces path with b, mode 0600, so that a write cut short
// leaves the previous file and never a partial one. A symlink stays a link:
// its target is what gets replaced. The temporary file is made in the
// target's folder, so the rename cannot cross a filesystem.
func writeFileAtomic(path string, b []byte) error {
	target, err := linkTarget(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+"-*")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return err
	}
	committed = true
	// The new file is in place: a folder that cannot be synced is no failure.
	if d, err := os.Open(dir); err == nil { // #nosec G304 -- the folder just written to
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// setAside renames the file at path (a symlink's target, when it is one) to
// <name>.broken-<UTC time> beside it, adding -2, -3… rather than replace a
// file, and returns the new path.
func setAside(path string, now time.Time) (string, error) {
	target, err := linkTarget(path)
	if err != nil {
		return "", err
	}
	base := target + ".broken-" + now.UTC().Format("20060102T150405Z")
	name := base
	for n := 2; ; n++ {
		// Taking the name first: a rename alone would replace what is there.
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- beside the app's own file
		if errors.Is(err, fs.ErrExist) {
			name = base + "-" + strconv.Itoa(n)
			continue
		}
		if err != nil {
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", errors.Join(err, os.Remove(name))
		}
		if err := os.Rename(target, name); err != nil {
			return "", errors.Join(err, os.Remove(name))
		}
		return name, nil
	}
}

// SettingsNotice says that the settings did not load at this start: all empty
// when they did. MovedTo is where the unreadable file is now; it is empty,
// with Error set, when it could not be moved.
type SettingsNotice struct {
	Path    string `json:"path"`
	MovedTo string `json:"movedTo"`
	Error   string `json:"error"`
}

// asideSettings moves the settings file out of the way when loadErr, the
// error of loading it at startup, is not nil, and keeps what to tell the
// window. main calls it after application.New: a second launch of the app
// ends there, and must not touch the running one's file.
func (p *Projects) asideSettings(loadErr error, now time.Time) {
	if loadErr == nil {
		return
	}
	// The cause alone: what loadSettings says around it names the file and
	// advises deleting it, which after a move would be the new one.
	cause := errors.Unwrap(loadErr)
	if cause == nil {
		cause = loadErr
	}
	notice := SettingsNotice{Path: p.path, Error: cause.Error()}
	moved, err := setAside(p.path, now)
	if err != nil {
		log.Printf("orch-desktop: moving the settings file aside: %v", err)
		notice.Error = errors.Join(cause, err).Error()
		refusedSettings.Store(p.path, true)
	} else {
		log.Printf("orch-desktop: the unreadable settings file is now %s", moved)
		notice.MovedTo = moved
	}
	p.mu.Lock()
	p.notice = notice
	p.mu.Unlock()
}

// SettingsNotice is bound: the window shows it once, at start.
func (p *Projects) SettingsNotice() SettingsNotice {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.notice
}
