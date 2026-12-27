package appupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/Guria-Studio/orch/internal/update"
)

// AppName is the bundle an archive holds and updates/<version> keeps.
const AppName = "orch.app"

const (
	// stagingPrefix names pkg/updater's folders beside the app. Another Wails
	// app beside this one uses the same names.
	stagingPrefix = "wails-update-"
	partialPrefix = "partial-"
)

var releaseName = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)

// Keep is what waits on disk: updates/<version>/orch.app, and what a download
// leaves on the way. Whoever changes it holds Lock.
type Keep struct {
	Store *Store
	// Beside is the folder of the running app.
	Beside string
	// Current is the running version.
	Current string
}

// Lock takes the updates folder for this download or clean-up; ErrBusy when
// another has it.
func (k *Keep) Lock() (func(), error) {
	dir, err := k.Store.Dir()
	if err != nil {
		return nil, err
	}
	if err := PrivateDir(dir); err != nil {
		return nil, err
	}
	return lockFile(filepath.Join(dir, "download.lock"), false)
}

// Stagings lists the wails-update-* folders beside the app.
func (k *Keep) Stagings() (map[string]bool, error) {
	entries, err := os.ReadDir(k.Beside)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), stagingPrefix) {
			out[filepath.Join(k.Beside, e.Name())] = true
		}
	}
	return out, nil
}

// RecordStaging saves the one folder that appeared since before, which is this
// download's. When several did, another app is downloading too and which is
// whose is unknown: none is recorded, so none can be deleted.
func (k *Keep) RecordStaging(before map[string]bool) error {
	now, err := k.Stagings()
	if err != nil {
		return err
	}
	var added []string
	for dir := range now {
		if !before[dir] {
			added = append(added, dir)
		}
	}
	if len(added) != 1 {
		return nil
	}
	return k.Store.Update(func(s *State) { s.Staging = added[0] })
}

// RemoveStaging deletes the recorded folder, if it still is what a download
// leaves: directly beside the app, a real folder, holding nothing else.
func (k *Keep) RemoveStaging() {
	dir := k.Store.Read().Staging
	if dir == "" {
		return
	}
	if k.ourStaging(dir) {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("appupdate: removing %s: %v", dir, err)
			return // still recorded, for the next start
		}
	}
	k.save(func(s *State) { s.Staging = "" })
}

func (k *Keep) ourStaging(dir string) bool {
	if filepath.Dir(dir) != filepath.Clean(k.Beside) || filepath.Clean(dir) != dir ||
		!strings.HasPrefix(filepath.Base(dir), stagingPrefix) {
		return false
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		switch n := e.Name(); {
		case n == ".artifact", n == "orch.zip", n == AppName, strings.HasPrefix(n, ".payload-"):
		default:
			return false
		}
	}
	return true
}

// Partial makes a new folder in updates for what is not verified yet.
func (k *Keep) Partial() (string, error) {
	dir, err := k.Store.Dir()
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(dir, partialPrefix+"*")
}

// Adopt moves the app pkg/updater unpacked into partial and removes the folder
// it was unpacked in. copyTree copies it when the two are on different
// volumes.
func (k *Keep) Adopt(ctx context.Context, unpacked, partial string, copyTree func(ctx context.Context, from, to string) error) (string, error) {
	staging := filepath.Dir(unpacked)
	info, err := os.Lstat(unpacked)
	if err != nil {
		return "", failure(ReasonDisk, err)
	}
	if filepath.Base(unpacked) != AppName || !info.IsDir() ||
		filepath.Dir(staging) != filepath.Clean(k.Beside) || !strings.HasPrefix(filepath.Base(staging), stagingPrefix) {
		return "", failure(ReasonChecksum, fmt.Errorf("%s is not an unpacked %s", unpacked, AppName))
	}
	app := filepath.Join(partial, AppName)
	err = os.Rename(unpacked, app)
	if errors.Is(err, syscall.EXDEV) {
		err = copyTree(ctx, unpacked, app)
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		} else if err != nil {
			err = failure(ReasonDisk, err)
		}
	} else if err != nil {
		err = failure(ReasonDisk, err)
	}
	// This download's own folder, recorded or not.
	if rmErr := os.RemoveAll(staging); rmErr != nil {
		log.Printf("appupdate: removing %s: %v", staging, rmErr)
	} else if k.Store.Read().Staging == staging {
		k.save(func(s *State) { s.Staging = "" })
	}
	if err != nil {
		return "", err
	}
	return app, nil
}

// Promote makes the verified partial the ready update, and only then removes
// the one it replaces.
func (k *Keep) Promote(partial string, ready ReadyUpdate) error {
	if !canonical(ready.Version) {
		return failure(ReasonChecksum, fmt.Errorf("%q is not a release version", ready.Version))
	}
	dir, err := k.Store.Dir()
	if err != nil {
		return failure(ReasonDisk, err)
	}
	old := k.Store.Read().Ready
	to := filepath.Join(dir, ready.Version)
	if err := os.RemoveAll(to); err != nil {
		return failure(ReasonDisk, err)
	}
	if err := os.Rename(partial, to); err != nil {
		return failure(ReasonDisk, err)
	}
	if err := k.Store.Update(func(s *State) { s.Ready = &ready }); err != nil {
		_ = os.RemoveAll(to)
		return failure(ReasonDisk, err)
	}
	if old != nil && old.Version != ready.Version {
		if err := os.RemoveAll(filepath.Join(dir, old.Version)); err != nil {
			log.Printf("appupdate: removing the replaced update: %v", err)
		}
	}
	return nil
}

// Ready is the app waiting to be installed: there and newer than the running
// one. It is not verified here.
func (k *Keep) Ready() (version, app string, ok bool) {
	r := k.Store.Read().Ready
	dir, err := k.Store.Dir()
	if r == nil || err != nil || !update.IsRelease(k.Current) || !update.Less(k.Current, r.Version) {
		return "", "", false
	}
	app = filepath.Join(dir, r.Version, AppName)
	for _, p := range []string{dir, filepath.Join(dir, r.Version), app} {
		if info, err := os.Lstat(p); err != nil || !info.IsDir() {
			return "", "", false
		}
	}
	return r.Version, app, true
}

// Discard removes the ready update.
func (k *Keep) Discard() error {
	dir, err := k.Store.Dir()
	if err != nil {
		return err
	}
	// Where nothing was ever kept, nothing is made.
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := k.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	// Read under the lock: a download may have replaced it.
	r := k.Store.Read().Ready
	if r == nil {
		return nil
	}
	if err := os.RemoveAll(filepath.Join(dir, r.Version)); err != nil {
		return err
	}
	return k.Store.Update(func(s *State) { s.Ready = nil })
}

// Clean removes what a crash or an installed update left: the recorded staging
// folder, partial downloads, and every version but a ready one still newer
// than the running app. Anything else there is not its to remove. It does
// nothing while a download runs, or where nothing was ever kept.
func (k *Keep) Clean() error {
	dir, err := k.Store.Dir()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := k.Lock()
	if errors.Is(err, ErrBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	return k.CleanLocked()
}

// CleanLocked is Clean for a caller that holds Lock.
func (k *Keep) CleanLocked() error {
	dir, err := k.Store.Dir()
	if err != nil {
		return err
	}
	k.RemoveStaging()
	keep, _, ok := k.Ready()
	if !ok && k.Store.Read().Ready != nil {
		k.save(func(s *State) { s.Ready = nil })
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		n := e.Name()
		if (strings.HasPrefix(n, partialPrefix) || releaseName.MatchString(n)) && (!ok || n != keep) {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, n)))
		}
	}
	return errors.Join(errs...)
}

func (k *Keep) save(fn func(*State)) {
	if err := k.Store.Update(fn); err != nil {
		log.Printf("appupdate: %v", err)
	}
}

// Has reports whether this very build is the one ready: a version built again
// has another digest.
func (k *Keep) Has(version, sha string) bool {
	v, _, ok := k.Ready()
	r := k.Store.Read().Ready
	return ok && v == version && r != nil && r.SHA256 == sha
}
