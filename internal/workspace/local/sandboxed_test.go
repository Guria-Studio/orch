package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func TestSandboxedTaskFolderRunsNoGit(t *testing.T) {
	roots, proj, wt := taskFixture(t)
	ran := filepath.Join(t.TempDir(), "ran")
	gitIn(t, proj, "config", "filter.x.clean", "touch "+ran+"; cat")
	sub := filepath.Join(wt, "sub")
	for path, body := range map[string]string{
		filepath.Join(wt, ".gitattributes"): "* filter=x\n",
		filepath.Join(wt, "new.txt"):        "new\n",
		filepath.Join(sub, "a"):             "a\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, proj, "branch", "-f", "main")
	setConfig(t, proj, "dispatch:\n  sandbox: true\n")
	g := newTD(roots)
	ctx := context.Background()

	const code = "git.sandboxed_folder"
	for _, root := range []string{wt, sub} {
		if _, err := RunGit(ctx, GitCall{Dir: root, Args: []string{"status"}, Timeout: gitReadTimeout, MaxOut: 1024}); err != errSandboxedFolder {
			t.Errorf("git in %s: %v", root, err)
		}
	}
	if st := g.Status(ctx, wt); st.ErrorCode != code {
		t.Errorf("Status = %+v", st)
	}
	_, diffErr := g.Diff(ctx, wt, "new.txt", false, 3)
	_, discardErr := g.PrepareDiscard(ctx, wt, "new.txt")
	for name, err := range map[string]error{
		"Diff": diffErr, "PrepareDiscard": discardErr,
		"Stage": g.Stage(ctx, wt, []string{"new.txt"}), "StageAll": g.StageAll(ctx, wt), "UnstageAll": g.UnstageAll(ctx, wt),
	} {
		if got, _ := workspace.CodeOf(err); got != code {
			t.Errorf("%s = %v, want %s", name, err, code)
		}
	}
	if res := g.Commit(ctx, wt, "m"); res.OK {
		t.Errorf("Commit = %+v", res)
	}
	src := g.TaskSource(proj, "T1")
	if src.Kind != "branch" || !src.LiveOff || src.WorktreeGone || src.Root != "" {
		t.Errorf("TaskSource = %+v; want the branch, live changes off", src)
	}
	if list := g.TaskDiff(proj, "T1"); list.Error != "" {
		t.Errorf("TaskDiff = %+v", list)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the filter ran")
	}
	// The project's own folder is not a task's.
	if st := g.Status(ctx, proj); st.Error != "" {
		t.Errorf("Status of the project = %+v", st)
	}

	// The layout orch used before.
	legacy := filepath.Join(proj, ".worktrees", "T1")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, proj, "worktree", "move", wt, legacy)
	if !sandboxedTask(legacy) {
		t.Error("the legacy layout is not covered")
	}
}

func TestSandboxOffTaskFolderIsLive(t *testing.T) {
	roots, proj, wt := taskFixture(t)
	g := newTD(roots)
	if st := g.Status(context.Background(), wt); st.Error != "" || !st.IsRepo {
		t.Errorf("Status = %+v", st)
	}
	if src := g.TaskSource(proj, "T1"); src.Kind != "worktree" || src.LiveOff {
		t.Errorf("TaskSource = %+v", src)
	}
}

// Search and the file list of a sandboxed task's folder walk it, with no git.
func TestSandboxedTaskFolderIsStillListedAndSearched(t *testing.T) {
	roots, proj, wt := taskFixture(t)
	if err := os.WriteFile(filepath.Join(wt, "note.txt"), []byte("needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setConfig(t, proj, "dispatch:\n  sandbox: true\n")
	admit := func(ctx context.Context, root string) (*os.Root, error) { return Admit(ctx, roots, root) }
	git := NewGit(GitOptions{Admit: admit, Roots: roots})
	s := NewSearch(SearchOptions{Admit: admit, Git: git})
	list, err := s.Paths(context.Background(), wt)
	if err != nil || list.Source != "walk" || !slices.Contains(list.Paths, "note.txt") {
		t.Errorf("Paths = %+v, %v", list, err)
	}
	done := make(chan SearchEvent, 16)
	if err := s.Start(context.Background(), "1", wt, "needle", true, func(e SearchEvent) { done <- e }); err != nil {
		t.Fatal(err)
	}
	found := 0
	for e := range done {
		found += len(e.Files)
		if e.Done {
			if e.Error != "" || e.ErrorCode != "" {
				t.Errorf("search: %s %s", e.ErrorCode, e.Error)
			}
			break
		}
	}
	if found == 0 {
		t.Error("the search found nothing")
	}
}

// A config that is there and does not load may be the one that says sandbox.
func TestConfigThatDoesNotLoadCountsAsSandboxed(t *testing.T) {
	_, proj, wt := taskFixture(t)
	if sandboxedTask(wt) {
		t.Error("a project with no sandbox is refused")
	}
	setConfig(t, proj, "dispatch:\n  sandbox: true\n  max_parallel: [\n")
	if !sandboxedTask(wt) {
		t.Error("a config that does not load reads as sandbox off")
	}
}

// In a project with the sandbox on, the app reads objects as stored: a replace
// ref, which an agent can write, shows nothing else.
func TestSandboxedProjectIsReadAsStored(t *testing.T) {
	_, proj, _ := taskFixture(t)
	gitIn(t, proj, "config", "core.abbrev", "40")
	write := func(name, body string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, proj, "hash-object", "-w", name)
		out, err := exec.Command("git", "-C", proj, "hash-object", name).Output() // #nosec G204 -- the fixture's own file
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	stored, swapped := write("a", "stored\n"), write("b", "swapped\n")
	gitIn(t, proj, "replace", stored, swapped)
	show := func() string {
		out, err := RunGit(context.Background(), GitCall{Dir: proj, Args: []string{"show", stored}, Timeout: gitReadTimeout, MaxOut: 1024})
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out.Stdout))
	}
	if got := show(); got != "swapped" {
		t.Errorf("sandbox off: %q, want what git shows", got)
	}
	setConfig(t, proj, "dispatch:\n  sandbox: true\n")
	if got := show(); got != "stored" {
		t.Errorf("sandbox on: %q", got)
	}
}

// A project whose config loads and leaves the sandbox off, or that has none,
// is read as before: git runs in its task folders, the file list comes from
// git and replace refs apply.
func TestProjectWithAFineConfigAndNoSandbox(t *testing.T) {
	for name, cfg := range map[string]string{"no config": "", "other keys": "dispatch:\n  max_parallel: 2\n", "off": "dispatch:\n  sandbox: false\n"} {
		t.Run(name, func(t *testing.T) {
			roots, proj, wt := taskFixture(t)
			if cfg != "" {
				setConfig(t, proj, cfg)
			}
			if err := os.WriteFile(filepath.Join(proj, "a"), []byte("stored\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(proj, "b"), []byte("swapped\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ids, err := exec.Command("git", "-C", proj, "hash-object", "-w", "a", "b").Output() // #nosec G204 -- the fixture's own files
			if err != nil {
				t.Fatal(err)
			}
			id := strings.Fields(string(ids))
			gitIn(t, proj, "replace", id[0], id[1])
			run := func(dir string, args ...string) string {
				out, err := RunGit(context.Background(), GitCall{Dir: dir, Args: args, Timeout: gitReadTimeout, MaxOut: 4096})
				if err != nil {
					t.Fatalf("git %v in %s: %v", args, dir, err)
				}
				return strings.TrimSpace(string(out.Stdout))
			}
			if got := run(proj, "cat-file", "-p", id[0]); got != "swapped" {
				t.Errorf("replace refs: %q", got)
			}
			if got := run(wt, "rev-parse", "--is-inside-work-tree"); got != "true" {
				t.Errorf("git in the task folder: %q", got)
			}
			admit := func(ctx context.Context, root string) (*os.Root, error) { return Admit(ctx, roots, root) }
			s := NewSearch(SearchOptions{Admit: admit, Git: NewGit(GitOptions{Admit: admit, Roots: roots})})
			if list, err := s.Paths(context.Background(), wt); err != nil || list.Source != "git" {
				t.Errorf("Paths = %+v, %v", list, err)
			}
		})
	}
}
