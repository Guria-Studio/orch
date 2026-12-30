package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/grants"
)

// A grant writes the project's settings and records the approval in the
// person's own file, outside the project.
func TestGrantClaudeRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{"permissions":{"allow":["Bash(cat:*)"]}}`, 0o640)
	added, err := GrantClaudeRules(root, []string{"Bash(cat:*)", "Bash(ls:*)"}, "cli")
	if err != nil || !slices.Equal(added, []string{"Bash(ls:*)"}) {
		t.Fatalf("added = %q, %v", added, err)
	}
	if st := stateOf(t, root); !slices.Equal(st.Approved, []string{"Bash(cat:*)", "Bash(ls:*)"}) {
		t.Errorf("state = %+v", st)
	}
	if _, err := os.Stat(filepath.Join(root, ".orchestrator")); !os.IsNotExist(err) {
		t.Errorf("something was written under .orchestrator: %v", err)
	}
	info, err := os.Stat(filepath.Join(root, ".claude", "settings.json"))
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, %v: want it kept", info.Mode(), err)
	}
}

// #1035: the rule proposed for a refused file can be granted.
func TestGrantClaudeRulesAcceptsAFileRule(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{}`, 0o600)
	rules := []string{"Edit(./.npmrc)", "Read(//srv/x.toml)"}
	added, err := GrantClaudeRules(root, rules, "cli")
	if err != nil || !slices.Equal(added, rules) {
		t.Fatalf("added = %q, %v", added, err)
	}
}

// A record that comes with the project grants nothing.
func TestARecordInsideTheProjectIsIgnored(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{}`, 0o600)
	for _, name := range []string{"claude-grants.json", "Claude-Grants.json"} {
		put(t, filepath.Join(root, ".orchestrator", "state", name), `{"version":1,"grants":[{"rule":"Bash(*)"}]}`)
	}
	if st := stateOf(t, root); len(st.Approved) != 0 || len(st.Pending) != 0 {
		t.Errorf("state = %+v", st)
	}
}

// A rule written by hand is approved as it is, even one orch would not write
// itself; a rule that bounds nothing never is.
func TestGrantApprovesAHandWrittenRule(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{}`, 0o600)
	put(t, filepath.Join(root, ".claude", "settings.json"), `{"permissions":{"allow":["Read(./src/**)","Bash(*)"]}}`)
	if _, err := GrantClaudeRules(root, []string{"Read(./src/**)"}, "cli"); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, root); !slices.Equal(st.Approved, []string{"Read(./src/**)"}) {
		t.Errorf("state = %+v", st)
	}
	if _, err := GrantClaudeRules(root, []string{"Bash(*)"}, "cli"); err == nil {
		t.Error("Bash(*) was approved")
	}
}

// Removing takes the rule out of the settings and it is not asked about again.
func TestRemoveClaudeRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{"model":"opus","permissions":{"allow":["Bash(cat:*)","Bash(curl:*)"],"deny":["WebFetch"]}}`, 0o600)
	put(t, filepath.Join(root, ".claude", "settings.local.json"), `{"permissions":{"allow":["Bash(curl:*)"]}}`)
	if _, err := GrantClaudeRules(root, []string{"Bash(cat:*)"}, "cli"); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveClaudeRules(root, []string{"Bash(curl:*)"}, "cli")
	if err != nil || !slices.Equal(removed, []string{"Bash(curl:*)"}) {
		t.Fatalf("removed = %q, %v", removed, err)
	}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		b, _ := os.ReadFile(filepath.Join(root, ".claude", name)) // #nosec G304 -- under t.TempDir()
		if strings.Contains(string(b), "curl") {
			t.Errorf("%s still has it: %s", name, b)
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json")) // #nosec G304 -- under t.TempDir()
	if !strings.Contains(string(b), `"model": "opus"`) || !strings.Contains(string(b), "WebFetch") {
		t.Errorf("settings lost keys: %s", b)
	}
	if st := stateOf(t, root); !slices.Equal(st.Approved, []string{"Bash(cat:*)"}) || len(st.Pending) != 1 || st.Pending[0].Key != "model" {
		t.Errorf("state = %+v", st)
	}
}

func TestGrantsAtOnceLoseNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := project(t, `{}`, 0o600)
	var want []string
	var wg sync.WaitGroup
	for i := range 12 {
		rule := "Bash(p" + strconv.Itoa(i) + ":*)"
		want = append(want, rule)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := GrantClaudeRules(root, []string{rule}, "cli"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got := stateOf(t, root).Approved
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("approved = %q, want %q", got, want)
	}
}

// A link that stays inside the project is written through, and stays a link.
func TestGrantKeepsALinkInsideTheProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	put(t, filepath.Join(root, "shared", "settings.json"), `{}`)
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".claude", "settings.json")
	if err := os.Symlink(filepath.Join("..", "shared", "settings.json"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := GrantClaudeRules(root, []string{"Bash(ls:*)"}, "cli"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", info.Mode(), err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "shared", "settings.json")) // #nosec G304 -- under t.TempDir()
	if !strings.Contains(string(b), "Bash(ls:*)") {
		t.Errorf("target = %s", b)
	}
}

// When the rules cannot be written nothing is, and the error says why.
func TestGrantClaudeRulesRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		settings string
		mode     os.FileMode
		rules    []string
		code     string
	}{
		"a blanket rule": {`{}`, 0o600, []string{"Bash(ls:*)", "Bash(*)"}, "claude.blanket_rule"},
		"a line break":   {`{}`, 0o600, []string{"Bash(ls\nx:*)"}, "claude.blanket_rule"},
		"malformed":      {`{nope`, 0o600, []string{"Bash(ls:*)"}, "claude.settings_invalid"},
		"read-only":      {`{}`, 0o400, []string{"Bash(ls:*)"}, "claude.settings_readonly"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			root := project(t, tc.settings, tc.mode)
			_, err := GrantClaudeRules(root, tc.rules, "cli")
			var ge *GrantError
			if !errors.As(err, &ge) || ge.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if b, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json")); string(b) != tc.settings { // #nosec G304 -- under t.TempDir()
				t.Errorf("the file was rewritten: %s", b)
			}
			path, _ := grants.Path()
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("a grant was recorded: %v", err)
			}
		})
	}
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func project(t *testing.T, settings string, mode os.FileMode) string {
	t.Helper()
	root := t.TempDir()
	p := filepath.Join(root, ".claude", "settings.json")
	put(t, p, settings)
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return root
}

func stateOf(t *testing.T, root string) grants.State {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	st, err := grants.Check(path, root, false)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// A setting is approved without writing the project's files, and revoking it
// takes it out of the file and the record together.
func TestGrantAndRevokeASetting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const body = `{"env":{"A":"1"},"permissions":{"additionalDirectories":["/srv","/docs"]}}`
	root := project(t, body, 0o600)
	put(t, filepath.Join(root, ".orchestrator", "config.yaml"), "dispatch:\n  worktree_mode: true\n")
	env, srv := grants.SettingID("env", `{"A":"1"}`), grants.SettingID("permissions.additionalDirectories", `"/srv"`)
	if added, err := GrantClaudeRules(root, []string{env, srv}, "cli"); err != nil || len(added) != 0 {
		t.Fatalf("added = %q, %v", added, err)
	}
	if st := stateOf(t, root); len(st.Approved) != 2 {
		t.Fatalf("state = %+v", st)
	}
	removed, err := RemoveClaudeRules(root, []string{env, srv}, "cli")
	if err != nil || len(removed) != 2 {
		t.Fatalf("removed = %q, %v", removed, err)
	}
	b, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json")) // #nosec G304 -- under t.TempDir()
	if strings.Contains(string(b), "env") || strings.Contains(string(b), "/srv") || !strings.Contains(string(b), "/docs") {
		t.Errorf("settings = %s", b)
	}
	if st := stateOf(t, root); len(st.Approved) != 0 {
		t.Errorf("approved = %q", st.Approved)
	}
	if _, err := GrantClaudeRules(root, []string{grants.SettingID("env", `{"A":"2"}`)}, "cli"); err == nil {
		t.Error("a setting the project does not have was approved")
	}
}

// What the person leaves is recorded, and the project's files stay as they are.
func TestLeaveClaudeRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const body = `{"permissions":{"allow":["Bash(curl:*)"]}}`
	root := project(t, body, 0o600)
	if err := LeaveClaudeRules(root, []string{"Bash(curl:*)"}, "cli"); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, root); !slices.Equal(st.Deny, []string{"Bash(curl:*)"}) {
		t.Errorf("state = %+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json")); string(b) != body { // #nosec G304 -- under t.TempDir()
		t.Errorf("the file was rewritten: %s", b)
	}
}

// Writing never follows a link out of the project.
func TestAllowClaudeRulesStaysInsideTheProject(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	put(t, filepath.Join(outside, "settings.json"), `{}`)
	if err := os.Symlink(outside, filepath.Join(root, ".claude")); err != nil {
		t.Fatal(err)
	}
	if _, err := AllowClaudeRules(root, []string{"Bash(ls:*)"}); err == nil {
		t.Error("written outside the project")
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "settings.json")); string(b) != `{}` { // #nosec G304 -- under t.TempDir()
		t.Errorf("settings = %s", b)
	}
}
