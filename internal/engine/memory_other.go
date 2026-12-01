//go:build !linux && !darwin

package engine

import "errors"

func readFreeMemMB() (uint64, error) {
	return 0, errors.New("available memory is not read on this platform")
}
