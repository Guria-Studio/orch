package appupdate

import "golang.org/x/sys/unix"

// swap exchanges two folders in one step.
func swap(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }

// cloneTree copies a folder as an APFS clone, which takes no room.
func cloneTree(from, to string) error { return unix.Clonefile(from, to, unix.CLONE_NOFOLLOW) }

func readOnlyVolume(path string) bool {
	var st unix.Statfs_t
	return unix.Statfs(path, &st) == nil && st.Flags&unix.MNT_RDONLY != 0
}
