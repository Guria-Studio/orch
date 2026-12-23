package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// F6.2.T3: every Files method through a loopback daemon and the remote
// client, over a folder the client synced.

// syncedTemp is a temp folder (symlinks resolved, as the daemon compares
// paths exactly) registered with the daemon behind c.
func syncedTemp(t *testing.T, c *remote.Client) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	admitted, refused, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir})
	if err != nil || len(admitted) != 1 || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
	return dir
}

func TestRemoteFilesWriteThenReadRoundTrips(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()

	res, err := files.Write(ctxT(t), dir, "n.txt", "one\n", "")
	if err != nil || res.Conflict || res.Version == "" {
		t.Fatalf("Write of a new file = %+v, %v", res, err)
	}
	got, err := files.Read(ctxT(t), dir, "n.txt")
	if err != nil || got.Text != "one\n" || got.Version != res.Version {
		t.Fatalf("Read = %+v, %v; want the text and version written", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "n.txt")); string(b) != "one\n" {
		t.Errorf("server file = %q", b)
	}
}

func TestRemoteFilesStaleWriteIsAConflictAndLeavesTheFile(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	read, err := files.Read(ctxT(t), dir, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("edited elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := files.Write(ctxT(t), dir, "a.txt", "mine", read.Version)
	if err != nil || !res.Conflict || res.Version == read.Version {
		t.Fatalf("Write with a stale expected = %+v, %v; want a conflict at the disk's version", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "edited elsewhere\n" {
		t.Errorf("server file = %q after a conflict, want it unchanged", b)
	}
}

func TestRemoteFilesCreateRenameDuplicateActOnTheServer(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()

	rel, err := files.Create(ctxT(t), dir, "", "notes.md", false)
	if err != nil || rel != "notes.md" {
		t.Fatalf("Create file = %q, %v", rel, err)
	}
	if _, err := files.Create(ctxT(t), dir, "", "docs", true); err != nil {
		t.Fatalf("Create folder: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "docs")); err != nil || !fi.IsDir() {
		t.Errorf("docs on the server = %v, %v; want a folder", fi, err)
	}
	renamed, err := files.Rename(ctxT(t), dir, "notes.md", "todo.md")
	if err != nil || renamed != "todo.md" {
		t.Fatalf("Rename = %q, %v", renamed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.md")); !os.IsNotExist(err) {
		t.Errorf("notes.md still on the server: %v", err)
	}
	cp, err := files.Duplicate(ctxT(t), dir, "todo.md")
	if err != nil || cp.Path == "" || cp.Path == "todo.md" {
		t.Fatalf("Duplicate = %+v, %v", cp, err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(cp.Path))); err != nil {
		t.Errorf("the copy %s is not on the server: %v", cp.Path, err)
	}
	pasted, err := files.Paste(ctxT(t), dir, "todo.md", "docs")
	if err != nil || pasted.Path != "docs/todo.md" {
		t.Fatalf("Paste = %+v, %v", pasted, err)
	}
	found, err := files.Find(ctxT(t), dir, "todo")
	if err != nil || len(found) < 2 {
		t.Errorf("Find = %v, %v; want the files named todo", found, err)
	}
}

// F19.1.T1: Transfer through the daemon moves the file on the server's disk,
// and a refusal keeps its code over the wire.
func TestRemoteFilesTransferMovesOnTheServer(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := files.Transfer(ctxT(t), dir, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "docs"})
	if err != nil || len(res.Items) != 1 || res.Items[0].From != "a.txt" || res.Items[0].To != "docs/a.txt" || res.Items[0].Status != "moved" {
		t.Fatalf("Transfer = %+v, %v", res, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "docs", "a.txt")); err != nil || string(b) != "a" {
		t.Errorf("docs/a.txt on the server = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("a.txt still on the server: %v", err)
	}

	_, err = files.Transfer(ctxT(t), dir, workspace.TransferRequest{Items: []string{"docs"}, Dir: "docs"})
	if code, _ := workspace.CodeOf(err); code != "files.into_itself" {
		t.Errorf("Transfer into itself err = %v (code %q), want files.into_itself", err, code)
	}
}

// F19.2.T2: a batch keeps running on the server when the client's call is
// cancelled after the handler started (the handler's WithoutCancel, D10):
// half a move would leave the user's files split between two folders.
func TestRemoteFilesTransferOutlivesACancelledCall(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	const n = 2000 // enough that the batch is still under way when the cancel lands
	items := make([]string, n)
	for i := range items {
		items[i] = fmt.Sprintf("f%04d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, items[i]), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(ctxT(t))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.Files().Transfer(ctx, dir, workspace.TransferRequest{Items: items, Dir: "docs"})
		done <- err
	}()
	// The handler has started once the first item is on the server's disk.
	first := filepath.Join(dir, "docs", items[0])
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Lstat(first); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the batch never started on the server")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Logf("Transfer after cancel = %v (the call may have finished first)", err)
	}

	last := filepath.Join(dir, "docs", items[n-1])
	for {
		if _, err := os.Lstat(last); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the batch stopped when the call was cancelled: %s never arrived", items[n-1])
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, it := range items {
		if _, err := os.Lstat(filepath.Join(dir, "docs", it)); err != nil {
			t.Errorf("docs/%s on the server: %v", it, err)
		}
		if _, err := os.Lstat(filepath.Join(dir, it)); !os.IsNotExist(err) {
			t.Errorf("%s still in the folder: %v", it, err)
		}
	}
}

func TestRemoteFilesVanishedFolderIsNotAFolder(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	files := c.Files()
	if _, err := files.Read(ctxT(t), dir, "a.txt"); !isCode(err, "remote.not_a_folder") {
		t.Errorf("Read after mv = %v, want remote.not_a_folder", err)
	}
	if _, err := files.List(ctxT(t), dir, ""); !isCode(err, "remote.not_a_folder") {
		t.Errorf("List after mv = %v, want remote.not_a_folder", err)
	}
	if _, err := files.Write(ctxT(t), dir, "b.txt", "y", ""); !isCode(err, "remote.not_a_folder") {
		t.Errorf("Write after mv = %v, want remote.not_a_folder", err)
	}
}

func TestRemoteFilesSymlinkOutOfTheFolderIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("s3cret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	files := c.Files()
	if got, err := files.Read(ctxT(t), dir, "link"); err == nil {
		t.Errorf("Read through a symlink out = %+v, want a refusal", got)
	}
	if got, err := files.Read(ctxT(t), dir, "linkdir/secret"); err == nil {
		t.Errorf("Read through a folder symlink out = %+v, want a refusal", got)
	}
	if res, err := files.Write(ctxT(t), dir, "linkdir/new", "x", ""); err == nil {
		t.Errorf("Write through a folder symlink out = %+v, want a refusal", res)
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Errorf("a file was created outside the folder: %v", err)
	}
}

func TestRemoteFilesGitInfoAndWorktreesAreServed(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := files.Branch(ctxT(t), dir); err != nil || b != "main" {
		t.Errorf("Branch = %q, %v; want main", b, err)
	}
	if co, err := files.Checkout(ctxT(t), dir); err != nil || !co.Repo || co.Branch != "main" {
		t.Errorf("Checkout = %+v, %v", co, err)
	}
	if _, err := files.Worktrees(ctxT(t), dir); err != nil {
		t.Errorf("Worktrees: %v", err)
	}
}

// inodeOf is path's inode, not following a final link.
func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Stat_t).Ino
}

// FR-52 (#818): a file, a folder and a link go to ~/.orch/trash on the server
// by a rename, the listing says where each came from, and a rename back
// restores it.
func TestRemoteFilesTrashMovesIntoTheServersTrash(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()
	outside := filepath.Join(realTemp(t), "keep.txt")
	mustWrite(t, outside, []byte("keep\n"))
	mustWrite(t, filepath.Join(dir, "a.txt"), []byte("precious\n"))
	mustWrite(t, filepath.Join(dir, "sub", "b.txt"), []byte("bee\n"))
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(f.home, ".orch", "trash")

	if items, err := files.Trashed(ctxT(t)); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("Trashed before anything = %#v, %v; want an empty list", items, err)
	}
	for _, rel := range []string{"a.txt", "sub", "link"} {
		from := filepath.Join(dir, rel)
		ino := inodeOf(t, from)
		if err := files.Trash(ctxT(t), dir, rel); err != nil {
			t.Fatalf("Trash(%s): %v", rel, err)
		}
		if _, err := os.Lstat(from); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still in the folder (%v)", rel, err)
		}
		if got := inodeOf(t, filepath.Join(trash, rel)); got != ino {
			t.Errorf("%s: inode %d -> %d, a copy and not a rename", rel, ino, got)
		}
	}
	if b, err := os.ReadFile(filepath.Join(trash, "sub", "b.txt")); err != nil || string(b) != "bee\n" {
		t.Errorf("the trashed folder's file = %q, %v", b, err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "keep\n" {
		t.Errorf("the link's target = %q, %v; want it untouched", b, err)
	}

	items, err := files.Trashed(ctxT(t))
	if err != nil || len(items) != 3 {
		t.Fatalf("Trashed = %+v, %v; want 3 items", items, err)
	}
	if items[0].From != filepath.Join(dir, "a.txt") || items[0].To != filepath.Join(trash, "a.txt") || items[0].At == "" || items[0].Volume == "" {
		t.Errorf("Trashed[0] = %+v", items[0])
	}
	if err := os.Rename(items[0].To, items[0].From); err != nil {
		t.Fatal(err)
	}
	if got, err := files.Read(ctxT(t), dir, "a.txt"); err != nil || got.Text != "precious\n" {
		t.Errorf("Read after the restore = %+v, %v", got, err)
	}
	if items, err := files.Trashed(ctxT(t)); err != nil || len(items) != 2 {
		t.Errorf("Trashed after the restore = %+v, %v; want 2 items", items, err)
	}
}

// The folder itself is refused, and a trash that cannot be used moves
// nothing: there is no other way to delete to fall back to.
func TestRemoteFilesTrashRefusalsMoveNothing(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	dir := syncedTemp(t, c)
	files := c.Files()
	mustWrite(t, filepath.Join(dir, "a.txt"), []byte("precious\n"))
	for _, rel := range []string{"", ".", "..", "missing.txt"} {
		err := files.Trash(ctxT(t), dir, rel)
		if err == nil || isCode(err, "remote.protocol") {
			t.Errorf("Trash(%q) = %v, want a refusal", rel, err)
		}
	}
	// ~/.orch/trash is a link: never followed.
	elsewhere := realTemp(t)
	if err := os.MkdirAll(filepath.Join(f.home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(f.home, ".orch", "trash")); err != nil {
		t.Fatal(err)
	}
	if err := files.Trash(ctxT(t), dir, "a.txt"); err == nil || isCode(err, "remote.protocol") {
		t.Errorf("Trash into a linked trash = %v, want a refusal", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "precious\n" {
		t.Errorf("a.txt after the refusals = %q, %v", b, err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("something was written through the link: %v", entries)
	}
}
