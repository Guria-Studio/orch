package dashboard

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/state"
)

const integrationTasks = `{"tasks":[
{"id":"T-1","phase":1,"title":"first","estimateHours":1,"specRef":"","dependencies":[],"model":"claude/sonnet","status":"done"},
{"id":"T-2","phase":1,"title":"second","estimateHours":1,"specRef":"","dependencies":[],"model":"claude/sonnet","status":"done"},
{"id":"T-3","phase":1,"title":"sent already","estimateHours":1,"specRef":"","dependencies":[],"model":"claude/sonnet","status":"done"}]}`

// integrationRepo is a local-branch project: main holds T-3, the work branch
// holds two commits more, T-1's and T-2's, and the folder stays on main.
type integrationRepo struct {
	root   string
	events []state.Event
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	all := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	out, err := exec.Command("git", all...).CombinedOutput() // #nosec G204 -- this test's own repository
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// land commits file on branch without leaving the folder, as a local merge
// does, and records it.
func (r *integrationRepo) land(t *testing.T, branch, task, file string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "wt")
	gitOut(t, r.root, "worktree", "add", "-q", dir, branch)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(task+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitOut(t, dir, "add", file)
	gitOut(t, dir, "commit", "-q", "-m", task)
	commit := gitOut(t, dir, "rev-parse", "HEAD")
	gitOut(t, r.root, "worktree", "remove", dir)
	r.events = append(r.events, state.Event{EventType: "merged_locally", TaskID: task,
		TS: "2026-12-26T10:00:00Z", Extra: map[string]any{"base": branch, "commit": commit}})
}

func newIntegrationRepo(t *testing.T, branch string) *integrationRepo {
	t.Helper()
	cfgYAML := "spec_root: specs\nvcs:\n  provider: local\n  pr_base: main\ndispatch:\n  worktree_mode: true\n  base_branch: \"" + branch + "\"\n"
	r := &integrationRepo{root: writeProject(t, cfgYAML, integrationTasks)}
	gitOut(t, r.root, "init", "-q", "-b", "main")
	gitOut(t, r.root, "add", "-A")
	gitOut(t, r.root, "commit", "-q", "-m", "first")
	gitOut(t, r.root, "branch", "other")
	r.land(t, "other", "T-3", "c.txt")
	gitOut(t, r.root, "merge", "-q", "--ff-only", "other")
	// T-3 reached the work branch and was sent to main since.
	r.events[0].Extra["base"] = branch
	gitOut(t, r.root, "branch", branch)
	r.land(t, branch, "T-1", "a.txt")
	r.land(t, branch, "T-2", "b.txt")
	return r
}

func (r integrationRepo) server(t *testing.T) *Server {
	t.Helper()
	s, err := New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), State: &fakeState{events: r.events},
		Paths: config.Paths{Root: r.root, ID: "demo", ConfigYAML: filepath.Join(r.root, "config.yaml")}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (r integrationRepo) read(t *testing.T) (got integration) {
	t.Helper()
	res := get(t, r.server(t), "/api/integration")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	decode(t, res, &got)
	return got
}

func TestIntegrationSaysWhatTheWorkBranchHolds(t *testing.T) {
	r := newIntegrationRepo(t, "orch/work")
	got := r.read(t)
	if got.Base != "orch/work" || got.PRBase != "main" || got.Ahead != 2 || !slices.Equal(got.Files, []string{"a.txt", "b.txt"}) {
		t.Errorf("got %+v", got)
	}
	if want := []integrationTask{{ID: "T-1", Title: "first"}, {ID: "T-2", Title: "second"}}; !slices.Equal(got.Tasks, want) {
		t.Errorf("tasks = %+v", got.Tasks)
	}
	// No remote: nothing to push to.
	if got.PushCmd != "" || got.PRCmd != "" || got.CheckedOutDirty {
		t.Errorf("got %+v", got)
	}

	// Checked out with a change of the person's.
	gitOut(t, r.root, "checkout", "-q", "orch/work")
	if err := os.WriteFile(filepath.Join(r.root, "a.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !r.read(t).CheckedOutDirty {
		t.Error("the dirty checkout is not said")
	}
}

func TestIntegrationCommands(t *testing.T) {
	r := newIntegrationRepo(t, "it's")
	gitOut(t, r.root, "remote", "add", "origin", "git@github.com:o/r.git")
	got := r.read(t)
	if want := `git push -u origin 'it'\''s'`; got.PushCmd != want {
		t.Errorf("push = %s", got.PushCmd)
	}
	if want := `gh pr create --head 'it'\''s' --base 'main'`; got.PRCmd != want {
		t.Errorf("pr = %s", got.PRCmd)
	}
	gitOut(t, r.root, "remote", "set-url", "origin", "https://gitlab.example.com/o/r.git")
	want := `glab mr create --source-branch 'it'\''s' --target-branch 'main'`
	if got := r.read(t).PRCmd; got != want {
		t.Errorf("pr = %s", got)
	}
}

// With no pr_base written, origin's default branch is it.
func TestIntegrationBaseDefaultsToOrigins(t *testing.T) {
	r := newIntegrationRepo(t, "orch/work")
	path := filepath.Join(r.root, "config.yaml")
	raw, err := os.ReadFile(path) // #nosec G304 -- this test's own file
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "  pr_base: main\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	gitOut(t, r.root, "update-ref", "refs/remotes/origin/trunk", "main")
	gitOut(t, r.root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := r.read(t); got.PRBase != "trunk" || got.Ahead != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestIntegrationIsOnlyForALocalBranchProject(t *testing.T) {
	r := integrationRepo{root: writeProject(t, "spec_root: specs\nvcs:\n  provider: github\n", integrationTasks)}
	if res := get(t, r.server(t), "/api/integration"); res.StatusCode != http.StatusNotFound {
		t.Errorf("status %d", res.StatusCode)
	}
	s := newGatedServer(t, &fakeState{})
	if res := get(t, s, "/api/integration?token=test-token-stakeholder"); res.StatusCode != http.StatusForbidden {
		t.Errorf("stakeholder: status %d", res.StatusCode)
	}
}
