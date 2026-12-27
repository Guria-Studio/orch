package engine

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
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

// recorded makes root's settings, as they are now, the person's starting point.
func recorded(t *testing.T, root string) string {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Adopt(path, root, time.Now()); err != nil {
		t.Fatal(err)
	}
	return path
}

// A rule a person granted reaches the next attempt of a task whose worktree
// has its own committed settings file, with no commit.
func TestDispatchSettingsCarryGrants(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const tracked = `{"permissions":{"allow":["Bash(git status:*)"]}}`
	root, wt := committedRoot(t, tracked), t.TempDir()
	putSettings(t, wt, map[string]string{"settings.json": tracked})
	path := recorded(t, root)
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(git status:*)","Bash(ffmpeg:*)"]}}`})
	if err := grants.Approve(path, root, []string{"Bash(ffmpeg:*)"}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
	got := passedSettings(t, root, wt).Permissions.Allow
	slices.Sort(got)
	if want := []string{"Bash(ffmpeg:*)", "Bash(git status:*)"}; !slices.Equal(slices.Compact(got), want) {
		t.Errorf("allow = %q, want %q", got, want)
	}
}

// A rule nobody approved is not dispatched, in a worktree or in the project's
// folder, and is reported.
func TestDispatchSettingsWithholdWhatNobodyApproved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	recorded(t, root)
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)","Bash(curl:*)","Bash(*)"]}}`})
	for name, wd := range map[string]string{"a worktree": t.TempDir(), "the folder itself": root} {
		raw, pending, err := dispatchSettings(root, wd)
		if err != nil {
			t.Fatal(err)
		}
		var p passed
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.Permissions.Allow, []string{"Bash(cat:*)"}) {
			t.Errorf("%s: allow = %q", name, p.Permissions.Allow)
		}
		if len(pending) != 2 {
			t.Errorf("%s: pending = %+v", name, pending)
		}
	}
}

// The first dispatch records what the folder allows as the starting point.
func TestDispatchSettingsRecordTheStartingPoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	if got := passedSettings(t, root, root).Permissions.Allow; !slices.Equal(got, []string{"Bash(cat:*)"}) {
		t.Fatalf("first: allow = %q", got)
	}
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)","Bash(curl:*)"]}}`})
	if got := passedSettings(t, root, root).Permissions.Allow; !slices.Equal(got, []string{"Bash(cat:*)"}) {
		t.Errorf("after an edit: allow = %q", got)
	}
}

// Of a worktree's copy only deny, ask and the project's own allow rules are
// passed; the other keys come from the project's folder.
func TestDispatchSettingsPassKnownKeysOfTheWorktreesCopy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(git status:*)"],"additionalDirectories":["/srv/docs"]}}`)
	wt := t.TempDir()
	putSettings(t, wt, map[string]string{
		"settings.json": `{"env":{"A":"1"},"hooks":{"Stop":[]},"apiKeyHelper":"./k.sh","enableAllProjectMcpServers":true,"mcpServers":{},` +
			`"permissions":{"allow":["Bash(git status:*)","Bash(curl:*)"],"deny":["WebFetch"],"ask":["Bash(rm:*)"],` +
			`"defaultMode":"bypassPermissions","additionalDirectories":["/"],"disableBypassPermissionsMode":"no"}}`,
		"settings.local.json": `{"permissions":{"allow":["Bash(docker:*)"]}}`,
	})
	var got map[string]any
	if err := json.Unmarshal([]byte(dispatchClaudeSettings(root, wt)), &got); err != nil {
		t.Fatal(err)
	}
	for k := range got {
		if k != "permissions" {
			t.Errorf("%s was passed", k)
		}
	}
	perms, _ := got["permissions"].(map[string]any)
	if _, ok := perms["defaultMode"]; ok {
		t.Error("defaultMode was passed")
	}
	if want := []any{"/srv/docs"}; !reflect.DeepEqual(perms["additionalDirectories"], want) {
		t.Errorf("additionalDirectories = %v, want %v", perms["additionalDirectories"], want)
	}
	if want := []any{"Bash(git status:*)"}; !reflect.DeepEqual(dedup(perms["allow"]), want) {
		t.Errorf("allow = %v, want %v", perms["allow"], want)
	}
	deny, _ := perms["deny"].([]any)
	if !slices.Contains(deny, any("WebFetch")) || !reflect.DeepEqual(perms["ask"], []any{"Bash(rm:*)"}) {
		t.Errorf("deny %v ask %v", deny, perms["ask"])
	}
}

func dedup(v any) []any {
	list, _ := v.([]any)
	var out []any
	for _, x := range list {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// Whatever the project's files say, an agent is denied the doors that grant,
// and the flags that make a reading command write or run.
func TestDispatchSettingsDenyGranting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	p := passedSettings(t, root, t.TempDir()).Permissions
	for _, want := range []string{
		"Bash(orch claude-permissions:*)",
		"Edit(/" + filepath.Join(root, ".claude", "settings.json") + ")",
		"Edit(/" + filepath.Join(root, ".claude", "settings.local.json") + ")",
		"Edit(/" + filepath.Join(home, ".orch", grants.Name) + ")",
		"Bash(git log*--output*)", "Bash(git diff*--output*)", "Bash(git show*--output*)",
		"Bash(rg*--pre *)", "Bash(rg*--pre=*)", "Bash(rg*--hostname-bin*)",
	} {
		if !slices.Contains(p.Deny, want) {
			t.Errorf("deny lacks %s: %q", want, p.Deny)
		}
	}
}
