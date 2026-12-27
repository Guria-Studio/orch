package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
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
	Env         map[string]any
	Hooks       map[string]any
	Permissions struct {
		Allow, Deny, AdditionalDirectories []string
		DefaultMode                        string
	}
}

func passedSettings(t *testing.T, root, workdir string) passed {
	t.Helper()
	var p passed
	if err := json.Unmarshal([]byte(dispatchClaudeSettings(root, workdir)), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// approveAll is the person approving all that can be approved, as a run in
// worktrees or in the folder offers it.
func approveAll(t *testing.T, root string, worktrees bool) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	st, err := grants.Check(path, root, worktrees)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range st.Pending {
		if p.Approvable {
			ids = append(ids, p.ID)
		}
	}
	if err := grants.Approve(path, root, ids, worktrees, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
}

// A rule a person granted reaches the next attempt of a task whose worktree
// has its own committed settings file, with no commit.
func TestDispatchSettingsCarryGrants(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const tracked = `{"permissions":{"allow":["Bash(git status:*)"]}}`
	root, wt := committedRoot(t, tracked), t.TempDir()
	putSettings(t, wt, map[string]string{"settings.json": tracked})
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(git status:*)","Bash(ffmpeg:*)"]}}`})
	approveAll(t, root, true)
	got := passedSettings(t, root, wt).Permissions.Allow
	slices.Sort(got)
	if want := []string{"Bash(ffmpeg:*)", "Bash(git status:*)"}; !slices.Equal(got, want) {
		t.Errorf("allow = %q, want %q", got, want)
	}
}

// Nothing nobody approved is dispatched, in a worktree or in the project's
// folder, and it is reported; asking nobody records nothing and denies nothing.
func TestDispatchSettingsWithholdWhatNobodyApproved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(cat:*)","Bash(curl:*)","Bash(*)"],"ask":["Bash(rm:*)"],"deny":["WebFetch"]}}`)
	for name, wd := range map[string]string{"a worktree": t.TempDir(), "the folder itself": root} {
		raw, pending, err := dispatchSettings(root, wd)
		if err != nil {
			t.Fatal(err)
		}
		var p passed
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Permissions.Allow) != 0 || len(pending) != 3 {
			t.Errorf("%s: allow = %q, pending = %+v", name, p.Permissions.Allow, pending)
		}
		if !slices.Contains(p.Permissions.Deny, "WebFetch") || slices.Contains(p.Permissions.Deny, "Bash(curl:*)") {
			t.Errorf("%s: deny = %q", name, p.Permissions.Deny)
		}
	}
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a run wrote the record: %v", err)
	}
}

// A rule the person was asked about and left is denied in the dispatch, and
// never written to the project's files.
func TestDispatchSettingsDenyWhatThePersonLeft(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const body = `{"permissions":{"allow":["Bash(cat:*)","Bash(curl:*)"]}}`
	root := committedRoot(t, body)
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Approve(path, root, []string{"Bash(cat:*)"}, true, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := grants.Left(path, root, []string{"Bash(curl:*)"}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
	if deny := passedSettings(t, root, t.TempDir()).Permissions.Deny; !slices.Contains(deny, "Bash(curl:*)") {
		t.Errorf("deny = %q", deny)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".claude", "settings.json")); err != nil || string(got) != body {
		t.Errorf("the project's file changed: %s %v", got, err)
	}
}

// Every other key reaches a dispatch only with the exact value approved, and
// only where claude does not read it by itself.
func TestDispatchSettingsPassOtherKeysOnlyApproved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	const body = `{"env":{"A":"1"},"hooks":{"Stop":[]},"permissions":{"additionalDirectories":["/srv/docs"],"defaultMode":"bypassPermissions"}}`
	putSettings(t, root, map[string]string{"settings.json": body})
	wt := t.TempDir()
	got := passedSettings(t, root, wt)
	if got.Env != nil || got.Hooks != nil || got.Permissions.AdditionalDirectories != nil || got.Permissions.DefaultMode != "" {
		t.Fatalf("passed with nobody asked: %+v", got)
	}
	approveAll(t, root, true)
	got = passedSettings(t, root, wt)
	if got.Env["A"] != "1" || got.Hooks == nil || !slices.Equal(got.Permissions.AdditionalDirectories, []string{"/srv/docs"}) {
		t.Errorf("approved: %+v", got)
	}
	if got.Permissions.DefaultMode != "" {
		t.Error("a mode that skips permissions was passed")
	}
	// Where claude reads the file itself only the directories are passed.
	putSettings(t, wt, map[string]string{"settings.json": `{"env":{"B":"2"}}`})
	for name, wd := range map[string]string{"a worktree with the file": wt, "the folder": root} {
		p := passedSettings(t, root, wd)
		if p.Env != nil || p.Hooks != nil || len(p.Permissions.AdditionalDirectories) != 1 {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// A changed value is not the approved one.
	putSettings(t, root, map[string]string{"settings.json": `{"env":{"A":"2"}}`})
	if p := passedSettings(t, root, t.TempDir()); p.Env != nil {
		t.Errorf("a changed value was passed: %v", p.Env)
	}
}

// Of a worktree's copy only what restricts is passed.
func TestDispatchSettingsOfTheWorktreesCopyOnlyRestrict(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(git status:*)"]}}`)
	approveAll(t, root, true)
	wt := t.TempDir()
	putSettings(t, wt, map[string]string{
		"settings.json": `{"env":{"A":"1"},"hooks":{"Stop":[]},"apiKeyHelper":"./k.sh",` +
			`"permissions":{"allow":["Bash(git status:*)","Bash(curl:*)"],"deny":["WebFetch"],"ask":["Bash(rm:*)"],` +
			`"defaultMode":"bypassPermissions","additionalDirectories":["/"]}}`,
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
	for k := range perms {
		if k != "allow" && k != "deny" && k != "ask" {
			t.Errorf("permissions.%s was passed", k)
		}
	}
	if want := []any{"Bash(git status:*)"}; !reflect.DeepEqual(perms["allow"], want) {
		t.Errorf("allow = %v, want %v", perms["allow"], want)
	}
	deny, _ := perms["deny"].([]any)
	if !slices.Contains(deny, any("WebFetch")) || !reflect.DeepEqual(perms["ask"], []any{"Bash(rm:*)"}) {
		t.Errorf("deny %v ask %v", deny, perms["ask"])
	}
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

// A run says once what it leaves out, as one event for it, and nothing for an
// agent that is not claude.
func TestClaudeSettingsSayOnceWhatTheyLeaveOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(git status:*)"]}}`)
	b := &eventBackend{fakeBackend: newFakeBackend()}
	s := &Scheduler{Backend: b, Opts: SchedulerOptions{Cwd: root, RunID: "r1"}}
	ctx := context.Background()
	if got := s.claudeSettings(ctx, "T-1", root, model.BackendCodex); got != "" {
		t.Errorf("codex got %q", got)
	}
	for _, task := range []string{"T-1", "T-2"} {
		if got := s.claudeSettings(ctx, task, root, model.BackendClaude); strings.Contains(got, "null") || strings.Contains(got, `"allow"`) {
			t.Errorf("settings = %s", got)
		}
	}
	if len(b.events) != 1 || b.events[0] != EventClaudeUnapproved+" T-1 1" {
		t.Errorf("events = %q", b.events)
	}
}

type eventBackend struct {
	*fakeBackend
	events []string
}

func (b *eventBackend) AppendEngineEvent(_ context.Context, _, eventType, taskID, _ string, extra map[string]any) error {
	b.events = append(b.events, fmt.Sprintf("%s %s %v", eventType, taskID, extra["count"]))
	return nil
}
