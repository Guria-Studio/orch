package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// covers reports whether path falls under one of paths, the way a Landlock
// rule on a directory covers everything beneath it.
func covers(paths []string, path string) bool {
	return slices.ContainsFunc(paths, func(p string) bool { return isWithin(path, p) })
}

func testOptions(b model.Backend) Options {
	return Options{
		Backend:  b,
		Workdir:  "/work/app.worktrees/F1.T1",
		Writable: []string{"/work/app/.orchestrator/state/app", "/work/app/.git"},
		Readable: []string{"/work/app", "/home/u/.local/bin"},
		Home:     "/home/u",
		// ~/bin is readable, but its parent is $HOME; "." is relative.
		// Neither may widen the policy.
		PathEnv: "/home/u/bin:/home/u/.nvm/versions/node/v24/bin:/usr/bin:.",
		TempDir: "/tmp",
	}
}

// The agent writes its worktree and the database, and reaches none of the
// home directory's secrets, other projects or other tasks' worktrees.
func TestForConfinesAgentToItsTask(t *testing.T) {
	p := For(testOptions(model.BackendClaude))
	for _, path := range []string{
		"/work/app.worktrees/F1.T1/main.go",
		"/work/app/.orchestrator/state/app/orch.db",
		"/work/app/.git/objects/ab",
		"/tmp/x",
		"/home/u/.claude/settings.json",
		"/home/u/.claude.json",
		"/home/u/.cache/go-build",
	} {
		if !covers(p.RW, path) {
			t.Errorf("%s is not writable; RW = %v", path, p.RW)
		}
	}
	for _, path := range []string{
		"/work/app/.orchestrator/config.yaml",
		"/usr/lib/x",
		"/home/u/.nvm/versions/node/v24/lib/node_modules/x",
		"/home/u/.gitconfig",
	} {
		if !covers(p.RO, path) && !covers(p.RW, path) {
			t.Errorf("%s is not readable; RO = %v", path, p.RO)
		}
	}
	for _, path := range []string{
		"/home/u/.ssh/id_ed25519",
		"/home/u/.aws/credentials",
		"/home/u/.config/gh/hosts.yml",
		"/home/u/other-project/.env",
		"/work/app.worktrees/F1.T2/main.go",
		"/home/u/.codex/auth.json",
	} {
		if covers(p.RW, path) || covers(p.RO, path) {
			t.Errorf("%s is reachable; RW = %v, RO = %v", path, p.RW, p.RO)
		}
	}
	if covers(p.RW, "/work/app/tasks.json") {
		t.Errorf("the project root is writable; RW = %v", p.RW)
	}
}

// Each CLI gets its own config directory and no other's.
func TestForOpensOnlyTheDispatchedCLIsConfig(t *testing.T) {
	codex := For(testOptions(model.BackendCodex))
	if !covers(codex.RW, "/home/u/.codex/auth.json") {
		t.Errorf("codex cannot write ~/.codex; RW = %v", codex.RW)
	}
	if covers(codex.RW, "/home/u/.claude/.credentials.json") || covers(codex.RO, "/home/u/.claude/.credentials.json") {
		t.Errorf("codex reaches ~/.claude; RW = %v", codex.RW)
	}
}

// A path at or above $HOME, or "/", never makes it into the policy, whoever
// asked for it.
func TestForDropsPathsThatOpenTheHomeDirectory(t *testing.T) {
	o := testOptions(model.BackendClaude)
	o.Writable = append(o.Writable, "/home/u", "/home", "/", "/home/u/")
	p := For(o)
	for _, path := range append(p.RW, p.RO...) {
		if isWithin("/home/u", path) {
			t.Errorf("policy holds %s, which covers all of $HOME", path)
		}
	}
}

// ~/.orch/run (the workspace daemon's token) is never covered: not by a
// PATH entry under ~/.orch whose parent would be opened, not by
// sandbox_allow, not by a rule inside it. ~/.orch/bin/<key>, where the orch
// the agent runs lives, stays readable.
func TestForNeverOpensTheDaemonsRunDirectory(t *testing.T) {
	o := testOptions(model.BackendClaude)
	o.Writable = append(o.Writable, "/home/u/.orch", "/home/u/.orch/run/x")
	o.Readable = append(o.Readable, "/home/u/.orch/bin/k-1")
	o.PathEnv = "/home/u/.orch/bin:" + o.PathEnv
	p := For(o)
	if covers(p.RW, "/home/u/.orch/run/ws.token") || covers(p.RO, "/home/u/.orch/run/ws.token") {
		t.Errorf("~/.orch/run is reachable; RW = %v, RO = %v", p.RW, p.RO)
	}
	for _, path := range append(p.RW, p.RO...) {
		if isWithin(path, "/home/u/.orch/run") {
			t.Errorf("policy holds %s, inside ~/.orch/run", path)
		}
	}
	if !covers(p.RO, "/home/u/.orch/bin/k-1/orch") {
		t.Errorf("orch's own directory is not readable; RO = %v", p.RO)
	}
}

// Neither personal file can be opened (F30): not by naming it in
// sandbox_allow, not by naming a folder above it, and not through a symlink
// to one of those, which the launcher would follow.
func TestForNeverOpensThePersonalFiles(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := []string{filepath.Join(home, ".orch", "approvals.json"), filepath.Join(home, ".orch", "hooks.yaml"),
		filepath.Join(home, ".orch", "judge.json"), filepath.Join(home, ".orch", "credentials"),
		filepath.Join(home, ".orch", "telemetry.json"), filepath.Join(home, ".orch", "telemetry")}
	for _, f := range files {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{"orch": filepath.Join(home, ".orch"), "home": home, "file": files[0]}
	allow := append([]string{home, filepath.Join(home, ".orch")}, files...)
	// orch's own OCR settings and sessions, which hold a key command and code.
	allow = append(allow, filepath.Join(home, ".orch", "ocr"), filepath.Join(home, ".orch", "ocr", "sessions"))
	for name, to := range links {
		link := filepath.Join(work, name)
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
		allow = append(allow, link)
	}
	for _, path := range allow {
		o := testOptions(model.BackendClaude)
		o.Home = home
		o.Writable = []string{path}
		p := For(o)
		for _, got := range append(p.RW, p.RO...) {
			if got == path {
				t.Errorf("sandbox_allow %s is in the policy", path)
			}
		}
	}
}

// With ~/.orch a symlink, as a dotfiles folder makes it, naming where it
// leads opens nothing either, whether the files are there yet or not.
func TestForNeverOpensThePersonalFilesBehindASymlink(t *testing.T) {
	for _, made := range []bool{true, false} {
		home, dots := t.TempDir(), t.TempDir()
		target := filepath.Join(dots, "orch")
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(home, ".orch")); err != nil {
			t.Fatal(err)
		}
		allow := []string{dots, target, filepath.Join(target, "approvals.json"), filepath.Join(target, "hooks.yaml")}
		if made {
			for _, f := range allow[2:] {
				if err := os.WriteFile(f, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		// And one file that is itself a symlink elsewhere.
		elsewhere := filepath.Join(t.TempDir(), "hooks.yaml")
		if !made {
			if err := os.Symlink(elsewhere, filepath.Join(target, "hooks.yaml")); err != nil {
				t.Fatal(err)
			}
			allow = append(allow, elsewhere, filepath.Dir(elsewhere))
		}
		for _, path := range allow {
			o := testOptions(model.BackendClaude)
			o.Home = home
			o.Writable = []string{path}
			p := For(o)
			for _, got := range append(p.RW, p.RO...) {
				if got == path {
					t.Errorf("files there: %v: sandbox_allow %s is in the policy", made, path)
				}
			}
		}
	}
}

func TestWrapPutsTheCommandAfterTheDoubleDash(t *testing.T) {
	got := Wrap("/usr/bin/orch", Policy{RW: []string{"/a"}, RO: []string{"/b"}}, []string{"claude", "-p", "--rw"})
	want := "/usr/bin/orch sandbox-exec --rw /a --ro /b -- claude -p --rw"
	if strings.Join(got, " ") != want {
		t.Errorf("Wrap = %q, want %q", strings.Join(got, " "), want)
	}
}

// A runner's folder is opened alone: what holds them all never is, so one
// attempt cannot write into another's.
func TestOnlyARunnersOwnFolderIsOpened(t *testing.T) {
	home := t.TempDir()
	all := filepath.Join(home, ".orch", "acp-run")
	own := filepath.Join(all, "r-1")
	p := For(Options{Home: home, Workdir: t.TempDir(), Writable: []string{all, own}, Readable: []string{all}, PathEnv: all})
	if slices.Contains(p.RW, all) || slices.Contains(p.RO, all) || !slices.Contains(p.RW, own) {
		t.Errorf("RW %q RO %q", p.RW, p.RO)
	}
}
