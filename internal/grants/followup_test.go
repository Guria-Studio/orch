package grants

import (
	"path/filepath"
	"slices"
	"testing"
)

// No other server whose tools would read as orch's may be beside it, by the
// names claude gives them.
func TestSiblingServersAreJudgedByTheNameClaudeGivesThem(t *testing.T) {
	for _, name := range []string{"orch_", "orch.", "orch..x", "orch  ", "orch__evil", "orch_x", "orch.run", "orch é"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"orch":`+good+`,"`+name+`":`+evil+`}}`)
		if got := Own(dir, dir); slices.Contains(got, "mcp__orch") {
			t.Errorf("%q: own = %q", name, got)
		}
	}
	for _, name := range []string{"orchid", "Orch", "orc", "my_orch", "orch-x"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"orch":`+good+`,"`+name+`":`+evil+`}}`)
		if !slices.Contains(Own(dir, dir), "mcp__orch") {
			t.Errorf("%q: orch's own is not told", name)
		}
	}
}

// What the person took back is denied out of a wider approval, and what would
// shut something approved, or a tool an agent works with, is told.
func TestWhatIsTakenBackIsDeniedOrSaid(t *testing.T) {
	path, root := project(t, "Bash(git:*)", "Bash(git push:*)", "Bash(npm test:*)", "Read")
	approve(t, path, root, "Bash(git:*)", "Bash(npm test:*)")
	if err := Refuse(path, root, []string{"Bash(git push:*)", "Bash(npm:*)", "Read", "B*"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	s := check(t, path, root)
	if !slices.Contains(s.Deny, "Bash(git push:*)") {
		t.Errorf("deny = %q", s.Deny)
	}
	if want := []string{"B*", "Bash(npm:*)", "Read"}; !slices.Equal(sorted(s.Undenied), want) || slices.ContainsFunc(want, func(r string) bool { return slices.Contains(s.Deny, r) }) {
		t.Errorf("undenied = %q, deny = %q", s.Undenied, s.Deny)
	}
}

func sorted(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// A rule only the worktree has, that cannot be denied without shutting a
// narrower approval, is named.
func TestAWorktreesOwnRuleIsDeniedOrNamed(t *testing.T) {
	path, root := project(t, "Bash(git status:*)")
	approve(t, path, root, "Bash(git status:*)")
	wt := t.TempDir()
	settings(t, wt, "settings.json", `{"permissions":{"allow":["Bash(git status:*)","Bash(git:*)","Bash(curl:*)"]}}`)
	s := check(t, path, root)
	if got := s.DeniedIn(wt); !slices.Equal(got, []string{"Bash(curl:*)"}) {
		t.Errorf("denied = %q", got)
	}
	if got := s.UndeniedIn(wt); !slices.Equal(got, []string{"Bash(git:*)"}) {
		t.Errorf("undenied = %q", got)
	}
}

// A settings file that claude would read and orch cannot is named.
func TestUnreadableSettings(t *testing.T) {
	deep := ""
	for range 10001 {
		deep += "["
	}
	for body, readable := range map[string]bool{
		`{"env":{"A":1e400}}`: false, `{"x":` + deep: false, `{"a":1,}`: false, `[1]`: false,
		"\xef\xbb\xbf{}": true, "": true, "  \n": true, `{"permissions":{}}`: true,
	} {
		for _, name := range []string{"settings.json", "settings.local.json"} {
			dir := t.TempDir()
			settings(t, dir, name, body)
			file, err := Unreadable(dir)
			if (err == nil) != readable || !readable && file != filepath.Join(dir, ".claude", name) {
				t.Errorf("%.30q in %s: %q, %v", body, name, file, err)
			}
		}
	}
	if file, err := Unreadable(t.TempDir()); err != nil {
		t.Errorf("no files: %q, %v", file, err)
	}
}

// What is not JSON whitespace before a document is read by no reader of orch:
// the check that names the file agrees with the one that lists its rules.
func TestOneReaderOfASettingsFile(t *testing.T) {
	for _, before := range []string{"\u00a0", "\f", "\v", "\u2028"} {
		path, root := project(t)
		settings(t, root, "settings.json", before+`{"permissions":{"allow":["Bash(cat:*)"]}}`)
		file, err := Unreadable(root)
		if listed := len(check(t, path, root).Pending) > 0; !listed && err == nil {
			t.Errorf("%q: nothing listed and nothing unreadable (%q)", before, file)
		}
	}
}

// A byte order mark does not hide what a file holds.
func TestAByteOrderMarkHidesNothing(t *testing.T) {
	path, root := project(t)
	settings(t, root, "settings.json", "\xef\xbb\xbf"+`{"permissions":{"allow":["Bash(cat:*)"]}}`)
	if got := ids(check(t, path, root).Pending); !slices.Equal(got, []string{"Bash(cat:*)"}) {
		t.Errorf("pending = %q", got)
	}
}
