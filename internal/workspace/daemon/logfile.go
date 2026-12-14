package daemon

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// logMax is the size past which the workspace log rotates: workspace.log
// becomes workspace.log.1 (replacing the one before) and a new log starts,
// so at most two files are kept, about 2 MiB in all (arch 002, C4).
const logMax = 1 << 20

// LogPath is the detached daemon's log for home: home/.orch/log/workspace.log.
// It stays under home even when the socket falls back to /tmp.
func LogPath(home string) string {
	return filepath.Join(home, ".orch", "log", "workspace.log")
}

// RotatingLog is an append-only log file that rotates once a write would
// take it past its bound: the file is renamed to <path>.1 and a fresh one is
// opened at path. Two files are kept, never more. Safe for concurrent use.
type RotatingLog struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// OpenLog opens (creating it 0600, and its directory 0700) the rotating log
// at path, bounded at 1 MiB.
func OpenLog(path string) (*RotatingLog, error) { return openLog(path, logMax) }

func openLog(path string, max int64) (*RotatingLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("daemon: log directory: %w", err)
	}
	l := &RotatingLog{path: path, max: max}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

// open opens path for appending, refusing a link there, and reads its size.
func (l *RotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("daemon: log %s: %w", l.path, err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close() // never written to
		return fmt.Errorf("daemon: log %s: %w", l.path, err)
	}
	if !st.Mode().IsRegular() {
		_ = f.Close() // never written to
		return fmt.Errorf("daemon: log %s: not a regular file", l.path)
	}
	l.f, l.size = f, st.Size()
	return nil
}

// Write appends p, rotating first when p would take a non-empty log past its
// bound. A single write larger than the bound still goes, whole, into a
// fresh file: a log line is never split across two.
func (l *RotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return 0, fs.ErrClosed
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		if err := l.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotateIfFull rotates a log already at or past its bound, so what is written
// next starts a fresh file: the detached start calls it before handing the
// file to the daemon as its stdout and stderr.
func (l *RotatingLog) rotateIfFull() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size < l.max {
		return nil
	}
	return l.rotate()
}

// rotate renames the log to <path>.1, replacing the one before, and opens a
// fresh log at path. Called with mu held.
func (l *RotatingLog) rotate() error {
	cerr := l.f.Close()
	l.f = nil
	if err := os.Rename(l.path, l.path+".1"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("daemon: rotate log %s: %w", l.path, err), cerr)
	}
	if err := l.open(); err != nil {
		return errors.Join(err, cerr)
	}
	return nil
}

// file is the open log file, for a child process's stdout and stderr.
func (l *RotatingLog) file() *os.File {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f
}

// Close closes the log; a Write after it fails with fs.ErrClosed.
func (l *RotatingLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// IsLog says whether f is the workspace log of home: the file a detached
// start gave the daemon as its stderr. `orch workspace serve` then logs
// through a RotatingLog on it, so a long-lived daemon's log stays bounded.
func IsLog(f *os.File, home string) bool {
	if f == nil {
		return false
	}
	fst, err := f.Stat()
	if err != nil {
		return false
	}
	lst, err := os.Lstat(LogPath(home))
	if err != nil {
		return false
	}
	return os.SameFile(fst, lst)
}
