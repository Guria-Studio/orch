package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/sshx"
)

// folderServer is a connected server of the in-process daemon (pipe dialer)
// and the Files over a router to it.
func folderServer(t *testing.T) (p *Projects, s *Servers, f *Files, id string) {
	t.Helper()
	return folderServerOn(t, pipeDialer(t))
}

// folderServerOn is folderServer over d, which knows where the daemon's home
// is: d.Home("devbox").
func folderServerOn(t *testing.T, d *sshx.PipeDialer) (p *Projects, s *Servers, f *Files, id string) {
	t.Helper()
	p, _ = serversEnv(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	return p, s, &Files{projects: p, router: newRouter(nil, s)}, info.ID
}

// seededDir is a temp folder with a.txt, b.txt and the directories sub and
// other.
func seededDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"a.txt": "hello\n", "b.txt": "bee\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"sub", "other"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func wantFolderCode(t *testing.T, err error, code string) {
	t.Helper()
	if got, _ := codeOf(err); got != code {
		t.Fatalf("error = %v (code %q), want code %q", err, got, code)
	}
}

// AddFolder validates the path on the server through folders.sync and returns
// the qualified root; Files.List and Files.Read with that root are the
// server's.
func TestAddFolderThenListAndRead(t *testing.T) {
	_, s, f, id := folderServer(t)
	dir := seededDir(t)

	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := "remote://" + id + dir; root != want {
		t.Fatalf("AddFolder = %q, want %q", root, want)
	}

	entries, err := f.List(root, "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if want := []string{"other", "sub", "a.txt", "b.txt"}; !slices.Equal(names, want) {
		t.Errorf("List = %v, want %v", names, want)
	}
	fc, err := f.Read(root, "a.txt")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if fc.Text != "hello\n" || fc.Size != 6 {
		t.Errorf("Read = %+v", fc)
	}
}

// A path that is not a directory on the server is refused with its code and
// adds nothing, here or in desktop.json.
func TestAddFolderRefusesAMissingPath(t *testing.T) {
	p, s, _, id := folderServer(t)
	missing := filepath.Join(t.TempDir(), "nope")

	_, err := s.AddFolder(id, missing)
	wantFolderCode(t, err, "remote.not_a_folder")
	if got := p.remoteFolderPaths(id); len(got) != 0 {
		t.Errorf("a refused AddFolder saved %v", got)
	}
	if _, err := s.AddFolder(id, "relative/dir"); err == nil {
		t.Error("AddFolder of a relative path = nil, want a refusal")
	}
	if got := p.remote().RemoteFolders; len(got) != 0 {
		t.Errorf("refusals saved %v", got)
	}
}

// #815: the server refuses a folder that covers too much of it ("/", the SSH
// user's home) with remote.folder_too_broad, its path in the params for the
// message; nothing is saved, and a project folder inside home is fine.
func TestAddFolderRefusesTheRootAndHomeAsTooBroad(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	home, ok := d.Home("devbox")
	if !ok {
		t.Fatal("the pipe dialer has no home for devbox")
	}
	for _, path := range []string{"/", home} {
		_, err := s.AddFolder(info.ID, path)
		wantFolderCode(t, err, "remote.folder_too_broad")
		if _, params := codeOf(err); params["path"] != path {
			t.Errorf("AddFolder(%s) params = %v, want path %s", path, params, path)
		}
	}
	if got := p.remoteFolderPaths(info.ID); len(got) != 0 {
		t.Errorf("a refused AddFolder saved %v", got)
	}
	inside := filepath.Join(home, "app")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFolder(info.ID, inside); err != nil {
		t.Errorf("AddFolder of a folder inside home: %v", err)
	}
}

// A qualified root that is no remote folder of its server is refused before
// anything is sent: even for a server that is not connected, whose client
// would answer remote.offline if it were asked.
func TestRemoteRootNotAddedIsRefusedBeforeAnyCall(t *testing.T) {
	p, _ := serversEnv(t)
	s, _ := startServers(t, p, pipeDialer(t), serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	f := &Files{projects: p, router: newRouter(nil, s)}
	dir := seededDir(t)

	_, err = f.List("remote://"+info.ID+dir, "")
	wantFolderCode(t, err, "files.not_added")
	_, err = f.Read("remote://"+info.ID+dir, "a.txt")
	wantFolderCode(t, err, "files.not_added")
	wantFolderCode(t, f.CancelImport("remote://"+info.ID+dir), "files.not_added")
	_, err = f.Find("remote://"+info.ID+dir, "a")
	wantFolderCode(t, err, "files.not_added")
}

// After RemoveFolder the root is refused, and a later connect does not bring
// it back.
func TestRemoveFolderRefusesTheRoot(t *testing.T) {
	p, s, f, id := folderServer(t)
	dir := seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.List(root, ""); err != nil {
		t.Fatal(err)
	}

	if err := s.RemoveFolder(root); err != nil {
		t.Fatal(err)
	}
	_, err = f.List(root, "")
	wantFolderCode(t, err, "files.not_added")
	if got := p.remoteFolderPaths(id); len(got) != 0 {
		t.Errorf("RemoveFolder left %v saved", got)
	}
	if err := s.RemoveFolder(root); err != nil {
		t.Errorf("a second RemoveFolder = %v, want nothing to do", err)
	}
	wantFolderCode(t, s.RemoveFolder("/a/local/path"), "remote.bad_target")
}

// Browse lists directories only, never a file.
func TestBrowseListsOnlyDirectories(t *testing.T) {
	_, s, _, id := folderServer(t)
	dir := seededDir(t)

	got, err := s.Browse(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != dir || !slices.Equal(got.Dirs, []string{"other", "sub"}) || got.Truncated {
		t.Errorf("Browse = %+v, want dirs [other sub] of %s", got, dir)
	}
	_, err = s.Browse("deadbeef", dir)
	wantFolderCode(t, err, "remote.bad_target")
}

// The folders saved for a server are sent after every connect: a Mac that
// saved a folder and connects again reads it with no AddFolder in between.
func TestFoldersAreSyncedAfterConnect(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := seededDir(t)
	if err := p.addRemoteFolder(info.ID, dir); err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))

	f := &Files{projects: p, router: newRouter(nil, s)}
	if _, err := f.List("remote://"+info.ID+dir, ""); err != nil {
		t.Errorf("List after connect = %v, want the saved folder admitted by the sync", err)
	}
}

// A worktree directory beside a remote folder passes the Mac's check (the
// server verifies it is one); a sibling that is not one does not.
func TestFolderAllowedByRemoteFolders(t *testing.T) {
	p, _ := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})
	info, _ := s.Add("devbox", "")
	if err := p.addRemoteFolder(info.ID, "/srv/app"); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"/srv/app":                   true,
		"/srv/app.worktrees/T1":      true,
		"/srv/app/.worktrees/T1":     true,
		"/srv/app/sub":               false,
		"/srv/app.worktrees/T1/deep": false,
		"/srv/other":                 false,
		"/srv":                       false,
	} {
		if got := s.folderAllowed(info.ID, path); got != want {
			t.Errorf("folderAllowed(%q) = %v, want %v", path, got, want)
		}
	}
}

// Folders lists what AddFolder saved, on its server, and forgets what
// RemoveFolder and Remove take away: the page reads it for the sidebar.
func TestFoldersListsWhatAddFolderSaved(t *testing.T) {
	_, s, _, id := folderServer(t)
	if got := s.Folders(); got == nil || len(got) != 0 {
		t.Fatalf("Folders before any add = %#v, want an empty, non-nil list", got)
	}
	a, b := seededDir(t), seededDir(t)
	rootA, err := s.AddFolder(id, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFolder(id, b); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFolder(id, a); err != nil { // again: still one entry
		t.Fatal(err)
	}
	want := []RemoteFolder{{Server: id, Path: a}, {Server: id, Path: b}}
	if got := s.Folders(); !slices.Equal(got, want) {
		t.Fatalf("Folders = %v, want %v", got, want)
	}

	if err := s.RemoveFolder(rootA); err != nil {
		t.Fatal(err)
	}
	if got, want := s.Folders(), []RemoteFolder{{Server: id, Path: b}}; !slices.Equal(got, want) {
		t.Fatalf("Folders after RemoveFolder = %v, want %v", got, want)
	}

	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	if got := s.Folders(); len(got) != 0 {
		t.Fatalf("Folders after Remove = %v, want none", got)
	}
}

// A local root is the router's no-op, and with no servers a remote root is
// remote.bad_target.
func TestRouterFolderLeavesLocalRoots(t *testing.T) {
	var none *router
	if h, p, remote, err := none.folder("/some/dir"); err != nil || remote || h != nil || p != "/some/dir" {
		t.Errorf("local folder = %v, %q, %v, %v", h, p, remote, err)
	}
	_, _, remote, err := none.folder("remote://deadbeef/srv/app")
	if !remote {
		t.Error("a remote root reported as local")
	}
	wantFolderCode(t, err, "remote.bad_target")
}

// The file tree's context menu on a remote folder: New File, New Folder,
// Rename, Duplicate and Paste are the server's (files.Create ...), not this
// Mac's, which refused the qualified root as a folder it never added.
func TestRemoteFolderCreateRenameDuplicatePaste(t *testing.T) {
	_, s, f, id := folderServer(t)
	dir := seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}

	made, err := f.Create(root, "", "newdir", true)
	if err != nil {
		t.Fatalf("Create folder: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "newdir")); err != nil || !info.IsDir() {
		t.Fatalf("Create folder = %q, on the server: %v", made, err)
	}
	if _, err := f.Create(root, "newdir", "note.txt", false); err != nil {
		t.Fatalf("Create file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "newdir", "note.txt")); err != nil {
		t.Fatalf("Create file on the server: %v", err)
	}
	if _, err := f.Rename(root, "newdir/note.txt", "renamed.txt"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "newdir", "renamed.txt")); err != nil {
		t.Fatalf("Rename on the server: %v", err)
	}
	if _, err := f.Duplicate(root, "a.txt"); err != nil {
		t.Fatalf("Duplicate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a copy.txt")); err != nil {
		t.Fatalf("Duplicate on the server: %v", err)
	}
	if _, err := f.Paste(root, "b.txt", "sub"); err != nil {
		t.Fatalf("Paste: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub", "b.txt")); err != nil {
		t.Fatalf("Paste on the server: %v", err)
	}
}

// Trash on a remote folder is the server's: the file goes to ~/.orch/trash
// there, and this Mac's Trash is never asked for (FR-52, #818). A discard of
// an untracked file from Source Control does the same.
func TestRemoteFolderTrashIsTheServers(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	home, ok := d.Home("devbox")
	if !ok {
		t.Fatal("the pipe dialer has no home for devbox")
	}
	prev := trashDir
	trashDir = func() (string, error) {
		t.Error("this Mac's Trash was asked for")
		return "", errors.New("not here")
	}
	t.Cleanup(func() { trashDir = prev })

	dir := seededDir(t)
	gitIn(t, dir, "init", "-q")
	root, err := s.AddFolder(info.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	rt := newRouter(nil, s)
	f := &Files{projects: p, router: rt}
	if err := f.Trash(root, "a.txt"); err != nil {
		t.Fatalf("Trash: %v", err)
	}
	g := newGit(p)
	g.router = rt
	facts, err := g.PrepareDiscard(root, "b.txt")
	if err != nil {
		t.Fatalf("PrepareDiscard: %v", err)
	}
	if err := g.Discard(root, "b.txt", facts.Token); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	for name, want := range map[string]string{"a.txt": "hello\n", "b.txt": "bee\n"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still in the folder (%v)", name, err)
		}
		if b, err := os.ReadFile(filepath.Join(home, ".orch", "trash", name)); err != nil || string(b) != want {
			t.Errorf("%s in the server's trash = %q, %v", name, b, err)
		}
	}
	// The folder itself is refused there too.
	if err := f.Trash(root, ""); err == nil {
		t.Error("Trash of the folder itself was accepted")
	}
}

// Reveal and Open With on a remote folder say they act on this Mac
// only, instead of files.not_added (the qualified root checked against this
// Mac's folders), and touch nothing.
func TestRemoteFolderRevealOpenWithRefuse(t *testing.T) {
	_, s, f, id := folderServer(t)
	dir := seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"Reveal":   f.Reveal(root, "a.txt"),
		"OpenWith": f.OpenWith(root, "a.txt", "default"),
	} {
		if err == nil || !strings.Contains(err.Error(), "server") {
			t.Errorf("%s = %v, want a refusal naming the server", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Errorf("a.txt is gone: %v", err)
	}
}
