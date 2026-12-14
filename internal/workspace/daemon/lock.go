package daemon

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

// lockName is the lock file's name beside socket name: ws.sock → ws.lock.
func lockName(name string) string { return strings.TrimSuffix(name, ".sock") + ".lock" }

// takeLock opens the lock file name in the verified directory root and takes
// an exclusive, non-blocking flock on it: one daemon per socket, so one per
// OS user. A lock another process holds is ErrRunning, which Serve answers
// by exiting 0. The file is never deleted; closing it releases the flock,
// and Go opens it close-on-exec, so the shells the daemon starts never hold
// it: it dies with the daemon, crash included.
func takeLock(root *os.Root, name, shown string) (*os.File, error) {
	lock, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("daemon: lock %s: %w", shown, err)
	}
	// #nosec G115 -- a file descriptor fits an int
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close() // never locked: closing it releases nothing
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s is held", ErrRunning, shown)
		}
		return nil, fmt.Errorf("daemon: lock %s: %w", shown, err)
	}
	return lock, nil
}
