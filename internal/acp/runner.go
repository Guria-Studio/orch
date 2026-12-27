package acp

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

// PackageRunner reports whether argv runs a package: such a program takes
// packages and settings from the folder it starts in and from those above.
func PackageRunner(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	switch filepath.Base(argv[0]) {
	case "npx", "bunx", "uvx":
		return true
	case "pnpm":
		return len(argv) > 1 && argv[1] == "dlx"
	}
	return false
}

// RunnerRoot holds, under the home directory, the folders package runners
// start in. Nobody else writes it, and a sandbox is never given it.
const RunnerRoot = ".orch/acp-run"

const runnerPackage = "{}\n"

var runnerName = regexp.MustCompile(`^r-[0-9a-f]{32}$`)

// RunnerDir is one package runner's folder, empty but for a package.json of
// orch's. Whoever uses it holds a shared lock on it, which the agent's process
// inherits, so that one in use is never removed by another.
type RunnerDir struct {
	Path string
	lock *os.File
	made bool // by this process, which removes it
}

// Lock is the descriptor that holds the folder, to be inherited by the agent.
func (d *RunnerDir) Lock() *os.File { return d.lock }

// Close lets the folder go, and removes it when this process made it.
func (d *RunnerDir) Close() {
	if d.made {
		_ = os.RemoveAll(d.Path)
	}
	_ = d.lock.Close()
}

// runnerRoot is the root folder, checked: a real folder of this user's that
// nobody else writes.
func runnerRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(home, RunnerRoot)
	info, err := os.Lstat(root)
	if err != nil {
		return root, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.IsDir():
		return "", fmt.Errorf("%s is a link or not a folder: remove it", root)
	case !ok || int64(st.Uid) != int64(os.Geteuid()):
		return "", fmt.Errorf("%s belongs to another user: remove it", root)
	case info.Mode().Perm()&0o022 != 0:
		return "", fmt.Errorf("others can write %s: chmod 700 it", root)
	}
	return root, nil
}

// NewRunnerDir makes a runner's folder, after removing those a crash left.
func NewRunnerDir() (*RunnerDir, error) {
	root, err := runnerRoot()
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(root), 0o700); err == nil {
			if err = os.Mkdir(root, 0o700); err == nil || errors.Is(err, fs.ErrExist) {
				root, err = runnerRoot()
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(root, 0o700); err != nil { // #nosec G302 -- a folder of the user's own
		return nil, err
	}
	// One maker or sweeper at a time, so no folder is swept before it is held.
	all, err := lockDir(root, syscall.LOCK_EX)
	if err != nil {
		return nil, err
	}
	defer func() { _ = all.Close() }()
	sweepRunnerDirs(root)

	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "r-"+hex.EncodeToString(random[:]))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	d := &RunnerDir{Path: dir, made: true}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(runnerPackage), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	if d.lock, err = lockDir(dir, syscall.LOCK_SH); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return d, nil
}

// OpenRunnerDir takes the folder the engine made and handed over, if it is
// one of orch's and still empty but for its package.json.
func OpenRunnerDir(path string) (*RunnerDir, error) {
	root, err := runnerRoot()
	if err != nil {
		return nil, err
	}
	refuse := func(why string) (*RunnerDir, error) {
		return nil, fmt.Errorf("%s is not a folder to start a package runner in: %s", path, why)
	}
	if filepath.Dir(path) != root || !runnerName.MatchString(filepath.Base(path)) {
		return refuse("it is not one of " + root)
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return refuse("it is not a folder only its owner reads")
	}
	lock, err := lockDir(path, syscall.LOCK_SH)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(path)
	file := filepath.Join(path, "package.json")
	if err == nil && len(entries) == 1 && entries[0].Name() == "package.json" && entries[0].Type().IsRegular() {
		if raw, err := os.ReadFile(file); err == nil && string(raw) == runnerPackage { // #nosec G304 -- checked above
			return &RunnerDir{Path: path, lock: lock}, nil
		}
	}
	_ = lock.Close()
	return refuse("it holds something else than orch's package.json")
}

// lockDir opens the folder, following no link, and locks it.
func lockDir(path string, how int) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0) // #nosec G304 -- a folder of orch's
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil { // #nosec G115 -- a file descriptor
		_ = f.Close()
		return nil, fmt.Errorf("locking %s: %w", path, err)
	}
	return f, nil
}

// sweepRunnerDirs removes the folders nobody holds: only names of orch's own,
// real folders, and nothing a link leads to.
func sweepRunnerDirs(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !runnerName.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(root, e.Name())
		if held, err := lockDir(path, syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			_ = os.RemoveAll(path)
			_ = held.Close()
		}
	}
}
