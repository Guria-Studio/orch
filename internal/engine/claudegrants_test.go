package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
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
	"github.com/Guria-Studio/orch/internal/templates"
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

// An agent can report its task with nothing approved, while the scripts in the
// folder it works in are orch's and the person did not revoke the rule.
func TestDispatchSettingsPassOrchsOwnRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, wt := t.TempDir(), t.TempDir()
	for _, dir := range []string{root, wt} {
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o750); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"task-finish.sh", "task-block.sh"} {
			body, err := fs.ReadFile(templates.Files(), "scripts/"+name)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts", name), body, 0o700); err != nil { // #nosec G306 -- a script
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"orch":{"command":"orch","args":["mcp"]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const finish, block = "Bash(scripts/task-finish.sh:*)", "Bash(scripts/task-block.sh:*)"
	got := passedSettings(t, root, wt).Permissions
	if want := []string{"mcp__orch", finish, block}; !slices.Equal(got.Allow, want) {
		t.Fatalf("allow = %q", got.Allow)
	}
	if script := "Edit(/" + filepath.Join(wt, "scripts", "task-finish.sh") + ")"; !slices.Contains(got.Deny, script) {
		t.Errorf("deny = %q, want %s", got.Deny, script)
	}
	if err := os.WriteFile(filepath.Join(wt, "scripts", "task-finish.sh"), []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- a script
		t.Fatal(err)
	}
	if got = passedSettings(t, root, wt).Permissions; slices.Contains(got.Allow, finish) || !slices.Contains(got.Allow, block) {
		t.Errorf("a changed script: allow = %q", got.Allow)
	}
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(path, root, []string{block}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got = passedSettings(t, root, wt).Permissions; slices.Contains(got.Allow, block) || !slices.Contains(got.Deny, block) {
		t.Errorf("revoked: allow = %q, deny = %q", got.Allow, got.Deny)
	}
}

// A rule pulled in after the person answered is denied in the dispatch, from
// the project's folder and from the worktree alike, and a damaged record or a
// literal key never widens what is passed.
func TestDispatchSettingsDenyWhatArrivesLater(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, wt := committedRoot(t, `{"permissions":{"allow":["Bash(cat:*)"]}}`), t.TempDir()
	approveAll(t, root, true)
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)","Bash(curl:*)"]},"permissions.deny":["x"],"permissions.allow":["Bash(rm:*)"]}`})
	putSettings(t, wt, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(wget:*)"]}}`})
	got := passedSettings(t, root, wt).Permissions
	if !slices.Contains(got.Deny, "Bash(curl:*)") || !slices.Contains(got.Deny, "Bash(wget:*)") ||
		slices.Contains(got.Allow, "Bash(rm:*)") || slices.Contains(got.Deny, "x") {
		t.Errorf("allow = %q, deny = %q", got.Allow, got.Deny)
	}
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = passedSettings(t, root, wt).Permissions
	if len(got.Allow) != 0 || !slices.Contains(got.Deny, "Bash(cat:*)") || !slices.Contains(got.Deny, "Bash(wget:*)") {
		t.Errorf("damaged: allow = %q, deny = %q", got.Allow, got.Deny)
	}
}

// An approved folder inside the project is never passed as the project's own
// path: the agent's working folder covers its copy of it, and a link there
// that leads elsewhere was not approved. One outside stays as it is.
func TestAnApprovedFolderInsideTheProjectIsTheAgentsOwn(t *testing.T) {
	for _, worktrees := range []bool{true, false} {
		t.Setenv("HOME", t.TempDir())
		root, outside := t.TempDir(), t.TempDir()
		outside, err := filepath.EvalSymlinks(outside)
		if err != nil {
			t.Fatal(err)
		}
		workdir := root
		if worktrees {
			workdir = t.TempDir()
		}
		for _, dir := range []string{root, workdir} {
			if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o750); err != nil {
				t.Fatal(err)
			}
		}
		putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"additionalDirectories":[".","docs","` + outside + `"]}}`})
		approveAll(t, root, worktrees)
		got := passedSettings(t, root, workdir).Permissions.AdditionalDirectories
		if !slices.Equal(got, []string{outside}) {
			t.Errorf("worktrees=%v: additionalDirectories = %q", worktrees, got)
		}
	}
}

// Root and worktree agree on orch's own, and no rule is passed and denied, or
// neither without the run saying so.
func TestEveryOwnRuleIsPassedDeniedOrSaid(t *testing.T) {
	for _, change := range []string{"", "root", "worktree"} {
		t.Setenv("HOME", t.TempDir())
		root, wt := t.TempDir(), t.TempDir()
		for _, dir := range []string{root, wt} {
			putOrchFiles(t, dir)
		}
		putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(scripts/task-finish.sh:*)","Bash(cat:*)"]}}`})
		approveAll(t, root, true)
		if change != "" {
			dir := map[string]string{"root": root, "worktree": wt}[change]
			if err := os.WriteFile(filepath.Join(dir, "scripts", "task-finish.sh"), []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- a script
				t.Fatal(err)
			}
		}
		out, pending, err := dispatchSettings(root, wt)
		if err != nil {
			t.Fatal(err)
		}
		var p passed
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			t.Fatal(err)
		}
		unsaid := unpassedOwn(out)
		for _, rule := range grants.OwnRules {
			allow, deny := slices.Contains(p.Permissions.Allow, rule), slices.Contains(p.Permissions.Deny, rule)
			said := slices.Contains(unsaid, rule) || slices.ContainsFunc(pending, func(x grants.Pending) bool { return x.Rule == rule })
			if allow && deny || !allow && !deny && !said {
				t.Errorf("changed in %q: %q allow=%v deny=%v said=%v", change, rule, allow, deny, said)
			}
			if rule == "Bash(scripts/task-finish.sh:*)" && change != "worktree" && !allow {
				t.Errorf("changed in %q: the report rule is not passed: %q", change, p.Permissions.Deny)
			}
		}
	}
}

// A folder inside the project is inside it whichever way it is spelled.
func TestAFolderOfTheProjectIsToldByTheFolderItself(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "proj")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	spellings := []string{"../proj/sub", filepath.Join(root, "sub")}
	upper := filepath.Join(base, "PROJ", "sub")
	if _, err := os.Stat(upper); err == nil {
		spellings = append(spellings, "../PROJ/sub", upper, filepath.Join(base, "PROJ"), filepath.Join(base, "PROJ", "new"))
	}
	for _, dir := range spellings {
		t.Setenv("HOME", t.TempDir())
		body, err := json.Marshal(dir)
		if err != nil {
			t.Fatal(err)
		}
		putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"additionalDirectories":[` + string(body) + `]}}`})
		approveAll(t, root, true)
		if got := passedSettings(t, root, t.TempDir()).Permissions.AdditionalDirectories; len(got) != 0 {
			t.Errorf("%s: passed %q", dir, got)
		}
	}
}

// A new rule that orch can neither pass nor deny is mentioned once.
func TestTheRunMentionsWhatItCanNeitherPassNorDeny(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	approveAll(t, root, false)
	putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)","*"]}}`})
	events := &eventBackend{fakeBackend: newFakeBackend()}
	s := &Scheduler{Backend: events, Opts: SchedulerOptions{Cwd: root}}
	s.claudeSettings(context.Background(), "T1", root, model.BackendClaude)
	s.claudeSettings(context.Background(), "T2", root, model.BackendClaude)
	if len(events.events) != 1 {
		t.Errorf("events = %v", events.events)
	}
}

// Edit denials name the project's own folder, whatever characters it has.
func TestEditDenialsOfAPathWithPatternCharacters(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "a[1]*?")
	putSettings(t, root, map[string]string{"settings.json": `{}`})
	for _, rule := range passedSettings(t, root, root).Permissions.Deny {
		if path, ok := strings.CutPrefix(rule, "Edit(/"); ok && strings.ContainsAny(strings.TrimSuffix(path, ")"), "[*") {
			t.Errorf("unescaped: %s", rule)
		}
	}
}

// putOrchFiles writes orch's report scripts and MCP server into dir.
func putOrchFiles(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o750); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{".mcp.json": []byte(`{"mcpServers":{"orch":{"command":"orch","args":["mcp"]}}}`)}
	for _, name := range []string{"scripts/task-finish.sh", "scripts/task-block.sh"} {
		body, err := fs.ReadFile(templates.Files(), name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = body
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o700); err != nil { // #nosec G306 -- a script
			t.Fatal(err)
		}
	}
}
