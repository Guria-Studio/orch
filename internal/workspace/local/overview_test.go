package local

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
)

func overviewOf(t *testing.T, roots Roots, ask ...string) []workspace.FolderOverview {
	t.Helper()
	got, err := NewFiles(Options{Roots: roots}).Overview(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(ask) {
		t.Fatalf("Overview returned %d entries for %d roots", len(got), len(ask))
	}
	return got
}

func TestOverviewReadsAProjectsCheckoutAndWorktrees(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	gitIn(t, proj, "checkout", "-q", "-B", "main")
	o := overviewOf(t, roots, proj)[0]
	if o.Root != proj || o.ErrorCode != "" {
		t.Fatalf("entry = %+v", o)
	}
	if o.Checkout.Branch != "main" || !o.Checkout.Repo {
		t.Errorf("checkout = %+v; want branch main, repo", o.Checkout)
	}
	if !o.Orch {
		t.Error("Orch = false for an orch project")
	}
	if len(o.Worktrees) != 1 {
		t.Fatalf("worktrees = %+v; want one", o.Worktrees)
	}
	w := o.Worktrees[0]
	if w.TaskID != "T1" || w.Root != wt || w.Branch != "orch/T1" || w.Legacy || w.HeadAt == "" {
		t.Errorf("worktree = %+v; want its headAt set after the commit", w)
	}
	if o.HeadAt == "" || o.PRs.State != "off" || o.PRs.Open == nil || o.Truncated {
		t.Errorf("headAt/prs/truncated = %q %+v %v", o.HeadAt, o.PRs, o.Truncated)
	}
}

func TestOverviewPRsOffWithoutLister(t *testing.T) {
	roots, proj, _ := worktreeFixture(t)
	o := overviewOf(t, roots, proj)[0]
	if o.PRs.State != "off" || o.PRs.Open == nil || len(o.PRs.Open) != 0 {
		t.Errorf("prs = %+v; want off with an empty non-nil Open", o.PRs)
	}
}

func TestOverviewPRsOnePerFolder(t *testing.T) {
	roots, proj, _ := worktreeFixture(t)
	gitIn(t, proj, "worktree", "add", "-q", filepath.Join(filepath.Dir(proj), "proj.worktrees", "T2"), "-b", "orch/T2")
	var calls atomic.Int32
	lister := NewPRLister(PRListerOptions{List: func(context.Context, string, vcs.Config, []string) (vcs.PRList, error) {
		calls.Add(1)
		return vcs.PRList{}, nil
	}})
	got, err := NewFiles(Options{Roots: roots, PRs: lister}).Overview(context.Background(), []string{proj})
	if err != nil {
		t.Fatal(err)
	}
	lister.wait() // the listing runs in the background (F13.5.T3)
	if calls := calls.Load(); calls != 1 {
		t.Errorf("List called %d times for one folder with %d worktrees; want 1", calls, len(got[0].Worktrees))
	}
	if got[0].PRs.State != "pending" || got[0].PRs.Open == nil {
		t.Errorf("prs = %+v; want pending with a non-nil Open", got[0].PRs)
	}
}

func TestOverviewOfAPlainFolderHasNoWorktrees(t *testing.T) {
	isolateGit(t)
	dir := filepath.Join(t.TempDir(), "plain")
	newRepo(t, dir)
	gitIn(t, dir, "checkout", "-q", "-B", "feature/x")
	o := overviewOf(t, fixedRoots(nil, []string{dir}), dir)[0]
	if o.Checkout.Branch != "feature/x" || !o.Checkout.Repo || o.Orch || len(o.Worktrees) != 0 {
		t.Errorf("entry = %+v", o)
	}
	b, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if string(m["worktrees"]) != "[]" {
		t.Errorf("worktrees marshalled as %s; want []", m["worktrees"])
	}
}

func TestOverviewOfAFolderWithoutGit(t *testing.T) {
	dir := t.TempDir()
	o := overviewOf(t, fixedRoots(nil, []string{dir}), dir)[0]
	if o.Checkout.Repo || o.ErrorCode != "" {
		t.Errorf("entry = %+v; want no repo and no error code", o)
	}
}

func TestOverviewRefusesARootNotAdded(t *testing.T) {
	roots, added, outside := addedFolder(t)
	got := overviewOf(t, roots, outside, added, "relative")
	for _, i := range []int{0, 2} {
		if got[i].ErrorCode != "files.not_added" || got[i].Params["root"] != got[i].Root {
			t.Errorf("entry %d = %+v; want files.not_added with its root", i, got[i])
		}
	}
	if got[0].Root != outside || got[2].Root != "relative" {
		t.Errorf("order not kept: %q %q", got[0].Root, got[2].Root)
	}
	if got[1].Root != added || got[1].ErrorCode != "" {
		t.Errorf("the added folder = %+v; want answered", got[1])
	}
}

func TestOverviewRefusesATaskWorktreeAsARoot(t *testing.T) {
	roots, _, wt := worktreeFixture(t)
	o := overviewOf(t, roots, wt)[0]
	if o.ErrorCode != "files.not_added" || o.Params["root"] != wt {
		t.Errorf("entry = %+v; want files.not_added", o)
	}
}

func TestOverviewRefusesTooManyRoots(t *testing.T) {
	ask := make([]string, MaxOverviewRoots+1)
	for i := range ask {
		ask[i] = "/r" + strconv.Itoa(i)
	}
	_, err := NewFiles(Options{}).Overview(context.Background(), ask)
	if code, _ := workspace.CodeOf(err); code != "remote.protocol" {
		t.Errorf("err = %v (code %q); want remote.protocol", err, code)
	}
	if _, err := NewFiles(Options{}).Overview(context.Background(), ask[:MaxOverviewRoots]); err != nil {
		t.Errorf("exactly MaxOverviewRoots roots: %v", err)
	}
}

func TestOverviewPassesOnTheRootsError(t *testing.T) {
	boom := errors.New("registry unreadable")
	roots := func(context.Context) ([]string, []string, error) { return nil, nil, boom }
	if _, err := NewFiles(Options{Roots: roots}).Overview(context.Background(), []string{"/x"}); !errors.Is(err, boom) {
		t.Errorf("err = %v; want the Roots error", err)
	}
}

func TestOverviewOfAVanishedFolderIsThatEntrysCode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	roots := fixedRoots(nil, []string{dir})
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	o := overviewOf(t, roots, dir)[0]
	if o.ErrorCode == "" || o.Root != dir {
		t.Errorf("entry = %+v; want an error code for the vanished folder", o)
	}
}

func TestFolderOverviewJSONShape(t *testing.T) {
	check := func(o workspace.FolderOverview, want, absent []string) {
		t.Helper()
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range want {
			if _, ok := m[k]; !ok {
				t.Errorf("key %q missing from %s", k, b)
			}
		}
		for _, k := range absent {
			if _, ok := m[k]; ok {
				t.Errorf("key %q present in %s", k, b)
			}
		}
	}
	base := workspace.FolderOverview{Root: "/p", Worktrees: []workspace.WorktreeOverview{}, PRs: workspace.PRSummary{State: "off", Open: []workspace.OpenPR{}}}
	check(base, []string{"root", "checkout", "headAt", "orch", "worktrees", "truncated", "prs"}, []string{"errorCode", "params"})
	base.ErrorCode, base.Params = "files.not_added", map[string]string{"root": "/p"}
	check(base, []string{"errorCode", "params"}, nil)
}
