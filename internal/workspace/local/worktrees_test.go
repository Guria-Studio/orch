package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// isolateGit keeps the person's git config out of a test's git calls.
func isolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
}

// gitIn runs git in dir, failing the test on an error.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...) // #nosec G204 -- git with this test's own arguments
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// newRepo is a repository with one commit at dir.
func newRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
}

// fixedRoots is a Roots over fixed lists.
func fixedRoots(projects, others []string) Roots {
	return func(context.Context) ([]string, []string, error) { return projects, others, nil }
}

// worktreeFixture is an orch project P that Roots names, with a commit and
// one task worktree <P>.worktrees/T1 on orch/T1, the layout
// internal/worktree makes.
func worktreeFixture(t *testing.T) (roots Roots, proj, wt string) {
	t.Helper()
	isolateGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj = filepath.Join(base, "proj")
	newRepo(t, proj)
	wt = filepath.Join(base, "proj.worktrees", "T1")
	gitIn(t, proj, "worktree", "add", "-q", wt, "-b", "orch/T1")
	return fixedRoots([]string{proj}, nil), proj, wt
}

func TestListWorktreesListsTaskWorktree(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	list, err := ListWorktrees(context.Background(), roots, proj, MaxWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	want := []workspace.TaskWorktree{{TaskID: "T1", Root: wt, Branch: "orch/T1"}}
	if !reflect.DeepEqual(list.Worktrees, want) || list.Truncated {
		t.Errorf("ListWorktrees = %+v; want %+v", list, want)
	}
	r, err := Admit(context.Background(), roots, wt)
	if err != nil {
		t.Fatalf("Admit worktree = %v", err)
	}
	_ = r.Close()
}

func TestListWorktreesRefusesWhatIsNotAProject(t *testing.T) {
	roots, _, wt := worktreeFixture(t)
	for _, root := range []string{t.TempDir(), wt} {
		_, err := ListWorktrees(context.Background(), roots, root, MaxWorktrees)
		if code, _ := workspace.CodeOf(err); code != "files.not_added" {
			t.Errorf("ListWorktrees(%s) = %v; want files.not_added", root, err)
		}
	}
}

// TestWorktreeRefusalTable: every FR-4 case is refused with a coded error and
// no handle (C1 verification steps 1-6 of arch 001).
func TestWorktreeRefusalTable(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		name  string
		setup func(t *testing.T, proj, wt string) string // the root to try
	}{
		{"a worktree of a project that is not added", func(t *testing.T, proj, _ string) string {
			other := filepath.Join(filepath.Dir(proj), "other")
			newRepo(t, other)
			root := filepath.Join(filepath.Dir(proj), "other.worktrees", "T1")
			gitIn(t, other, "worktree", "add", "-q", root, "-b", "orch/T1")
			return root
		}},
		{"a symlink <P>.worktrees/T9 to another folder", func(t *testing.T, _, wt string) string {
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
			if out, err := exec.Command("cp", "-R", wt, root).CombinedOutput(); err != nil { // #nosec G204 -- cp of temp dirs this test made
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
			newRepo(t, other)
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
		{"a task id that is not one", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T1.lock")
			if err := os.Mkdir(root, 0o750); err != nil {
				t.Fatal(err)
			}
			return root
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			roots, proj, wt := worktreeFixture(t)
			root := tc.setup(t, proj, wt)
			for name, try := range map[string]func() (*os.Root, error){
				"TaskWorktree": func() (*os.Root, error) { return TaskWorktree(context.Background(), roots, root) },
				"Admit":        func() (*os.Root, error) { return Admit(context.Background(), roots, root) },
			} {
				r, err := try()
				if r != nil {
					_ = r.Close()
					t.Fatalf("%s(%s) returned a handle", name, root)
				}
				code, _ := workspace.CodeOf(err)
				if code != "files.not_added" && code != "files.not_a_worktree" {
					t.Fatalf("%s(%s) = %v (code %q); want a coded refusal", name, root, err, code)
				}
			}
			list, _ := ListWorktrees(context.Background(), roots, proj, MaxWorktrees)
			for _, w := range list.Worktrees {
				if w.Root == root {
					t.Errorf("ListWorktrees listed the refused %s", root)
				}
			}
		})
	}
}

func TestWorktreeRelativeLinks(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	root := filepath.Join(filepath.Dir(wt), "T3")
	cmd := exec.Command("git", "-c", "worktree.useRelativePaths=true", "worktree", "add", "-q", root, "-b", "orch/T3") // #nosec G204 -- git worktree add on a temp dir this test made
	cmd.Dir = proj
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git cannot add a worktree with relative links: %v\n%s", err, out)
	}
	body, err := os.ReadFile(filepath.Join(root, ".git")) // #nosec G304 -- t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if target := strings.TrimSpace(strings.TrimPrefix(string(body), "gitdir:")); filepath.IsAbs(target) {
		t.Skip("the installed git does not support worktree.useRelativePaths")
	}
	r, err := TaskWorktree(context.Background(), roots, root)
	if err != nil {
		t.Fatalf("TaskWorktree relative = %v", err)
	}
	_ = r.Close()
	list, err := ListWorktrees(context.Background(), roots, proj, MaxWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Worktrees, func(w workspace.TaskWorktree) bool { return w.Root == root && w.Branch == "orch/T3" }) {
		t.Errorf("ListWorktrees = %+v; want T3 on orch/T3", list)
	}
}

// TestWorktreeBothLayouts: <P>.worktrees and the legacy <P>/.worktrees both
// resolve, and LiveWorktree finds a task in either.
func TestWorktreeBothLayouts(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	legacy := filepath.Join(proj, ".worktrees", "T2")
	gitIn(t, proj, "worktree", "add", "-q", legacy, "-b", "orch/T2")
	for _, root := range []string{wt, legacy} {
		r, err := TaskWorktree(context.Background(), roots, root)
		if err != nil {
			t.Fatalf("TaskWorktree(%s) = %v", root, err)
		}
		_ = r.Close()
	}
	list, err := ListWorktrees(context.Background(), roots, proj, MaxWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	want := []workspace.TaskWorktree{
		{TaskID: "T1", Root: wt, Branch: "orch/T1"},
		{TaskID: "T2", Root: legacy, Branch: "orch/T2", Legacy: true},
	}
	if !reflect.DeepEqual(list.Worktrees, want) || list.Truncated {
		t.Errorf("ListWorktrees = %+v; want %+v", list, want)
	}
	for id, want := range map[string]string{"T1": wt, "T2": legacy} {
		if got, err := LiveWorktree(context.Background(), roots, proj, id); err != nil || got != want {
			t.Errorf("LiveWorktree(%s) = %q, %v; want %q", id, got, err, want)
		}
	}
	if _, err := LiveWorktree(context.Background(), roots, proj, "T4"); err == nil {
		t.Error("LiveWorktree of a task with no worktree must be refused")
	}
}

func TestWorktreeGone(t *testing.T) {
	roots, _, wt := worktreeFixture(t)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	r, err := Admit(context.Background(), roots, wt)
	if r != nil {
		_ = r.Close()
		t.Fatal("a removed worktree returned a handle")
	}
	if code, params := workspace.CodeOf(err); code != "files.worktree_gone" || params["root"] != wt {
		t.Errorf("Admit removed = %v (%q %v); want files.worktree_gone {root}", err, code, params)
	}
}

func TestListWorktreesTruncated(t *testing.T) {
	roots, proj, wt := worktreeFixture(t)
	gitIn(t, proj, "worktree", "add", "-q", filepath.Join(filepath.Dir(wt), "T2"), "-b", "orch/T2")
	list, err := ListWorktrees(context.Background(), roots, proj, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Worktrees) != 1 || !list.Truncated {
		t.Errorf("ListWorktrees over the cap = %+v; want 1 and Truncated", list)
	}
}
