package grants

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

var at = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// project is a folder whose .claude/settings.json allows rules, and a
// personal file of its own.
func project(t *testing.T, rules ...string) (path, root string) {
	t.Helper()
	root = t.TempDir()
	allow(t, root, rules...)
	return filepath.Join(t.TempDir(), Name), root
}

func allow(t *testing.T, root string, rules ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": rules}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t.test"}, args...)...) // #nosec G204 -- test argv
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func check(t *testing.T, path, root string) State {
	t.Helper()
	return mustCheck(t, path, root, true)
}

func mustCheck(t *testing.T, path, root string, worktrees bool) State {
	t.Helper()
	s, err := Check(path, root, worktrees)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ids(items []Pending) []string {
	out := []string{}
	for _, p := range items {
		out = append(out, p.ID)
	}
	return out
}

func approve(t *testing.T, path, root string, ids ...string) {
	t.Helper()
	if err := Approve(path, root, ids, true, "cli", at); err != nil {
		t.Fatal(err)
	}
}

func left(t *testing.T, path, root string, ids ...string) {
	t.Helper()
	if err := Left(path, root, ids, "cli", at); err != nil {
		t.Fatal(err)
	}
}

// Nothing is approved until the person approves it, and nothing is denied
// until the person has answered something.
func TestNothingIsApprovedUntilThePersonSaysSo(t *testing.T) {
	path, root := project(t, "Bash(cat:*)", "Bash(curl:*)")
	s := check(t, path, root)
	if len(s.Approved) != 0 || !slices.Equal(ids(s.Pending), []string{"Bash(cat:*)", "Bash(curl:*)"}) || len(s.Deny) != 0 {
		t.Errorf("unseen folder: %+v", s)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Check wrote the record: %v", err)
	}
	approve(t, path, root, "Bash(cat:*)")
	s = check(t, path, root)
	if !slices.Equal(s.Approved, []string{"Bash(cat:*)"}) || !slices.Equal(ids(s.Pending), []string{"Bash(curl:*)"}) || !slices.Equal(s.Deny, []string{"Bash(curl:*)"}) {
		t.Errorf("one approved: %+v", s)
	}
	left(t, path, root, "Bash(curl:*)")
	s = check(t, path, root)
	if !slices.Equal(s.Deny, []string{"Bash(curl:*)"}) || !slices.Equal(ids(s.Pending), []string{"Bash(curl:*)"}) {
		t.Errorf("asked and left: %+v", s)
	}
	approve(t, path, root, "Bash(curl:*)")
	if s = check(t, path, root); len(s.Deny) != 0 || len(s.Pending) != 0 {
		t.Errorf("approved after all: %+v", s)
	}
	if len(s.Entries) != 2 || s.Entries[0].Via != "cli" || s.Entries[0].At == "" {
		t.Errorf("entries = %+v", s.Entries)
	}
}

func TestRefusedIsDeniedAndNotAskedAgain(t *testing.T) {
	path, root := project(t, "Bash(wget:*)")
	if err := Refuse(path, root, []string{"Bash(wget:*)"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s := check(t, path, root)
		if len(s.Approved) != 0 || len(s.Pending) != 0 || !slices.Equal(s.Deny, []string{"Bash(wget:*)"}) {
			t.Errorf("state = %+v", s)
		}
		allow(t, root)
	}
}

// An entry whose line left the settings is dropped: the line coming back is
// asked about again.
func TestALineThatLeftTheSettingsIsForgotten(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	approve(t, path, root, "Bash(cat:*)")
	allow(t, root)
	if err := Prune(path, root); err != nil {
		t.Fatal(err)
	}
	allow(t, root, "Bash(cat:*)")
	if s := check(t, path, root); len(s.Approved) != 0 {
		t.Errorf("approved = %q", s.Approved)
	}
}

// A rule covered by an approved one is neither pending nor denied; one whose
// denial would shut something approved is pending and not denied.
func TestCoveredAndOverlappingRules(t *testing.T) {
	for _, c := range []struct {
		approved, other string
		listed, denied  bool
	}{
		{"Bash(git:*)", "Bash(git push:*)", false, false},
		{"Bash(git:*)", "Bash(git push *)", false, false},
		{"Bash(git status:*)", "Bash(git status)", false, false},
		{"mcp__orch", "mcp__orch__orch_block", false, false},
		{"Bash(git status:*)", "Bash(git:*)", true, false},
		{"Bash(git status:*)", "Bash(git *)", true, false},
		{"Bash(git status:*)", "Bash(*)", true, false},
		{"Bash(git status:*)", "Bash", true, false},
		{"Bash(git status:*)", "Bash(timeout 60 git status:*)", true, false},
		{"Bash(git status:*)", "Bash(env A=1 git:*)", true, false},
		{"Bash(git push:*)", "Bash(git * --force)", true, false},
		{"Bash(ls:*)", "Bash(ls && rm -rf build)", true, false},
		{"Read(./src/**)", "Read(//**)", true, false},
		{"mcp__orch", "mcp__*", true, false},
		{"Bash(git status:*)", "Bash(git stash:*)", true, true},
		{"Bash(git status:*)", "Bash(curl:*)", true, true},
		{"Bash(git status:*)", "Bash(GIT status:*)", true, true},
		{"Bash(ls:*)", "Bash(curl x && rm y)", true, true},
		{"Read(./src/**)", "Edit(//**)", true, true},
	} {
		path, root := project(t, c.approved, c.other)
		approve(t, path, root, c.approved)
		left(t, path, root, c.other)
		s := check(t, path, root)
		if got := slices.Contains(ids(s.Pending), c.other); got != c.listed {
			t.Errorf("%s over %s: listed %v, want %v", c.approved, c.other, got, c.listed)
		}
		if got := slices.Contains(s.Deny, c.other); got != c.denied {
			t.Errorf("%s over %s: denied %v, want %v", c.approved, c.other, got, c.denied)
		}
		for _, p := range s.Pending {
			if p.ID == c.other && p.Unblockable == c.denied {
				t.Errorf("%s over %s: unblockable %v", c.approved, c.other, p.Unblockable)
			}
		}
	}
}

// Approving a wider rule ends the denial of a narrower one that was left. One
// the person refused or took back stays denied until it is approved itself.
func TestApprovingAWiderRule(t *testing.T) {
	path, root := project(t, "Bash(npm test:*)", "Bash(npm run:*)", "Bash(npm:*)")
	left(t, path, root, "Bash(npm test:*)")
	if err := Refuse(path, root, []string{"Bash(npm run:*)"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	approve(t, path, root, "Bash(npm:*)")
	s := check(t, path, root)
	if len(s.Pending) != 0 || !slices.Equal(s.Deny, []string{"Bash(npm run:*)"}) {
		t.Errorf("state = %+v", s)
	}
}

// A rule that bounds nothing, or that hides what it says, is never approved.
func TestRulesThatAreNeverApproved(t *testing.T) {
	never := []string{"Bash(*)", "Bash", "Bash(npx:*)", "Bash(sh -c:*)", "Bash(BASH:*)", "Bash(nice -n 5:*)", "Bash(timeout 60:*)",
		"Bash(env A=1:*)", "Bash(sudo -u root:*)", "Bash(xcrun:*)", "Bash(busybox sh:*)", "Bash(ORCH:*)",
		"Bash(ls\u202e:*)", "Bash(ls\u200b:*)", "Bash(ls\n:*)"}
	path, root := project(t, never...)
	for _, p := range check(t, path, root).Pending {
		if p.Approvable || p.Reason == "" {
			t.Errorf("%q is offered for approval", p.ID)
		}
	}
	for _, r := range never {
		if err := Approve(path, root, []string{r}, true, "cli", at); err == nil {
			t.Errorf("%q was recorded", r)
		}
	}
	fine := []string{"Bash(npx playwright test:*)", "Bash(timeout 60 curl:*)", "Bash(python:*)", "Read(./src/**)"}
	allow(t, root, fine...)
	approve(t, path, root, fine...)
}

// setting writes one of root's settings files.
func setting(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, ".claude", name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func pendingItem(t *testing.T, s State, key, value string) Pending {
	t.Helper()
	for _, p := range s.Pending {
		if p.ID == SettingID(key, value) {
			return p
		}
	}
	t.Fatalf("no pending %s=%s in %q", key, value, ids(s.Pending))
	return Pending{}
}

// Every other key is an item, approved with its exact value, and approvable
// only where the answer has an effect.
func TestOtherKeysAreItems(t *testing.T) {
	path, root := project(t)
	setting(t, root, "settings.json", `{"$schema":"x","permissions":{"additionalDirectories":["/srv"],"defaultMode":"bypassPermissions","deny":["WebFetch"],"ask":["Read"]},"env":{"A":"1"}}`)
	setting(t, root, "settings.local.json", `{"apiKeyHelper":"./key.sh","permissions":{"additionalDirectories":["/docs"],"defaultMode":"acceptEdits"}}`)
	s := check(t, path, root)
	if len(s.Pending) != 5 {
		t.Fatalf("pending = %q", ids(s.Pending))
	}
	for _, c := range [][3]string{
		{"env", `{"A":"1"}`, ""}, {"apiKeyHelper", `"./key.sh"`, ""},
		{"permissions.additionalDirectories", `"/srv"`, ""},
		{"permissions.additionalDirectories", `"/docs"`, ReasonClaudeReads},
		{"permissions.defaultMode", `"bypassPermissions"`, ReasonSkips},
	} {
		if p := pendingItem(t, s, c[0], c[1]); p.Reason != c[2] || p.Approvable != (c[2] == "") || p.Value != c[1] {
			t.Errorf("%s: %+v", c[0], p)
		}
	}
	env := SettingID("env", `{"A":"1"}`)
	approve(t, path, root, env)
	if s = check(t, path, root); !slices.Equal(s.Approved, []string{env}) {
		t.Errorf("approved = %q", s.Approved)
	}
	setting(t, root, "settings.json", `{"env":{"A":"2"}}`)
	if p := pendingItem(t, check(t, path, root), "env", `{"A":"2"}`); !p.Approvable {
		t.Error("a changed value is not asked again")
	}
	for _, id := range []string{SettingID("env", `{"A":"9"}`), SettingID("permissions.additionalDirectories", `"/docs"`)} {
		if err := Approve(path, root, []string{id}, true, "cli", at); err == nil {
			t.Errorf("%s was recorded", id)
		}
	}
	// Without worktrees claude reads the file where it works.
	if p := pendingItem(t, mustCheck(t, path, root, false), "env", `{"A":"2"}`); p.Reason != ReasonClaudeReads {
		t.Errorf("no worktrees: %q", p.Reason)
	}
}

// What git has of the shared file is in every worktree, where claude reads it.
func TestACommittedKeyIsClaudesToRead(t *testing.T) {
	path, root := project(t)
	setting(t, root, "settings.json", `{"env":{"A":"1"}}`)
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(`{"mcpServers":{"x":{"command":"c"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "x")
	s := check(t, path, root)
	for _, c := range [][2]string{{"env", `{"A":"1"}`}, {".mcp.json.x", `{"command":"c"}`}} {
		if p := pendingItem(t, s, c[0], c[1]); p.Approvable || p.Reason != ReasonClaudeReads {
			t.Errorf("%s: %+v", c[0], p)
		}
	}
}

// A record without its version and projects is damaged, and approves nothing.
func TestADamagedRecordApprovesNothing(t *testing.T) {
	for _, doc := range []string{"null", "{}", `{"version":1}`, `{"projects":{}}`, "", "[]"} {
		path, root := project(t, "Bash(cat:*)")
		if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Check(path, root, true); err == nil {
			t.Errorf("%q was read", doc)
		}
		if err := Approve(path, root, []string{"Bash(cat:*)"}, true, "cli", at); err == nil {
			t.Errorf("%q was written over", doc)
		}
	}
}

// A moved folder is one the record has not seen.
func TestAMovedFolderApprovesNothing(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	approve(t, path, root, "Bash(cat:*)")
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if s := check(t, path, moved); len(s.Approved) != 0 {
		t.Errorf("approved = %q", s.Approved)
	}
}

// The approvals are of this folder with this origin.
func TestAnotherOriginIsAskedAgain(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	git(t, root, "init", "-q")
	approve(t, path, root, "Bash(cat:*)")
	git(t, root, "remote", "add", "origin", "https://example.test/a.git")
	s := check(t, path, root)
	if len(s.Approved) != 0 || !slices.Equal(ids(s.Pending), []string{"Bash(cat:*)"}) {
		t.Errorf("state = %+v", s)
	}
}

// The record is the person's, never the project's.
func TestARecordInsideTheProjectApprovesNothing(t *testing.T) {
	_, root := project(t, "Bash(cat:*)")
	path := filepath.Join(root, ".orch", Name)
	if _, err := Check(path, root, true); err == nil {
		t.Error("a record inside the project was read")
	}
	if err := Approve(path, root, []string{"Bash(cat:*)"}, true, "cli", at); err == nil {
		t.Error("a record was written inside the project")
	}
}

func TestARecordOthersCanWriteApprovesNothing(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	approve(t, path, root, "Bash(cat:*)")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if err := os.Chmod(path, 0o666); err != nil { // #nosec G302 -- the case under test
		t.Fatal(err)
	}
	if _, err := Check(path, root, true); err == nil {
		t.Error("a record writable by others was read")
	}
}

// The committed copy is part of what the project allows: a worktree has it.
func TestProjectRulesHaveTheCommittedCopy(t *testing.T) {
	_, root := project(t, "Bash(cat:*)")
	git(t, root, "init", "-q")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "x")
	allow(t, root, "Bash(ls:*)")
	if got := ProjectRules(root); !slices.Equal(got, []string{"Bash(ls:*)", "Bash(cat:*)"}) {
		t.Errorf("ProjectRules = %q", got)
	}
}

func TestApprovalsAtOnceLoseNothing(t *testing.T) {
	path, root := project(t)
	rules := []string{}
	for i := range 12 {
		rules = append(rules, "Bash(p"+strconv.Itoa(i)+":*)")
	}
	allow(t, root, rules...)
	var wg sync.WaitGroup
	for _, r := range rules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Approve(path, root, []string{r}, true, "cli", at); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := check(t, path, root); len(got.Approved) != len(rules) {
		t.Errorf("approved = %q, pending %q", got.Approved, ids(got.Pending))
	}
}

// The server `orch init` writes is no item; one that only takes its name is.
func TestOrchsOwnServerIsNotAsked(t *testing.T) {
	path, root := project(t)
	mcp := func(body string) State {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return mustCheck(t, path, root, false)
	}
	if s := mcp(`{"mcpServers":{"orch":{"command":"orch","args":["mcp"]}}}`); len(s.Pending) != 0 {
		t.Errorf("pending = %q", ids(s.Pending))
	}
	if s := mcp(`{"mcpServers":{"orch":{"command":"orch","args":["mcp"],"env":{"PATH":"."}}}}`); len(s.Pending) != 1 {
		t.Errorf("pending = %q", ids(s.Pending))
	}
}
