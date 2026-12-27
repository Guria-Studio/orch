//go:build darwin || linux

package appupdate

import "golang.org/x/sys/unix"

// FreeBytes is what this user may still write on path's volume.
func FreeBytes(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil // #nosec G115 -- a block size is positive
}
