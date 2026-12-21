package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// sidebarFiles is a server's Files that answers Overview only.
type sidebarFiles struct {
	workspace.Files
	mu    sync.Mutex
	asked [][]string
	fn    func(ctx context.Context, roots []string) ([]workspace.FolderOverview, error)
}

func (f *sidebarFiles) Overview(ctx context.Context, roots []string) ([]workspace.FolderOverview, error) {
	f.mu.Lock()
	f.asked = append(f.asked, slices.Clone(roots))
	f.mu.Unlock()
	return f.fn(ctx, roots)
}

// sidebarHost is a server's Host that serves its Files only.
type sidebarHost struct {
	workspace.Host
	files *sidebarFiles
}

func (h sidebarHost) Files() workspace.Files { return h.files }

const (
	srvA = "aaaaaaaa"
	srvB = "bbbbbbbb"
)

// echoServer answers each path with a clean entry whose root is qualified, as
// the remote client does.
func echoServer(sid string) *sidebarFiles {
	return &sidebarFiles{fn: func(_ context.Context, roots []string) ([]workspace.FolderOverview, error) {
		out := make([]workspace.FolderOverview, len(roots))
		for i, r := range roots {
			out[i] = workspace.FolderOverview{Root: workspace.QualifyRoot(sid, r), Worktrees: []workspace.WorktreeOverview{}}
		}
		return out, nil
	}}
}

// sidebarOver is a Sidebar over p whose remote roots resolve to hosts, the
// roots in allowed being the only ones its servers' folders hold.
func sidebarOver(p *Projects, hosts map[string]*sidebarFiles, allowed ...string) *Sidebar {
	s := newSidebar(p, nil)
	s.folder = func(root string) (workspace.Host, string, bool, error) {
		sid, path, remote, err := workspace.ParseRoot(root)
		if err != nil {
			return nil, "", true, err
		}
		if !remote {
			return nil, root, false, nil
		}
		if !slices.Contains(allowed, root) {
			return nil, "", true, local.ErrNotAdded(root)
		}
		return sidebarHost{files: hosts[sid]}, path, true, nil
	}
	return s
}

func TestSnapshotReadsLocalFolders(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	gitIn(t, proj, "checkout", "-q", "-B", "main")
	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.MkdirAll(plain, 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, plain, "init", "-q")
	gitIn(t, plain, "checkout", "-q", "-B", "feature/x")
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}
	never := t.TempDir()

	snap := newSidebar(p, nil).Snapshot([]string{proj, plain, never})

	if len(snap.Hosts) != 1 || snap.Hosts[0].Host != "local" || !snap.Hosts[0].OK || snap.Hosts[0].ErrorCode != "" {
		t.Fatalf("hosts = %+v; want local ok", snap.Hosts)
	}
	if _, err := time.Parse(time.RFC3339, snap.At); err != nil {
		t.Errorf("At = %q: %v", snap.At, err)
	}
	if len(snap.Folders) != 3 {
		t.Fatalf("folders = %+v; want three", snap.Folders)
	}
	f := snap.Folders[0]
	if f.Root != proj || f.ErrorCode != "" || !f.Orch || f.Checkout.Branch != "main" || !f.Checkout.Repo {
		t.Errorf("project = %+v", f)
	}
	if len(f.Worktrees) != 1 || f.Worktrees[0].TaskID != "T1" || f.Worktrees[0].Root != wt || f.Worktrees[0].Branch != "orch/T1" {
		t.Errorf("project worktrees = %+v", f.Worktrees)
	}
	g := snap.Folders[1]
	if g.Root != plain || g.ErrorCode != "" || g.Orch || g.Checkout.Branch != "feature/x" || len(g.Worktrees) != 0 {
		t.Errorf("plain folder = %+v", g)
	}
	h := snap.Folders[2]
	if h.Root != never || h.ErrorCode != "files.not_added" {
		t.Errorf("folder never added = %+v; want files.not_added", h)
	}
}

func TestSnapshotKeepsTheAskedOrder(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	plain := filepath.Join(t.TempDir(), "plain")
	otherRepo(t, plain)
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}
	srv := echoServer(srvA)
	r1, r2 := "remote://"+srvA+"/srv/one", "remote://"+srvA+"/srv/two"
	s := sidebarOver(p, map[string]*sidebarFiles{srvA: srv}, r1, r2)

	ask := []string{r1, plain, "remote://" + srvA + "/srv/zzz", proj, r2}
	snap := s.Snapshot(ask)

	var got []string
	for _, f := range snap.Folders {
		got = append(got, f.Root)
	}
	if !slices.Equal(got, ask) {
		t.Errorf("roots = %v; want %v", got, ask)
	}
	if len(snap.Hosts) != 2 || snap.Hosts[0].Host != "local" || snap.Hosts[1].Host != srvA {
		t.Errorf("hosts = %+v; want local then %s", snap.Hosts, srvA)
	}
	if want := [][]string{{"/srv/one", "/srv/two"}}; len(srv.asked) != 1 || !slices.Equal(srv.asked[0], want[0]) {
		t.Errorf("the server was asked %v; want one batch %v", srv.asked, want)
	}
}

func TestSnapshotRemoteRootNotAddedIsAFolderEntry(t *testing.T) {
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	srv := echoServer(srvA)
	outside := "remote://" + srvA + "/srv/outside"
	s := sidebarOver(p, map[string]*sidebarFiles{srvA: srv})

	snap := s.Snapshot([]string{outside})

	if len(snap.Folders) != 1 || snap.Folders[0].Root != outside || snap.Folders[0].ErrorCode != "files.not_added" {
		t.Fatalf("folders = %+v; want one files.not_added entry", snap.Folders)
	}
	if len(srv.asked) != 0 {
		t.Errorf("the server was sent %v; want nothing", srv.asked)
	}
	if len(snap.Hosts) != 1 || snap.Hosts[0].Host != srvA || !snap.Hosts[0].OK {
		t.Errorf("hosts = %+v; the server itself is fine", snap.Hosts)
	}
}

func TestSnapshotServerProtocolErrorIsANotOKHost(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	srv := &sidebarFiles{fn: func(context.Context, []string) ([]workspace.FolderOverview, error) {
		return nil, workspace.NewCoded("remote.protocol", "not implemented", "detail", "not implemented")
	}}
	r := "remote://" + srvA + "/srv/one"
	s := sidebarOver(p, map[string]*sidebarFiles{srvA: srv}, r)

	snap := s.Snapshot([]string{r, proj})

	if len(snap.Hosts) != 2 || snap.Hosts[0].Host != "local" || !snap.Hosts[0].OK {
		t.Fatalf("hosts = %+v", snap.Hosts)
	}
	h := snap.Hosts[1]
	if h.Host != srvA || h.OK || h.ErrorCode != "remote.protocol" || h.Params["detail"] != "not implemented" {
		t.Errorf("server state = %+v; want not ok with remote.protocol", h)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].Root != proj {
		t.Errorf("folders = %+v; want the local one only", snap.Folders)
	}
}

func TestSnapshotServerPastTheDeadlineIsTimeout(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	srv := &sidebarFiles{fn: func(ctx context.Context, _ []string) ([]workspace.FolderOverview, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	r := "remote://" + srvB + "/srv/one"
	s := sidebarOver(p, map[string]*sidebarFiles{srvB: srv}, r)
	s.deadline = 5 * time.Millisecond

	snap := s.Snapshot([]string{r, proj})

	if len(snap.Hosts) != 2 || !snap.Hosts[0].OK {
		t.Fatalf("hosts = %+v", snap.Hosts)
	}
	if h := snap.Hosts[1]; h.Host != srvB || h.OK || h.ErrorCode != "remote.timeout" {
		t.Errorf("server state = %+v; want not ok with remote.timeout", h)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].Root != proj || snap.Folders[0].ErrorCode != "" {
		t.Errorf("folders = %+v; the local batch still answers", snap.Folders)
	}
}

// F13.1.T1: the Sidebar's PRLister answers pending first, then the listing.
func TestSnapshotPRsPendingThenListed(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	gitIn(t, proj, "checkout", "-q", "-B", "main")
	var calls atomic.Int32
	listed := make(chan struct{})
	s := newSidebar(p, nil)
	s.prs = local.NewPRLister(local.PRListerOptions{List: func(context.Context, string, vcs.Config, []string) (vcs.PRList, error) {
		if calls.Add(1) == 1 {
			close(listed)
		}
		return vcs.PRList{PRs: []vcs.OpenPR{{Number: 7, URL: "https://x/7", Title: "t", Branch: "main"}}}, nil
	}})

	first := s.Snapshot([]string{proj}).Folders[0]
	if first.PRs.State != "pending" || len(first.PRs.Open) != 0 {
		t.Fatalf("first prs = %+v; want pending", first.PRs)
	}
	// The listing runs in the background (F13.5.T3): once List has been
	// called, the result lands as soon as it returns.
	<-listed
	second := first
	for deadline := time.Now().Add(5 * time.Second); second.PRs.State == "pending" && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
		second = s.Snapshot([]string{proj}).Folders[0]
	}
	if second.PRs.State != "ok" || len(second.PRs.Open) != 1 || second.PRs.Open[0].Number != 7 || second.PRs.Open[0].Branch != "main" {
		t.Fatalf("second prs = %+v; want ok with the PR on main", second.PRs)
	}
	if calls := calls.Load(); calls != 1 {
		t.Errorf("List called %d times; want 1", calls)
	}
}

func TestSnapshotPlainFolderPRsOff(t *testing.T) {
	isolateGit(t)
	plain := t.TempDir()
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}
	f := newSidebar(p, nil).Snapshot([]string{plain}).Folders[0]
	if f.PRs.State != "off" || f.HeadAt != "" || f.PRs.Open == nil || len(f.PRs.Open) != 0 {
		t.Errorf("entry = %+v; want prs off, headAt empty, open []", f)
	}
}

func TestSnapshotOfNothing(t *testing.T) {
	snap := newSidebar(newProjects(Settings{}), nil).Snapshot(nil)
	if snap.Folders == nil || snap.Hosts == nil || len(snap.Folders) != 0 || len(snap.Hosts) != 0 {
		t.Fatalf("snapshot = %+v; want empty, not nil", snap)
	}
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if string(m["folders"]) != "[]" || string(m["hosts"]) != "[]" {
		t.Errorf("marshalled folders %s hosts %s; want []", m["folders"], m["hosts"])
	}
}
