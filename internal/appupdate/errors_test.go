package appupdate

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"testing"
)

func TestDiskError(t *testing.T) {
	for name, err := range map[string]error{
		"a path":   &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES},
		"a rename": &os.LinkError{Op: "rename", Old: "/a", New: "/b", Err: syscall.EPERM},
		"wrapped":  fmt.Errorf("unpacking: %w", &os.LinkError{Op: "link", Old: "/a", New: "/b", Err: syscall.EIO}),
		"full":     fmt.Errorf("writing: %w", syscall.ENOSPC),
	} {
		if !DiskError(err) {
			t.Errorf("%s is not seen as the disk's", name)
		}
	}
	if DiskError(fmt.Errorf("zip: not a valid zip file")) {
		t.Error("a bad archive is blamed on the disk")
	}
}
