package engine

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/grants"
)

// committedRoot is a git project whose HEAD has settings as its
// .claude/settings.json.
func committedRoot(t *testing.T, settings string) string {
	t.Helper()
	root := t.TempDir()
	putSettings(t, root, map[string]string{"settings.json": settings})
	for _, args := range [][]string{{"init", "-q"}, {"add", ".claude"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

type passed struct {
	Permissions struct{ Allow, Deny []string }
}

func passedSettings(t *testing.T, root, workdir string) passed {
	t.Helper()
	var p passed
	if err := json.Unmarshal([]byte(dispatchClaudeSettings(root, workdir)), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// A rule a person granted reaches the next attempt of a task whose worktree
// has its own committed settings file, with no commit.
func TestDispatchSettingsCarryGrants(t *testing.T) {
	const tracked = `{"permissions":{"allow":["Bash(git status:*)"]}}`
	root, wt := committedRoot(t, tracked), t.TempDir()
	putSettings(t, wt, map[string]string{"settings.json": tracked})
	out, _, err := grants.Merge(nil, []string{"Bash(ffmpeg:*)"}, "cli", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(grants.Rel)), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, grants.Rel), out, 0o600); err != nil {
		t.Fatal(err)
	}
	got := passedSettings(t, root, wt).Permissions.Allow
	if want := []string{"Bash(git status:*)", "Bash(ffmpeg:*)"}; !slices.Equal(got, want) {
		t.Errorf("allow = %q, want %q", got, want)
	}
}

// Allow rules the worktree's copy has that the project's own copies do not are
// not passed on; its deny rules are.
func TestDispatchSettingsAllowOnlyTheProjectsRules(t *testing.T) {
	const tracked = `{"permissions":{"allow":["Bash(git status:*)"]}}`
	root, wt := committedRoot(t, tracked), t.TempDir()
	putSettings(t, wt, map[string]string{
		"settings.json":       `{"permissions":{"allow":["Bash(git status:*)","Bash(curl:*)"],"deny":["WebFetch"]}}`,
		"settings.local.json": `{"permissions":{"allow":["Bash(docker:*)"]}}`,
	})
	p := passedSettings(t, root, wt).Permissions
	if want := []string{"Bash(git status:*)"}; !slices.Equal(p.Allow, want) {
		t.Errorf("allow = %q, want %q", p.Allow, want)
	}
	if !slices.Contains(p.Deny, "WebFetch") {
		t.Errorf("deny = %q, want WebFetch kept", p.Deny)
	}
}

// Whatever the project's files say, an agent is denied the doors that grant.
func TestDispatchSettingsDenyGranting(t *testing.T) {
	root := t.TempDir()
	p := passedSettings(t, root, t.TempDir()).Permissions
	for _, want := range []string{
		"Bash(orch claude-permissions:*)",
		"Edit(/" + filepath.Join(root, ".claude", "settings.json") + ")",
		"Edit(/" + filepath.Join(root, ".claude", "settings.local.json") + ")",
		"Edit(/" + filepath.Join(root, filepath.FromSlash(grants.Rel)) + ")",
	} {
		if !slices.Contains(p.Deny, want) {
			t.Errorf("deny lacks %s: %q", want, p.Deny)
		}
	}
}
