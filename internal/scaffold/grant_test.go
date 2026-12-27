package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/grants"
)

// A grant writes the project's settings and records who granted it through
// what; a rule already in the file is still recorded, so that it reaches a
// worktree whose own copy is older.
func TestGrantClaudeRules(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(root, ".claude", "settings.json")
	if err := os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(cat:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := GrantClaudeRules(root, []string{"Bash(cat:*)", "Bash(ls:*)"}, "cli")
	if err != nil || !slices.Equal(added, []string{"Bash(ls:*)"}) {
		t.Fatalf("added = %q, %v", added, err)
	}
	gs, err := grants.Load(root)
	if err != nil || len(gs) != 2 || gs[0].Rule != "Bash(cat:*)" || gs[0].Via != "cli" || gs[0].At == "" {
		t.Errorf("ledger = %+v, %v", gs, err)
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
		"malformed":      {`{nope`, 0o600, []string{"Bash(ls:*)"}, "claude.settings_invalid"},
		"read-only":      {`{}`, 0o400, []string{"Bash(ls:*)"}, "claude.settings_readonly"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(root, ".claude", "settings.json")
			if err := os.WriteFile(p, []byte(tc.settings), tc.mode); err != nil {
				t.Fatal(err)
			}
			_, err := GrantClaudeRules(root, tc.rules, "cli")
			var ge *GrantError
			if !errors.As(err, &ge) || ge.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if b, _ := os.ReadFile(p); string(b) != tc.settings {
				t.Errorf("the file was rewritten: %s", b)
			}
			if _, err := os.Stat(filepath.Join(root, grants.Rel)); !os.IsNotExist(err) {
				t.Errorf("a grant was recorded: %v", err)
			}
		})
	}
}
