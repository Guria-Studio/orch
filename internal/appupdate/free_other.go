//go:build !darwin && !linux

package appupdate

import "errors"

// FreeBytes is unknown here, which refuses a download.
func FreeBytes(string) (uint64, error) { return 0, errors.New("free space is unknown on this system") }
