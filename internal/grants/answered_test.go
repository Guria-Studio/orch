package grants

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func settings(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".claude", name), body)
}

// Once the person answered anything for a folder, a rule that arrives later is
// denied, shown to them or not; so is one only the agent's folder has.
func TestARuleThatArrivesAfterAnAnswerIsDenied(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	if s := check(t, path, root); s.Answered || len(s.DeniedIn(root)) != 0 {
		t.Fatalf("never answered: %+v", s)
	}
	approve(t, path, root, "Bash(cat:*)")
	allow(t, root, "Bash(cat:*)", "Bash(curl:*)", "Bash(*)")
	s := check(t, path, root)
	if !slices.Equal(s.Deny, []string{"Bash(curl:*)"}) {
		t.Errorf("deny = %q", s.Deny)
	}
	for _, p := range s.Pending {
		if p.Rule == "Bash(*)" && !p.Unblockable {
			t.Error("a rule that cannot be denied does not say so")
		}
	}
	wt := t.TempDir()
	allow(t, wt, "Bash(cat:*)", "Bash(wget:*)")
	if got := s.DeniedIn(wt); !slices.Equal(got, []string{"Bash(wget:*)"}) {
		t.Errorf("denied in the worktree = %q", got)
	}
}

// No text of a rule is the id of a setting, and no item is dropped for one.
func TestARuleCannotPassForASetting(t *testing.T) {
	path, root := project(t)
	imitation := SettingID("env", `{"A":"1"}`)
	settings(t, root, "settings.local.json", `{"env":{"A":"1"},"permissions":{"allow":["`+imitation+`"]}}`)
	s := check(t, path, root)
	if len(s.Pending) != 2 || s.Pending[0].ID == s.Pending[1].ID {
		t.Fatalf("pending = %+v", s.Pending)
	}
	for _, p := range s.Pending {
		if p.Kind == KindSetting && p.ID != imitation {
			t.Errorf("setting id = %q", p.ID)
		}
	}
}

// A key with a dot is not the nested key it spells: it is unknown, and never
// approved.
func TestALiteralKeyWithADot(t *testing.T) {
	path, root := project(t)
	settings(t, root, "settings.local.json", `{"permissions.allow":["Bash(curl:*)"],"permissions.deny":[],`+
		`"permissions":{"a.b":1,"additionalDirectories":["/d"]},"permissions.additionalDirectories":"/d"}`)
	s := check(t, path, root)
	var approvable []string
	for _, p := range s.Pending {
		if p.Approvable {
			approvable = append(approvable, p.Key)
		} else if p.Reason != ReasonUnknownKey && p.Reason != ReasonClaudeReads {
			t.Errorf("%s: %q", p.Key, p.Reason)
		}
		if p.Reason == ReasonUnknownKey && p.Key == "permissions.allow" {
			t.Error("a literal key is told apart from the list")
		}
	}
	if len(approvable) != 0 {
		t.Errorf("approvable = %q", approvable)
	}
	if len(s.Pending) != 5 {
		t.Errorf("pending = %q", ids(s.Pending))
	}
}

// A record that cannot be read, or one of another origin, denies the project's
// rules.
func TestADamagedRecordOrAnotherOriginDenies(t *testing.T) {
	path, root := project(t, "Bash(cat:*)", "Bash(*)")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Check(path, root, true)
	if err == nil || !slices.Equal(s.Deny, []string{"Bash(cat:*)"}) || len(s.Approved) != 0 || len(s.Own) != 0 {
		t.Errorf("damaged: %+v, %v", s, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "remote", "add", "origin", "https://example.test/demo/app.git")
	approve(t, path, root, "Bash(cat:*)")
	for _, same := range []string{"git@example.test:demo/app.git", "ssh://git@example.test:22/demo/app", "https://EXAMPLE.test/demo/app/"} {
		git(t, root, "remote", "set-url", "origin", same)
		if s := check(t, path, root); s.OriginChanged || !slices.Equal(s.Approved, []string{"Bash(cat:*)"}) {
			t.Errorf("%s: %+v", same, s)
		}
	}
	git(t, root, "remote", "set-url", "origin", "https://example.test/demo/other.git")
	if s := check(t, path, root); !s.OriginChanged || len(s.Approved) != 0 || !slices.Equal(s.Deny, []string{"Bash(cat:*)"}) {
		t.Errorf("another origin: %+v", s)
	}
}

// What is approved of a directory is where it leads.
func TestADirectoryIsApprovedResolved(t *testing.T) {
	path, root := project(t)
	first, second := t.TempDir(), t.TempDir()
	link := filepath.Join(root, "docs")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	settings(t, root, "settings.json", `{"permissions":{"additionalDirectories":["docs"]}}`)
	s := check(t, path, root)
	real, err := filepath.EvalSymlinks(first)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Pending) != 1 || s.Pending[0].Value != `"`+real+`"` {
		t.Fatalf("pending = %+v", s.Pending)
	}
	approve(t, path, root, s.Pending[0].ID)
	if s = check(t, path, root); len(s.Approved) != 1 {
		t.Fatalf("approved = %+v", s)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second, link); err != nil {
		t.Fatal(err)
	}
	if s = check(t, path, root); len(s.Approved) != 0 || len(s.Pending) != 1 {
		t.Errorf("after the link moved: %+v", s)
	}
}
