package local

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// F19.2.T2: a move whose rename cannot be atomic (EXDEV), and copies that
// are cancelled or fail half-way. These tests swap package variables
// (transferRename, transferWriter), so none of them runs in parallel.

// injectEXDEV makes every move's first rename fail as across a mount, and
// counts the calls.
func injectEXDEV(t *testing.T) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	prev := transferRename
	transferRename = func(_ *os.Root, from, to string) error {
		calls.Add(1)
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { transferRename = prev })
	return &calls
}

// wrapWriter installs w as the transfer's writer wrapper until the test ends.
func wrapWriter(t *testing.T, w func(io.Writer) io.Writer) {
	t.Helper()
	prev := transferWriter
	transferWriter = w
	t.Cleanup(func() { transferWriter = prev })
}

// failingWriter writes budget bytes in all, then fails.
type failingWriter struct {
	w      io.Writer
	budget *atomic.Int64
}

func (f failingWriter) Write(p []byte) (int, error) {
	if f.budget.Add(-int64(len(p))) < 0 {
		return 0, errors.New("disk full (test)")
	}
	return f.w.Write(p)
}

// bigFolder is big/ with nested files, a subfolder and a link inside it.
func bigFolder(t *testing.T) (tf, string) {
	t.Helper()
	f, root, _ := batchRoot(t, false, map[string]string{
		"big/one.txt":       strings.Repeat("1", 64),
		"big/two.txt":       strings.Repeat("2", 64),
		"big/sub/three.txt": strings.Repeat("3", 64),
	})
	if err := os.Symlink("one.txt", filepath.Join(root, "big/link")); err != nil {
		t.Fatal(err)
	}
	return f, root
}

func sourceIntact(t *testing.T, root string) {
	t.Helper()
	mustRead(t, filepath.Join(root, "big/one.txt"), strings.Repeat("1", 64))
	mustRead(t, filepath.Join(root, "big/two.txt"), strings.Repeat("2", 64))
	mustRead(t, filepath.Join(root, "big/sub/three.txt"), strings.Repeat("3", 64))
	if got, err := os.Readlink(filepath.Join(root, "big/link")); err != nil || got != "one.txt" {
		t.Errorf("big/link = %q, %v; want the link untouched", got, err)
	}
}

func TestTransferEXDEVMoveCopiesRenamesThenRemovesTheSource(t *testing.T) {
	calls := injectEXDEV(t)
	f, root := bigFolder(t)
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"big"}, Dir: "dest"})
	wantStatuses(t, res, "big>dest/big:moved")
	if res.Items[0].Error != "" {
		t.Errorf("item error = %q, want none", res.Items[0].Error)
	}
	if calls.Load() != 1 {
		t.Errorf("rename tried %d times, want once before the fallback", calls.Load())
	}
	mustRead(t, filepath.Join(root, "dest/big/one.txt"), strings.Repeat("1", 64))
	mustRead(t, filepath.Join(root, "dest/big/two.txt"), strings.Repeat("2", 64))
	mustRead(t, filepath.Join(root, "dest/big/sub/three.txt"), strings.Repeat("3", 64))
	if got, err := os.Readlink(filepath.Join(root, "dest/big/link")); err != nil || got != "one.txt" {
		t.Errorf("dest/big/link = %q, %v; want the link moved as a link", got, err)
	}
	mustExist(t, filepath.Join(root, "big"), false)
	noStaging(t, filepath.Join(root, "dest"))
}

func TestTransferEXDEVWriterFailingHalfWayLeavesTheSource(t *testing.T) {
	injectEXDEV(t)
	var budget atomic.Int64
	budget.Store(100) // the first file whole, the second one half-way
	wrapWriter(t, func(w io.Writer) io.Writer { return failingWriter{w, &budget} })
	f, root := bigFolder(t)
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"big"}, Dir: "dest"})
	wantStatuses(t, res, "big>:failed")
	if !strings.Contains(res.Items[0].Error, "disk full (test)") {
		t.Errorf("item error = %q, want the writer's failure", res.Items[0].Error)
	}
	sourceIntact(t, root)
	mustExist(t, filepath.Join(root, "dest/big"), false)
	noStaging(t, filepath.Join(root, "dest"))
}

func TestTransferCancelledDuringACopyLeavesNoStaging(t *testing.T) {
	for _, c := range []struct {
		name  string
		copy  bool
		exdev bool
	}{
		{"copy", true, false},
		{"staged move", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.exdev {
				injectEXDEV(t)
			}
			f, root := bigFolder(t)
			// A file large enough that io.Copy reads it in several chunks.
			mustWrite(t, filepath.Join(root, "big/aaa.bin"), strings.Repeat("x", 1<<20), 0o600)
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			var writes atomic.Int32
			wrapWriter(t, func(w io.Writer) io.Writer {
				return writerFunc(func(p []byte) (int, error) {
					writes.Add(1)
					cancel() // the batch is cancelled while this item is under way
					return w.Write(p)
				})
			})
			res, err := f.f.Transfer(ctx, root, workspace.TransferRequest{Items: []string{"big"}, Dir: "dest", Copy: c.copy})
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Fatalf("Transfer err = %v", err)
			}
			wantStatuses(t, res, "big>:failed")
			if !strings.Contains(res.Items[0].Error, context.Canceled.Error()) {
				t.Errorf("item error = %q, want the cancellation", res.Items[0].Error)
			}
			if n := writes.Load(); n != 1 {
				// aaa.bin (1 MiB) is copied first, in 32 KiB chunks: one
				// write means the copy stopped inside the file.
				t.Fatalf("%d writes, want the copy to stop after the first", n)
			}
			sourceIntact(t, root)
			mustRead(t, filepath.Join(root, "big/aaa.bin"), strings.Repeat("x", 1<<20))
			mustExist(t, filepath.Join(root, "dest/big"), false)
			noStaging(t, filepath.Join(root, "dest"))
		})
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// A symlink item pointing outside the root moves as the link itself, also on
// the non-atomic path, and nothing behind it is read.
func TestTransferSymlinkOutOfTheRootMovesAsALink(t *testing.T) {
	for _, exdev := range []bool{false, true} {
		name := "rename"
		if exdev {
			name = "EXDEV"
		}
		t.Run(name, func(t *testing.T) {
			if exdev {
				injectEXDEV(t)
			}
			var writes atomic.Int32
			wrapWriter(t, func(w io.Writer) io.Writer {
				writes.Add(1)
				return w
			})
			f, root, _ := batchRoot(t, false, nil)
			if err := os.Mkdir(filepath.Join(root, "links"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/etc", filepath.Join(root, "etc")); err != nil {
				t.Fatal(err)
			}
			res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"etc"}, Dir: "links"})
			wantStatuses(t, res, "etc>links/etc:moved")
			info, err := os.Lstat(filepath.Join(root, "links/etc"))
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("links/etc = %v, %v; want a symlink", info, err)
			}
			if got, _ := os.Readlink(filepath.Join(root, "links/etc")); got != "/etc" {
				t.Errorf("links/etc points at %q, want /etc", got)
			}
			mustExist(t, filepath.Join(root, "etc"), false)
			if n := writes.Load(); n != 0 {
				t.Errorf("%d files were copied: the link was followed", n)
			}
			noStaging(t, filepath.Join(root, "links"))
		})
	}
}

// Copying a folder never follows a link inside it, even one that leads out
// of the root: it is reported in Skipped.
func TestTransferCopyNeverFollowsALinkInsideAFolder(t *testing.T) {
	var writes atomic.Int32
	wrapWriter(t, func(w io.Writer) io.Writer {
		writes.Add(1)
		return w
	})
	f, root, _ := batchRoot(t, false, map[string]string{"pkg/a.txt": "a"})
	if err := os.Symlink("/etc", filepath.Join(root, "pkg/etc")); err != nil {
		t.Fatal(err)
	}
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"pkg"}, Dir: "dest", Copy: true})
	wantStatuses(t, res, "pkg>dest/pkg:copied")
	if len(res.Items[0].Skipped) != 1 || res.Items[0].Skipped[0] != "dest/pkg/etc" {
		t.Errorf("skipped = %q, want [dest/pkg/etc]", res.Items[0].Skipped)
	}
	mustExist(t, filepath.Join(root, "dest/pkg/etc"), false)
	mustRead(t, filepath.Join(root, "dest/pkg/a.txt"), "a")
	if n := writes.Load(); n != 1 {
		t.Errorf("%d files copied, want only a.txt", n)
	}
}
