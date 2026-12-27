package appupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"
)

// minFree is what a download needs free at the least.
const minFree int64 = 800 << 20

// NeedBytes is the free space an archive of size bytes needs, on the app's
// volume and on the config folder's.
func NeedBytes(size int64) int64 { return max(minFree, 4*size+500<<20) }

// RoomFor refuses when the volume of any of paths has not NeedBytes(size)
// free, or cannot say. A path not made yet stands on its nearest folder.
func RoomFor(free func(path string) (uint64, error), size int64, paths ...string) error {
	need := uint64(NeedBytes(size)) // #nosec G115 -- at least minFree
	for _, p := range paths {
		got, err := free(p)
		for errors.Is(err, fs.ErrNotExist) && filepath.Dir(p) != p {
			p = filepath.Dir(p)
			got, err = free(p)
		}
		if err != nil {
			return failure(ReasonDisk, fmt.Errorf("reading the free space of %s: %w", p, err))
		}
		if got < need {
			return failure(ReasonDisk, fmt.Errorf("%s has %d MB free, the update needs %d: %w", p, got>>20, need>>20, syscall.ENOSPC))
		}
	}
	return nil
}
