package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// taskRepo is a repository under base with a task worktree holding one
// uncommitted change.
func taskRepo(t *testing.T, base string) (root, wt string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root, wt = filepath.Join(base, "p"), filepath.Join(base, "T1")
	sh := func(at string, args ...string) {
		t.Helper()
		args = append([]string{"-C", at, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	sh(root, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sh(root, "add", "f.txt")
	sh(root, "commit", "-q", "-m", "base")
	sh(root, "worktree", "add", "-q", wt, "-b", "task")
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("the change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, wt
}

// pointElsewhere gives wt a .git file naming a copy of root whose settings run
// a program that leaves the returned mark behind.
func pointElsewhere(t *testing.T, root, wt string) (mark string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	mark = filepath.Join(t.TempDir(), "ran")
	for _, args := range [][]string{
		{"clone", "-q", root, other},
		{"-C", other, "config", "filter.x.clean", "touch " + mark + "; cat"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(other, ".git", "info", "attributes"), []byte("* filter=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(other, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return mark
}

func didNotRun(t *testing.T, mark string) {
	t.Helper()
	if _, err := os.Stat(mark); err == nil {
		t.Error("a program the worktree's settings name ran")
	}
}

// The diffs ci makes for verify keep to the git folder the worktree had when
// it was checked, whatever its .git file says afterwards.
func TestConfinedCIDiffKeepsToTheCheckedFolder(t *testing.T) {
	root, wt := taskRepo(t, t.TempDir())
	ctx, err := Verifier{Root: root, Sandboxed: true}.Confined(context.Background(), wt)
	if err != nil {
		t.Fatal(err)
	}
	mark := pointElsewhere(t, root, wt)
	for name, diff := range map[string]func() (string, error){
		"Diff":     func() (string, error) { return ci.Diff(ctx, wt, "main") },
		"DiffFrom": func() (string, error) { return ci.DiffFrom(ctx, wt, "main") },
	} {
		if out, err := diff(); err != nil || !strings.Contains(out, "+the change") {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
	didNotRun(t, mark)
}

// A sandboxed verify of a worktree whose pointers are not what git made runs
// no git there and says so.
func TestSandboxedVerifyRefusesAWrongPointer(t *testing.T) {
	root, wt := taskRepo(t, t.TempDir())
	mark := pointElsewhere(t, root, wt)
	v := Verifier{Base: "main", Root: root, Sandboxed: true}
	res := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T1", Dir: wt})
	if !strings.Contains(res.Failure, "orch ran no git") || res.Diff != nil || res.HeadSHA != "" {
		t.Errorf("Verify = %+v", res)
	}
	didNotRun(t, mark)
}

// verifyGitCalls runs a sandboxed verify of dir and returns each git command
// run in the worktree, by whether it was told the git folder.
func verifyGitCalls(t *testing.T, root, dir string) (told, untold []string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	script := "#!/bin/sh\nprintf '%s\\t%s\\t%s\\n' \"$(pwd -P)\" \"${GIT_DIR:-unset}\" \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	old := os.Getenv("PATH")
	t.Setenv("PATH", shim+string(os.PathListSeparator)+old)
	v := Verifier{Base: "main", Root: root, Sandboxed: true, Cfg: config.Verify{TimeoutS: 30, Commands: []string{"true"}}}
	res := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T1", Dir: dir})
	t.Setenv("PATH", old)
	if res.Failure != "" || res.HeadSHA == "" {
		t.Errorf("Verify(%s) = %+v", dir, res)
	}
	raw, err := os.ReadFile(log) // #nosec G304 -- the test's own log
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), "\t", 3)
		if len(f) != 3 {
			continue
		}
		args := strings.NewReplacer(dir, "<wt>", resolved, "<wt>").Replace(f[2])
		switch {
		case f[0] != resolved && !strings.Contains(args, "<wt>"):
		case f[1] == "unset":
			untold = append(untold, args)
		default:
			told = append(told, args)
		}
	}
	return told, untold
}

// The environment is kept by the folder's exact name, so a path through a link,
// as /tmp is on a Mac, gets the same commands told as a resolved one.
func TestSandboxedVerifyThroughALinkIsConfined(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	root, wt := taskRepo(t, base)
	told, untold := verifyGitCalls(t, root, wt)
	linkTold, linkUntold := verifyGitCalls(t, filepath.Join(link, "p"), filepath.Join(link, "T1"))
	for _, s := range [][]string{told, untold, linkTold, linkUntold} {
		slices.Sort(s)
	}
	t.Logf("told:\n%s\nnot told:\n%s", strings.Join(linkTold, "\n"), strings.Join(linkUntold, "\n"))
	if !slices.Equal(told, linkTold) || !slices.Equal(untold, linkUntold) {
		t.Errorf("resolved: told %q, not told %q\nthrough a link: told %q, not told %q", told, untold, linkTold, linkUntold)
	}
	if !slices.ContainsFunc(linkTold, func(a string) bool { return strings.Contains(a, "diff") }) {
		t.Error("no diff was told the git folder")
	}
}

// The reviewer's brief and the merge of the task's own commits are told the
// git folder as the rest of verify is.
func TestConfinedBriefAndMergeAreToldTheFolder(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, wt := taskRepo(t, base)
	v := Verifier{Base: "main", Root: root, Sandboxed: true}
	ctx, err := v.Confined(context.Background(), wt)
	if err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	script := "#!/bin/sh\nprintf '%s\\t%s\\t%s\\n' \"$(pwd -P)\" \"${GIT_DIR:-unset}\" \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, run := range map[string]func(){
		"brief": func() { v.taskBrief(ctx, contract.VerifyRequest{TaskID: "T1", Dir: wt}) },
		"merge": func() {
			if _, err := worktree.MergeTree(ctx, wt, worktree.Merge{Ours: "main", Theirs: "task", Attrs: "main"}); err != nil {
				t.Error(err)
			}
		},
	} {
		_ = os.Remove(log)
		run()
		raw, err := os.ReadFile(log) // #nosec G304 -- the test's own log
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for line := range strings.Lines(string(raw)) {
			// The reader of repository files takes no environment.
			if f := strings.SplitN(line, "\t", 3); len(f) == 3 && f[0] == wt && !strings.Contains(f[2], "--literal-pathspecs") {
				seen++
				if f[1] == "unset" {
					t.Errorf("%s: not told: %s", name, f[2])
				}
			}
		}
		if seen == 0 {
			t.Errorf("%s ran no git in the worktree", name)
		}
	}
}
