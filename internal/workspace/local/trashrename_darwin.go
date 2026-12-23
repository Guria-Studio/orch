package local

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to and fails with EEXIST when to exists,
// checked by the kernel in the same step. A filesystem without the flag
// answers ENOTSUP (noReplaceUnsupported) and nothing moves.
func renameNoReplace(from, to string) error {
	for {
		err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
		}
		return nil
	}
}
