package local

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to and fails with EEXIST when to exists,
// checked by the kernel in the same step. A filesystem or kernel without the
// flag answers EINVAL or ENOSYS (noReplaceUnsupported) and nothing moves.
func renameNoReplace(from, to string) error {
	for {
		err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
		}
		return nil
	}
}
