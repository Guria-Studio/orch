package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// orch lands a task and looks for conflicts with its own settings: the
// repository's merge drivers take no part in them, whoever set them.

// merging is a repository with a file of eight lines, and ran, the log its
// configured commands write to.
type merging struct {
	t    *testing.T
	root string
	m    *Manager
	ran  string
}

const eight = "a\nb\nc\nd\ne\nf\ng\nh\n"

func newMerging(t *testing.T) *merging {
	t.Helper()
	r := &merging{t: t, root: newTestRepo(t), ran: filepath.Join(t.TempDir(), "ran")}
	r.commit(r.root, "file.txt", eight)
	r.m = NewManager(r.root, false)
	return r
}

func (r *merging) write(dir, name, body string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *merging) read(dir, name string) string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

func (r *merging) commit(dir, name, body string) {
	r.t.Helper()
	r.write(dir, name, body)
	runGit(r.t, dir, "add", "-A")
	runGit(r.t, dir, "commit", "-qm", "change "+name)
}

// swap replaces one line of file.txt in dir, and commits.
func (r *merging) swap(dir, old, with string) {
	r.t.Helper()
	r.commit(dir, "file.txt", strings.Replace(r.read(dir, "file.txt"), old+"\n", with+"\n", 1))
}

func (r *merging) task(id string, deps ...string) string {
	r.t.Helper()
	wt, _, err := r.m.Create(id, "main", deps...)
	if err != nil {
		r.t.Fatal(err)
	}
	return wt
}

// driver configures, from dir, a merge driver for file.txt that logs and adds
// a line of its own.
func (r *merging) driver(dir string) {
	r.t.Helper()
	runGit(r.t, dir, "config", "merge.mine.driver", "echo driver >> '"+r.ran+"'; echo DRIVER >> %A")
	r.write(filepath.Join(r.root, ".git", "info"), "attributes", "file.txt merge=mine\n")
}

func (r *merging) log() string {
	b, _ := os.ReadFile(r.ran)
	return string(b)
}

func (r *merging) at(ref string) string { return runGit(r.t, r.root, "show", ref+":file.txt") }

func TestLandUsesNoRepositoryDriver(t *testing.T) {
	r := newMerging(t)
	wt := r.task("T-1")
	r.swap(wt, "a", "task")
	r.swap(r.root, "h", "person")
	r.driver(wt)
	if l, err := r.m.LandLocally("T-1", "main", "land"); err != nil || l.Commit == "" {
		t.Fatalf("LandLocally = %+v, %v", l, err)
	}
	if got, want := r.at("main"), "task\nb\nc\nd\ne\nf\ng\nperson\n"; got != want || r.log() != "" {
		t.Errorf("main holds %q, want %q; ran %q", got, want, r.log())
	}
}

func TestReadersUseNoRepositoryDriver(t *testing.T) {
	r := newMerging(t)
	wt1, wt2 := r.task("T-1"), r.task("T-2")
	r.swap(wt1, "c", "one")
	r.swap(wt2, "c", "two")
	r.swap(r.root, "c", "person")
	r.driver(wt1)
	if files, err := r.m.BranchConflicts("T-1", "T-2"); err != nil || strings.Join(files, " ") != "file.txt" {
		t.Errorf("BranchConflicts = %v, %v", files, err)
	}
	if behind, files, err := r.m.BehindBase("T-1", "main"); err != nil || !behind || strings.Join(files, " ") != "file.txt" {
		t.Errorf("BehindBase = %v %v, %v", behind, files, err)
	}
	// A driver that leaves our side as it is would call the branch taken.
	runGit(t, wt1, "config", "merge.mine.driver", "echo driver >> '"+r.ran+"'")
	if r.m.pushedAndTaken("T-1", strings.TrimSpace(runGit(t, r.root, "rev-parse", "main"))) {
		t.Error("pushedAndTaken of a branch never pushed")
	}
	runGit(t, r.root, "update-ref", "refs/remotes/origin/orch/T-1", "orch/T-1")
	if r.m.pushedAndTaken("T-1", strings.TrimSpace(runGit(t, r.root, "rev-parse", "main"))) {
		t.Error("pushedAndTaken says the base holds work it does not")
	}
	if r.log() != "" {
		t.Errorf("ran %q", r.log())
	}
}

// A committed attribute that asks for one of git's own drivers still counts.
func TestLandHonoursACommittedUnion(t *testing.T) {
	r := newMerging(t)
	r.commit(r.root, ".gitattributes", "file.txt merge=union\n")
	wt := r.task("T-1")
	r.swap(wt, "c", "task")
	r.swap(r.root, "c", "person")
	l, err := r.m.LandLocally("T-1", "main", "land")
	if got := r.at("main"); err != nil || l.Commit == "" || !strings.Contains(got, "person\ntask\n") {
		t.Errorf("LandLocally = %+v, %v; main holds %q", l, err, got)
	}
}

func TestMergeTreeInAPartialClone(t *testing.T) {
	r := newMerging(t)
	runGit(t, r.root, "checkout", "-qb", "side")
	r.swap(r.root, "a", "side")
	runGit(t, r.root, "checkout", "-q", "main")
	r.swap(r.root, "h", "person")
	runGit(t, r.root, "config", "uploadpack.allowFilter", "true")
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, "", "clone", "-q", "--filter=blob:none", "file://"+r.root, clone)
	got, err := MergeTree(context.Background(), clone, Merge{Ours: "origin/main", Theirs: "origin/side", Attrs: "origin/main"})
	if err != nil || got.Tree == "" || len(got.Conflicts) > 0 {
		t.Errorf("MergeTree = %+v, %v", got, err)
	}
}

// git's status is read without the repository's file system monitor, which
// only says where to look.
func TestOrchRunsNoFSMonitor(t *testing.T) {
	r := newMerging(t)
	wt := r.task("T-1")
	runGit(t, wt, "config", "core.fsmonitor", "echo fsmonitor >> '"+r.ran+"'; false")
	r.write(wt, "file.txt", "task\n")
	if dirty, err := r.m.Uncommitted("T-1"); err != nil || !dirty {
		t.Fatalf("Uncommitted = %v, %v", dirty, err)
	}
	if _, err := r.m.CommitPending("T-1", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.LandLocally("T-1", "main", "land"); err != nil {
		t.Fatal(err)
	}
	r.task("T-2")
	if r.log() != "" {
		t.Errorf("ran %q", r.log())
	}
}

// A merge made in the worktree with the repository's settings says when it is
// not the one orch's own make, so what follows can have it reviewed.
func TestMergeBaseSaysWhenTheMergeIsNotOrchs(t *testing.T) {
	for _, tt := range []struct {
		name          string
		driver        bool
		ahead, unlike bool
	}{
		{"a plain merge", false, true, false},
		{"a driver changed the content", true, true, true},
		{"a fast-forward", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newMerging(t)
			wt := r.task("T-1")
			if tt.ahead {
				r.swap(wt, "a", "task")
			}
			r.swap(r.root, "h", "person")
			if tt.driver {
				r.driver(wt)
			}
			res, err := r.m.MergeBase("T-1", "main")
			if err != nil || !res.Moved || len(res.Conflicts) > 0 || res.Unlike != tt.unlike {
				t.Errorf("MergeBase = %+v, %v; want Unlike %v", res, err, tt.unlike)
			}
		})
	}
}
