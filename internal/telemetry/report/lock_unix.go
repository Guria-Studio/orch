//go:build unix

package report

import (
	"errors"
	"os"
	"syscall"
	"time"
)

var errBusy = errors.New("held by another process")

// lock takes an exclusive lock on file, waiting at most wait: a stopped process
// that holds it must not stop this one. The folder must exist.
func lock(file string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- a lock in the reports folder
		if err != nil {
			return nil, err
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) // #nosec G115 -- a file descriptor fits an int
		if err == nil {
			// Delete may have removed the file while this one waited for it.
			held, herr := f.Stat()
			now, nerr := os.Stat(file)
			if herr == nil && nerr == nil && os.SameFile(held, now) {
				return func() { _ = f.Close() }, nil
			}
			err = errBusy
		}
		_ = f.Close()
		if !time.Now().Before(deadline) {
			return nil, err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
