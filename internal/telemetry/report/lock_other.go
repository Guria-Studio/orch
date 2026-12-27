//go:build !unix

package report

import (
	"errors"
	"sync"
	"time"
)

var locks sync.Map // file to *sync.Mutex

// lock holds off this process only: orch ships for Linux and macOS.
func lock(file string, _ time.Duration) (func(), error) {
	v, _ := locks.LoadOrStore(file, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, errors.New("busy")
	}
	return mu.Unlock, nil
}
