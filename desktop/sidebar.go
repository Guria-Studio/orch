package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// HostState is how one host answered a Snapshot (docs/arch/005, C4).
type HostState struct {
	Host      string            `json:"host"` // "local" | server id
	OK        bool              `json:"ok"`
	ErrorCode string            `json:"errorCode,omitempty"` // remote.offline | remote.protocol | remote.timeout | …
	Params    map[string]string `json:"params,omitempty"`    // remote.offline carries since
}

// SidebarSnapshot is the sidebar's view of every folder it was asked about.
type SidebarSnapshot struct {
	At      string                     `json:"at"`      // RFC 3339 UTC
	Folders []workspace.FolderOverview `json:"folders"` // asked order; a not-ok host's folders are absent
	Hosts   []HostState                `json:"hosts"`   // one per host asked, "local" first
}

// overviewDeadline bounds each server's batch: a server that does not answer
// in time is remote.timeout and the rest of the sidebar is not held for it.
const overviewDeadline = 5 * time.Second

// sidebarLocal names this Mac in HostState.
const sidebarLocal = "local"

// Sidebar is the sidebar's one bound read (bound as a service): every folder
// on every host in one call. It keeps no state and reads neither tasks nor
// conversations (arch 005, D1).
type Sidebar struct {
	projects *Projects
	router   *router
	// folder resolves a root to its host; nil is router.folder. Tests swap it
	// to hand a server a fake workspace.Host.
	folder func(root string) (h workspace.Host, path string, remote bool, err error)
	// deadline bounds a server's batch; 0 is overviewDeadline.
	deadline time.Duration
	// prs lists this Mac's open pull requests; tests replace it.
	prs *local.PRLister
}

func newSidebar(projects *Projects, rt *router) *Sidebar {
	return &Sidebar{projects: projects, router: rt, prs: local.NewPRLister(local.PRListerOptions{List: vcs.ListOpenPRs, Env: os.Environ(), Clock: time.Now})}
}

// batch is the roots one host answers: idx are their places in the asked list.
type batch struct {
	host  workspace.Host // nil for the local batch
	roots []string       // the host's own paths
	idx   []int
}

// Snapshot is bound: the overview of every root, local ones from this Mac and
// remote ones from their servers, concurrently. A folder the person did not
// add is its own entry with files.not_added; a host that fails is a HostState
// that is not ok and its folders are left out, never an error of the call.
func (s *Sidebar) Snapshot(roots []string) SidebarSnapshot {
	snap := SidebarSnapshot{
		At:      time.Now().UTC().Format(time.RFC3339),
		Folders: []workspace.FolderOverview{},
		Hosts:   []HostState{},
	}
	if len(roots) == 0 {
		return snap
	}

	entries := make([]*workspace.FolderOverview, len(roots))
	localBatch := &batch{}
	servers := map[string]*batch{}
	var order []string                // server ids, first appearance
	failed := map[string]*HostState{} // server id → why the host could not be asked

	resolve := s.folder
	if resolve == nil {
		resolve = s.router.folder
	}
	for i, root := range roots {
		h, path, remote, err := resolve(root)
		if !remote && err == nil {
			localBatch.roots = append(localBatch.roots, root)
			localBatch.idx = append(localBatch.idx, i)
			continue
		}
		sid, _, _, perr := workspace.ParseRoot(root)
		if perr != nil || sid == "" {
			// No server to name: the folder carries the refusal.
			entries[i] = refused(root, err, perr)
			continue
		}
		if _, ok := servers[sid]; !ok {
			servers[sid] = &batch{}
			order = append(order, sid)
		}
		if err != nil {
			if code, _ := workspace.CodeOf(err); code == "files.not_added" {
				entries[i] = refused(root, err, nil)
			} else if failed[sid] == nil {
				failed[sid] = notOK(sid, err)
			}
			continue
		}
		b := servers[sid]
		b.host = h
		b.roots = append(b.roots, path)
		b.idx = append(b.idx, i)
	}

	var (
		wg      sync.WaitGroup
		localSt *HostState
		states  = map[string]*HostState{}
		mu      sync.Mutex
	)
	if len(localBatch.idx) > 0 {
		wg.Go(func() {
			st := s.runLocal(localBatch, entries)
			mu.Lock()
			localSt = st
			mu.Unlock()
		})
	}
	for _, sid := range order {
		b := servers[sid]
		if failed[sid] != nil || len(b.idx) == 0 {
			continue
		}
		wg.Go(func() {
			st := s.runServer(sid, b, entries)
			mu.Lock()
			states[sid] = st
			mu.Unlock()
		})
	}
	wg.Wait()

	if len(localBatch.idx) > 0 {
		snap.Hosts = append(snap.Hosts, *localSt)
	}
	dropped := map[int]bool{}
	for _, sid := range order {
		st := failed[sid]
		if st == nil {
			st = states[sid]
		}
		if st == nil { // only refused folders: nothing was sent, the host is fine
			st = &HostState{Host: sid, OK: true}
		}
		snap.Hosts = append(snap.Hosts, *st)
		if !st.OK {
			for _, i := range servers[sid].idx {
				dropped[i] = true
			}
		}
	}
	if localSt != nil && !localSt.OK {
		for _, i := range localBatch.idx {
			dropped[i] = true
		}
	}
	for i, e := range entries {
		if e == nil || dropped[i] {
			continue
		}
		snap.Folders = append(snap.Folders, *e)
	}
	return snap
}

// runLocal asks this Mac's Files about its roots, filling entries.
func (s *Sidebar) runLocal(b *batch, entries []*workspace.FolderOverview) *HostState {
	var roots local.Roots
	if s.projects != nil {
		roots = s.projects.roots
	}
	f := local.NewFiles(local.Options{Roots: roots, PRs: s.prs})
	got, err := f.Overview(context.Background(), b.roots)
	if err != nil {
		return notOK(sidebarLocal, err)
	}
	if len(got) != len(b.idx) {
		return notOK(sidebarLocal,workspace.NewCoded("remote.protocol", "overview answered for the wrong roots", "detail", "wrong count"))
	}
	for k, i := range b.idx {
		e := got[k]
		entries[i] = &e
	}
	return &HostState{Host: sidebarLocal, OK: true}
}

// runServer asks one server's Files about its paths under overviewDeadline.
func (s *Sidebar) runServer(sid string, b *batch, entries []*workspace.FolderOverview) *HostState {
	d := s.deadline
	if d <= 0 {
		d = overviewDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	got, err := b.host.Files().Overview(ctx, b.roots)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			if code, _ := workspace.CodeOf(err); code == "" {
				err = workspace.NewCoded("remote.timeout", "the server did not answer in time", "server", sid)
			}
		}
		return notOK(sid, err)
	}
	if len(got) != len(b.idx) {
		return notOK(sid, workspace.NewCoded("remote.protocol", "overview answered for the wrong roots", "detail", "wrong count"))
	}
	for k, i := range b.idx {
		e := got[k]
		entries[i] = &e
	}
	return &HostState{Host: sid, OK: true}
}

// notOK is host's state when err kept it from answering: err's code and
// params when it is coded, remote.protocol otherwise.
func notOK(host string, err error) *HostState {
	code, params := workspace.CodeOf(err)
	if code == "" {
		code, params = "remote.protocol", map[string]string{"detail": "unexpected error"}
	}
	return &HostState{Host: host, ErrorCode: code, Params: params}
}

// refused is the entry of a root the router would not send: its code, and
// nothing else. perr is the error of reading the root itself, when err is
// none.
func refused(root string, err, perr error) *workspace.FolderOverview {
	if err == nil {
		err = perr
	}
	code, params := workspace.CodeOf(err)
	if code == "" {
		code, params = "files.unreadable", map[string]string{"root": root}
	}
	return &workspace.FolderOverview{
		Root:      root,
		Worktrees: []workspace.WorktreeOverview{},
		PRs:      workspace.PRSummary{State: "off", Open: []workspace.OpenPR{}},
		ErrorCode: code,
		Params:    params,
	}
}
