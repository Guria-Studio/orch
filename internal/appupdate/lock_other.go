//go:build !unix

package appupdate

import (
	"os"
	"sync"
)

var locks sync.Map // path to *sync.Mutex

// lockFile holds off this process only: the app updates itself on macOS.
func lockFile(path string, wait bool) (func(), error) {
	v, _ := locks.LoadOrStore(path, &sync.RWMutex{})
	mu := v.(*sync.RWMutex)
	if wait {
		mu.Lock()
	} else if !mu.TryLock() {
		return nil, ErrBusy
	}
	return mu.Unlock, nil
}

func lockShared(path string) (func(), error) {
	v, _ := locks.LoadOrStore(path, &sync.RWMutex{})
	mu := v.(*sync.RWMutex)
	mu.RLock()
	return mu.RUnlock, nil
}

func owned(os.FileInfo) bool { return true }

func processGone(int) bool { return false }
