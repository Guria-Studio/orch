package main

import (
	"path/filepath"
	"testing"
)

// F12.5.T1: Sidebar.Snapshot over a real server (the in-process daemon behind
// the pipe dialer) and a local folder.

// remoteProjectFixture is a git project on the server's side with one task
// worktree <P>.worktrees/T1 on orch/T1, added to the server through AddFolder.
// It returns the qualified roots of the project and of the worktree.
func remoteProjectFixture(t *testing.T, s *Servers, id string) (root, wtRoot string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(base, "app")
	otherRepo(t, proj)
	wt := filepath.Join(base, "app.worktrees", "T1")
	gitIn(t, proj, "worktree", "add", "-q", wt, "-b", "orch/T1")
	root, err = s.AddFolder(id, proj)
	if err != nil {
		t.Fatal(err)
	}
	return root, "remote://" + id + wt
}

func TestSnapshotThroughAServer(t *testing.T) {
	isolateGit(t)
	p, s, _, id := folderServer(t)
	root, wtRoot := remoteProjectFixture(t, s, id)
	sb := newSidebar(p, newRouter(nil, s))

	snap := sb.Snapshot([]string{root})

	if len(snap.Hosts) != 1 || snap.Hosts[0].Host != id || !snap.Hosts[0].OK || snap.Hosts[0].ErrorCode != "" {
		t.Fatalf("hosts = %+v; want the server ok", snap.Hosts)
	}
	if len(snap.Folders) != 1 {
		t.Fatalf("folders = %+v; want one", snap.Folders)
	}
	f := snap.Folders[0]
	if f.Root != root || f.ErrorCode != "" || !f.Orch || !f.Checkout.Repo {
		t.Errorf("folder = %+v; want the qualified root %s, an orch project in a repo", f, root)
	}
	if len(f.Worktrees) != 1 || f.Worktrees[0].TaskID != "T1" || f.Worktrees[0].Branch != "orch/T1" || f.Worktrees[0].Root != wtRoot {
		t.Errorf("worktrees = %+v; want T1 on orch/T1 at %s", f.Worktrees, wtRoot)
	}
}

func TestSnapshotOfADroppedServerIsOffline(t *testing.T) {
	isolateGit(t)
	p, s, _, id := folderServer(t)
	root, _ := remoteProjectFixture(t, s, id)
	local := filepath.Join(t.TempDir(), "local")
	otherRepo(t, local)
	if err := p.Add(local); err != nil {
		t.Fatal(err)
	}
	sb := newSidebar(p, newRouter(nil, s))

	if err := s.Disconnect(id); err != nil {
		t.Fatal(err)
	}
	snap := sb.Snapshot([]string{root, local})

	if len(snap.Hosts) != 2 || snap.Hosts[0].Host != "local" || !snap.Hosts[0].OK {
		t.Fatalf("hosts = %+v; want local ok first", snap.Hosts)
	}
	if h := snap.Hosts[1]; h.Host != id || h.OK || h.ErrorCode != "remote.offline" {
		t.Errorf("server state = %+v; want not ok with remote.offline", h)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].Root != local || snap.Folders[0].ErrorCode != "" {
		t.Errorf("folders = %+v; want the local one answered and the server's left out", snap.Folders)
	}
}
