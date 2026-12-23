package daemon

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Version GC of ~/.orch/bin (arch 002, C4 *Version GC*, D9, D11, FR-13,
// NFR-12). Once per daemon, after the HELLO of a client of its own build,
// the daemon keeps its own install key, the one installed before it and
// current's target, and deletes every other ~/.orch/bin/<key> that no
// running process uses, plus stray .install.* directories an install left
// (nothing written to them for installGrace: another Mac may be installing).
//
// Everything goes through ~/.orch/bin opened as an os.Root: a name is never
// resolved outside it, a symlink is removed as a link and never followed,
// and nothing outside the directory is touched.

// currentLink is the name of the link to the newest install in ~/.orch/bin.
const currentLink = "current"

// installPrefix starts the name of an install's temporary directory
// (sshx.InstallScript's mktemp -d ~/.orch/bin/.install.XXXXXX).
const installPrefix = ".install."

// installGrace is how long nothing must have been written to an install's
// temporary directory before the GC takes it for a stray one. An install
// writes all the time it is alive, except while a stalled connection holds
// its upload back.
const installGrace = 15 * time.Minute

// versionGC runs the version GC at most once for a daemon.
type versionGC struct {
	once sync.Once
	mu   sync.Mutex
	done chan struct{} // closed when the run ends; nil until it starts
	// exes lists the executables running processes run from; nil is
	// runningExes (procexe_<os>.go). Tests set it before serving.
	exes func() ([]string, error)
}

// trigger starts run in the background the first time it is called; later
// calls do nothing.
func (g *versionGC) trigger(run func()) {
	g.once.Do(func() {
		done := make(chan struct{})
		g.mu.Lock()
		g.done = done
		g.mu.Unlock()
		go func() {
			defer close(done)
			run()
		}()
	})
}

// finished is closed once the run ended; it is nil while none started.
func (g *versionGC) finished() <-chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.done
}

// maybeCollectVersions starts the version GC when clientBuild is the
// daemon's own build. A daemon that does not know its install key (Build
// "") never collects: it cannot tell which version is its own.
func (d *Daemon) maybeCollectVersions(clientBuild string) {
	if d.opts.Build == "" || clientBuild != d.opts.Build {
		return
	}
	d.gc.trigger(func() {
		exes := d.gc.exes
		if exes == nil {
			exes = runningExes
		}
		bin := filepath.Join(d.home, ".orch", "bin")
		if err := collectVersions(bin, d.opts.Build, exes, d.logf); err != nil {
			d.logf("version GC: %v", err)
		}
	})
}

// collectVersions deletes from bin every install key other than own, the
// previous one (previousKey) and current's target, and every stray
// .install.* entry (one that is not installInProgress), sparing any a running
// process (exes) runs from. A bin that does not exist is nothing to do. When
// exes fails nothing is deleted. Entries it does not recognise (dot-files
// other than .install.*, such as the install's .current.<pid> link) are left
// alone.
func collectVersions(bin, own string, exes func() ([]string, error), logf func(string, ...any)) error {
	named, err := os.Lstat(bin)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !named.IsDir() {
		return fmt.Errorf("%s is not a real directory; leaving it", bin)
	}
	root, err := os.OpenRoot(bin)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // read-only use of the handle
	if opened, err := root.Stat("."); err != nil {
		return err
	} else if !os.SameFile(named, opened) {
		return fmt.Errorf("%s changed while it was opened; leaving it", bin)
	}

	entries, err := readRootDir(root)
	if err != nil {
		return err
	}
	keep := map[string]bool{currentLink: true}
	if own != "" {
		keep[own] = true
	}
	if target, ok := currentTarget(root, bin); ok {
		keep[target] = true
	}
	if prev, ok := previousKey(root, entries, own); ok {
		keep[prev] = true
	}

	var doomed []string
	for _, fi := range entries {
		name := fi.Name()
		switch {
		case keep[name]:
		case strings.HasPrefix(name, installPrefix):
			if installInProgress(root, fi, time.Now()) {
				logf("version GC: keeping %s: an install may still be writing it", name)
				continue
			}
			doomed = append(doomed, name)
		case strings.HasPrefix(name, "."):
		default:
			doomed = append(doomed, name)
		}
	}
	if len(doomed) == 0 {
		return nil
	}

	paths, err := exes()
	if err != nil {
		return fmt.Errorf("listing running processes: %w; deleting nothing", err)
	}
	inUse := keysInUse(bin, paths)
	var errs []error
	for _, name := range doomed {
		if inUse[name] {
			logf("version GC: keeping %s: a running process uses it", name)
			continue
		}
		if err := removeEntry(root, name); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", filepath.Join(bin, name), err))
			continue
		}
		logf("version GC: removed %s", filepath.Join(bin, name))
	}
	return errors.Join(errs...)
}

// installInProgress reports whether the .install.* entry fi, or a file right
// in it, was written less than installGrace before now. An install writes its
// files at the top of its directory, whose own time moves only when one is
// added or removed. A directory that cannot be listed counts as in progress:
// the GC deletes only what it knows to be left over.
func installInProgress(root *os.Root, fi fs.FileInfo, now time.Time) bool {
	recent := func(fi fs.FileInfo) bool { return now.Sub(fi.ModTime()) < installGrace }
	if recent(fi) {
		return true
	}
	if !fi.IsDir() {
		return false
	}
	dir, err := root.OpenRoot(fi.Name())
	if errors.Is(err, fs.ErrNotExist) {
		return false // finished since the listing; nothing is left to remove
	}
	if err != nil {
		return true
	}
	defer func() { _ = dir.Close() }() // read-only use of the handle
	files, err := readRootDir(dir)
	return err != nil || slices.ContainsFunc(files, recent)
}

// previousKey is the newest install among the real directories of entries
// other than own: newest by the modification time of its orch binary, which
// the install writes once, or of the directory itself when it has none (a
// directory's time moves whenever an entry in it is added or removed). Ties
// go to the greater name.
func previousKey(root *os.Root, entries []fs.FileInfo, own string) (string, bool) {
	type key struct {
		name string
		at   time.Time
	}
	var keys []key
	for _, fi := range entries {
		name := fi.Name()
		if !fi.IsDir() || name == own || strings.HasPrefix(name, ".") {
			continue
		}
		at := fi.ModTime()
		if bin, err := root.Lstat(filepath.Join(name, "orch")); err == nil && bin.Mode().IsRegular() {
			at = bin.ModTime()
		}
		keys = append(keys, key{name, at})
	}
	if len(keys) == 0 {
		return "", false
	}
	sort.Slice(keys, func(i, j int) bool {
		if !keys[i].at.Equal(keys[j].at) {
			return keys[i].at.After(keys[j].at)
		}
		return keys[i].name > keys[j].name
	})
	return keys[0].name, true
}

// readRootDir is the entries of root's directory, each as lstat sees it.
func readRootDir(root *os.Root) ([]fs.FileInfo, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only
	des, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(des))
	for _, de := range des {
		fi, err := de.Info() // lstat: a link is a link
		if errors.Is(err, fs.ErrNotExist) {
			continue // gone since the listing
		}
		if err != nil {
			return nil, err
		}
		out = append(out, fi)
	}
	return out, nil
}

// currentTarget is the entry of bin that bin/current points at: a bare name,
// or a path whose directory is bin. Anything else names no entry of bin.
func currentTarget(root *os.Root, bin string) (string, bool) {
	dest, err := root.Readlink(currentLink)
	if err != nil {
		return "", false
	}
	if filepath.IsAbs(dest) {
		if filepath.Dir(filepath.Clean(dest)) != filepath.Clean(bin) {
			return "", false
		}
		return filepath.Base(dest), true
	}
	dest = filepath.Clean(dest)
	if dest == "." || dest == ".." || strings.ContainsRune(dest, filepath.Separator) {
		return "", false
	}
	return dest, true
}

// keysInUse is the set of entries of bin that one of paths (executables of
// running processes) lies under. bin is matched as given and with its
// symlinks resolved, since the kernel reports resolved paths.
func keysInUse(bin string, paths []string) map[string]bool {
	bases := []string{filepath.Clean(bin)}
	if real, err := filepath.EvalSymlinks(bin); err == nil && real != bases[0] {
		bases = append(bases, real)
	}
	used := map[string]bool{}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			continue
		}
		p = filepath.Clean(p)
		for _, base := range bases {
			rel, err := filepath.Rel(base, p)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			first, _, _ := strings.Cut(rel, string(filepath.Separator))
			used[first] = true
		}
	}
	return used
}

// removeEntry deletes name from root without following a link: a link (or
// any file that is not a directory) is unlinked, a directory is removed with
// its contents, where links are again removed as links.
func removeEntry(root *os.Root, name string) error {
	fi, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return root.Remove(name)
	}
	return root.RemoveAll(name)
}

// procExes lists the executables of uid's processes from a /proc-shaped
// tree at procRoot: for every numeric entry owned by uid, the target of its
// exe link, without the " (deleted)" Linux adds once the file is gone. A
// process that ended or cannot be read is skipped.
func procExes(procRoot string, uid int) ([]string, error) {
	des, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, de := range des {
		if _, err := strconv.Atoi(de.Name()); err != nil {
			continue
		}
		dir := filepath.Join(procRoot, de.Name())
		fi, err := os.Lstat(dir)
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != uid {
			continue
		}
		exe, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil {
			continue
		}
		out = append(out, strings.TrimSuffix(exe, " (deleted)"))
	}
	return out, nil
}

// psProc is one line of `ps -axo pid=,comm=`.
type psProc struct {
	pid  int
	comm string // argv[0] as ps shows it: a path, or a bare name
}

// psProcs reads `ps -axo pid=,comm=` output: one process a line, its pid,
// then its comm (which may hold spaces). Lines without a pid are skipped.
func psProcs(out []byte) []psProc {
	var procs []psProc
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		pid, comm, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(pid)
		if err != nil {
			continue
		}
		procs = append(procs, psProc{pid: n, comm: strings.TrimSpace(comm)})
	}
	return procs
}
