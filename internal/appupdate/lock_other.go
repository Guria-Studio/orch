//go:build !unix

package appupdate

import "sync"

var locks sync.Map // path to *sync.Mutex

// lockFile holds off this process only: the app updates itself on macOS.
func lockFile(path string, wait bool) (func(), error) {
	v, _ := locks.LoadOrStore(path, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if wait {
		mu.Lock()
	} else if !mu.TryLock() {
		return nil, ErrBusy
	}
	return mu.Unlock, nil
}
