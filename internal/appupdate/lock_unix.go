//go:build unix

package appupdate

import (
	"errors"
	"os"
	"syscall"
)

// lockShared takes a lock on path that others may share, waiting while one
// process holds it exclusive.
func lockShared(path string) (func(), error) { return flock(path, syscall.LOCK_SH) }

// lockFile takes an exclusive lock on path, which is the process's until the
// returned func or its death. Without wait, a lock held elsewhere is ErrBusy.
func lockFile(path string, wait bool) (func(), error) {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	return flock(path, how)
}

// flock opens path (closed in any program this one starts) and locks it.
func flock(path string, how int) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- a lock in the updates folder
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), how) // #nosec G115 -- a file descriptor fits an int
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

// owned reports whether info is of a file of this user's.
func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == getuid()
}

// processGone reports whether no process has pid.
func processGone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
