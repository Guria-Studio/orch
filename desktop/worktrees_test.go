package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// worktreeFixture is an added orch project P with a commit and one task
// worktree <P>.worktrees/T1 on orch/T1, the layout internal/worktree makes.
func worktreeFixture(t *testing.T) (p *Projects, proj, wt string) {
	t.Helper()
	isolateGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj = filepath.Join(base, "proj")
	copyProject(t, proj)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = proj
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	wt = filepath.Join(base, "proj.worktrees", "T1")
	git("worktree", "add", "-q", wt, "-b", "orch/T1")
	p = newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(proj); err != nil {
		t.Fatal(err)
	}
	return p, proj, wt
}

func TestWorktreesListsTaskWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	f := &Files{projects: p}
	list, err := f.Worktrees(proj)
	if err != nil {
		t.Fatal(err)
	}
	want := []TaskWorktree{{TaskID: "T1", Root: wt, Branch: "orch/T1"}}
	if !reflect.DeepEqual(list.Worktrees, want) || list.Truncated {
		t.Errorf("Worktrees = %+v; want %+v", list, want)
	}
}

func TestWorktreeRootIsBrowsableAndWritable(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	f := &Files{projects: p}
	paths, others := p.portfolioRoots()
	status := p.Status().Paths

	entries, err := f.List(wt, "")
	if err != nil || len(entries) == 0 {
		t.Fatalf("List worktree = %v, %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(wt, "tasks.json")); err == nil {
		if c, err := f.Read(wt, "tasks.json"); err != nil || c.Text == "" {
			t.Errorf("Read worktree = %+v, %v", c, err)
		}
	} else {
		t.Fatalf("fixture has no tasks.json in the worktree: %v", err)
	}
	if _, err := f.Write(wt, "note.txt", "hello\n", ""); err != nil {
		t.Fatalf("Write worktree: %v", err)
	}
	if c, err := f.Read(wt, "note.txt"); err != nil || c.Text != "hello\n" {
		t.Errorf("Read back = %+v, %v", c, err)
	}

	// FR-5: opening a worktree adds nothing to the portfolio.
	paths2, others2 := p.portfolioRoots()
	if !reflect.DeepEqual(paths, paths2) || !reflect.DeepEqual(others, others2) || !reflect.DeepEqual(status, p.Status().Paths) {
		t.Errorf("portfolio changed: %v %v -> %v %v, paths %v -> %v", paths, others, paths2, others2, status, p.Status().Paths)
	}
}

func TestWorktreeRefusals(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	f := &Files{projects: p}

	stranger := t.TempDir()
	_, err := f.List(stranger, "")
	if code, _ := codeOf(err); code != "files.not_added" {
		t.Errorf("List stranger = %v; want files.not_added", err)
	}
	if _, err := f.Worktrees(stranger); err == nil {
		t.Error("Worktrees on a folder that is not an added project must be refused")
	}
	if _, err := f.Worktrees(wt); err == nil {
		t.Error("Worktrees on a worktree root must be refused")
	}

	// The browser's local-file route never serves a worktree.
	b := newBrowser(p)
	if _, err := b.FileURL(wt, "tasks.json"); err == nil {
		t.Error("FileURL on a worktree root must be refused")
	}
}

// gitIn runs git in dir, failing the test on an error.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// otherRepo is a repository with one commit at dir, not added to orch.
func otherRepo(t *testing.T, dir string) {
	t.Helper()
	copyProject(t, dir)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
}

// TestWorktreeRefusalTable: every FR-4 case is refused with a coded error and
// no handle (C1 verification steps 1-6).
func TestWorktreeRefusalTable(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		name  string
		setup func(t *testing.T, proj, wt string) string // the root to try
	}{
		{"a worktree of a project that is not added", func(t *testing.T, proj, _ string) string {
			other := filepath.Join(filepath.Dir(proj), "other")
			otherRepo(t, other)
			root := filepath.Join(filepath.Dir(proj), "other.worktrees", "T1")
			gitIn(t, other, "worktree", "add", "-q", root, "-b", "orch/T1")
			return root
		}},
		{"a symlink <P>.worktrees/T9 to another folder", func(t *testing.T, proj, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T9")
			if err := os.Symlink(wt, root); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"a <P>.worktrees that is itself a symlink", func(t *testing.T, proj, wt string) string {
			dir := filepath.Dir(wt)
			moved := filepath.Join(filepath.Dir(proj), "elsewhere")
			if err := os.Rename(dir, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, dir); err != nil {
				t.Fatal(err)
			}
			return wt
		}},
		{"the <P>.worktrees folder as the root", func(_ *testing.T, _, wt string) string {
			return filepath.Dir(wt)
		}},
		{"a root with .. that leaves a worktree", func(_ *testing.T, _, wt string) string {
			return wt + sep + ".." + sep + "T1"
		}},
		{"a root with .. that leaves the worktrees folder", func(_ *testing.T, _, wt string) string {
			return filepath.Dir(wt) + sep + ".." + sep + "proj"
		}},
		{"a plain folder under <P>.worktrees", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T5")
			if err := os.Mkdir(root, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o600); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"a copy (cp -R) of a real worktree", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T6")
			if out, err := exec.Command("cp", "-R", wt, root).CombinedOutput(); err != nil {
				t.Fatalf("cp: %v\n%s", err, out)
			}
			return root
		}},
		{"a worktree whose back-pointer names another path", func(t *testing.T, proj, wt string) string {
			back := filepath.Join(proj, ".git", "worktrees", "T1", "gitdir")
			if err := os.WriteFile(back, []byte(filepath.Join(filepath.Dir(proj), "nowhere", ".git")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return wt
		}},
		{"a worktree of another repository moved under <P>.worktrees", func(t *testing.T, proj, wt string) string {
			other := filepath.Join(filepath.Dir(proj), "other")
			otherRepo(t, other)
			made := filepath.Join(filepath.Dir(proj), "made", "T7")
			gitIn(t, other, "worktree", "add", "-q", made, "-b", "orch/T7")
			root := filepath.Join(filepath.Dir(wt), "T7")
			if err := os.Rename(made, root); err != nil {
				t.Fatal(err)
			}
			gitIn(t, other, "worktree", "repair", root)
			return root
		}},
		{"a .git that is a symlink", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T8")
			if err := os.Mkdir(root, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(wt, ".git"), filepath.Join(root, ".git")); err != nil {
				t.Fatal(err)
			}
			return root
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, proj, wt := worktreeFixture(t)
			root := tc.setup(t, proj, wt)
			r, err := p.taskWorktree(root)
			if r != nil {
				_ = r.Close()
				t.Fatalf("taskWorktree(%s) returned a handle", root)
			}
			code, _ := codeOf(err)
			if code != "files.not_added" && code != "files.not_a_worktree" {
				t.Fatalf("taskWorktree(%s) = %v (code %q); want a coded refusal", root, err, code)
			}
			f := &Files{projects: p}
			if _, err := f.List(root, ""); err == nil {
				t.Errorf("List(%s) was allowed", root)
			}
			list, _ := f.Worktrees(proj)
			for _, w := range list.Worktrees {
				if w.Root == root {
					t.Errorf("Worktrees listed the refused %s", root)
				}
			}
		})
	}
}

func TestWorktreeRelativeLinks(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	root := filepath.Join(filepath.Dir(wt), "T3")
	cmd := exec.Command("git", "-c", "worktree.useRelativePaths=true", "worktree", "add", "-q", root, "-b", "orch/T3")
	cmd.Dir = proj
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git cannot add a worktree with relative links: %v\n%s", err, out)
	}
	body, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if target := strings.TrimSpace(strings.TrimPrefix(string(body), "gitdir:")); filepath.IsAbs(target) {
		t.Skip("the installed git does not support worktree.useRelativePaths")
	}
	r, err := p.taskWorktree(root)
	if err != nil {
		t.Fatalf("taskWorktree relative = %v", err)
	}
	_ = r.Close()
	list, err := (&Files{projects: p}).Worktrees(proj)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Worktrees, func(w TaskWorktree) bool { return w.Root == root && w.Branch == "orch/T3" }) {
		t.Errorf("Worktrees = %+v; want T3 on orch/T3", list)
	}
}

func TestWorktreeLegacyLayout(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	legacy := filepath.Join(proj, ".worktrees", "T2")
	gitIn(t, proj, "worktree", "add", "-q", legacy, "-b", "orch/T2")
	r, err := p.taskWorktree(legacy)
	if err != nil {
		t.Fatalf("taskWorktree legacy = %v", err)
	}
	_ = r.Close()
	list, err := (&Files{projects: p}).Worktrees(proj)
	if err != nil {
		t.Fatal(err)
	}
	want := []TaskWorktree{
		{TaskID: "T1", Root: wt, Branch: "orch/T1"},
		{TaskID: "T2", Root: legacy, Branch: "orch/T2", Legacy: true},
	}
	if !reflect.DeepEqual(list.Worktrees, want) || list.Truncated {
		t.Errorf("Worktrees = %+v; want %+v", list, want)
	}
}

func TestWorktreeGone(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	r, err := p.taskWorktree(wt)
	if r != nil {
		_ = r.Close()
		t.Fatal("a removed worktree returned a handle")
	}
	if code, params := codeOf(err); code != "files.worktree_gone" || params["root"] != wt {
		t.Errorf("taskWorktree removed = %v (%q %v); want files.worktree_gone {root}", err, code, params)
	}
	_, err = (&Files{projects: p}).List(wt, "")
	if code, _ := codeOf(err); code != "files.worktree_gone" {
		t.Errorf("List removed = %v; want files.worktree_gone", err)
	}
}

func TestWorktreesTruncated(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	gitIn(t, proj, "worktree", "add", "-q", filepath.Join(filepath.Dir(wt), "T2"), "-b", "orch/T2")
	old := maxWorktrees
	maxWorktrees = 1
	t.Cleanup(func() { maxWorktrees = old })
	list, err := (&Files{projects: p}).Worktrees(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Worktrees) != 1 || !list.Truncated {
		t.Errorf("Worktrees over the cap = %+v; want 1 and Truncated", list)
	}
}
