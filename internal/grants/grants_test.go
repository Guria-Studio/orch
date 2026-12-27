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
	s, err := Check(path, root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pending(s State) []string {
	out := []string{}
	for _, p := range s.Pending {
		out = append(out, p.Rule)
	}
	return out
}

// What the folder allows the first time is the starting point; a rule that
// turns up later is asked about, not passed on.
func TestARuleAddedLaterIsPending(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	allow(t, root, "Bash(cat:*)", "Bash(curl:*)")
	s := check(t, path, root)
	if !slices.Equal(s.Approved, []string{"Bash(cat:*)"}) || !slices.Equal(pending(s), []string{"Bash(curl:*)"}) {
		t.Errorf("approved %q, pending %q", s.Approved, pending(s))
	}
	// Adopting again changes nothing: it happens once per folder.
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	if got := pending(check(t, path, root)); !slices.Equal(got, []string{"Bash(curl:*)"}) {
		t.Errorf("pending after a second Adopt = %q", got)
	}
}

func TestApproveAndRefuse(t *testing.T) {
	path, root := project(t)
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	allow(t, root, "Bash(curl:*)", "Bash(wget:*)")
	if err := Approve(path, root, []string{"Bash(curl:*)"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	if err := Refuse(path, root, []string{"Bash(wget:*)"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	s := check(t, path, root)
	if !slices.Equal(s.Approved, []string{"Bash(curl:*)"}) || len(s.Pending) != 0 {
		t.Errorf("approved %q, pending %q: a refused rule is neither passed nor asked again", s.Approved, pending(s))
	}
	// The record only filters: a rule the folder's settings no longer have is
	// not passed.
	allow(t, root)
	if got := check(t, path, root).Approved; len(got) != 0 {
		t.Errorf("approved = %q with nothing in the settings", got)
	}
}

// A rule that bounds nothing is never passed, whatever the record says.
func TestUnboundedRulesAreNeverApproved(t *testing.T) {
	path, root := project(t, "Bash(*)", "Bash", "Bash(npx:*)", "Bash(sh -c:*)", "Bash(npx playwright test:*)", "Read(./src/**)")
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	want := []string{"Bash(npx playwright test:*)", "Read(./src/**)"}
	s := check(t, path, root)
	if !slices.Equal(s.Approved, want) {
		t.Errorf("approved = %q, want %q", s.Approved, want)
	}
	for _, p := range s.Pending {
		if p.Approvable {
			t.Errorf("%q is offered for approval", p.Rule)
		}
	}
	if err := Approve(path, root, []string{"Bash(*)"}, "cli", at); err == nil {
		t.Error("Bash(*) was recorded")
	}

	// A record edited by hand is read with the same rule.
	edited(t, path, root, `{"rule":"Bash(*)","at":"x","via":"cli"}`)
	allow(t, root)
	s = check(t, path, root)
	if len(s.Approved) != 0 || len(s.Pending) != 1 || s.Pending[0] != (Pending{Rule: "Bash(*)", Source: "record"}) {
		t.Errorf("state = %+v: the record's entry is dropped and reported", s)
	}
}

// edited writes a record for root holding one approved entry.
func edited(t *testing.T, path, root, entry string) {
	t.Helper()
	key, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"version":1,"projects":{` + strconv.Quote(key) + `:{"":{"approved":[` + entry + `]}}}}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The record is the person's, never the project's.
func TestARecordInsideTheProjectApprovesNothing(t *testing.T) {
	_, root := project(t, "Bash(cat:*)")
	path := filepath.Join(root, ".orch", Name)
	if _, err := Check(path, root); err == nil {
		t.Error("a record inside the project was read")
	}
	if err := Approve(path, root, []string{"Bash(cat:*)"}, "cli", at); err == nil {
		t.Error("a record was written inside the project")
	}
}

func TestARecordOthersCanWriteApprovesNothing(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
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
	if _, err := Check(path, root); err == nil {
		t.Error("a record writable by others was read")
	}
}

// The approvals are of this folder with this origin.
func TestAnotherOriginIsAskedAgain(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	git(t, root, "init", "-q")
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	git(t, root, "remote", "add", "origin", "https://example.test/a.git")
	if err := Adopt(path, root, at); err != nil {
		t.Fatal(err)
	}
	s := check(t, path, root)
	if len(s.Approved) != 0 || !slices.Equal(pending(s), []string{"Bash(cat:*)"}) {
		t.Errorf("approved %q, pending %q", s.Approved, pending(s))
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
			if err := Approve(path, root, []string{r}, "cli", at); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := check(t, path, root); len(got.Approved) != len(rules) {
		t.Errorf("approved = %q, pending %q", got.Approved, pending(got))
	}
}
