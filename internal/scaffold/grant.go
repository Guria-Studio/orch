package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
)

// GrantError is why nothing was granted: Code names the case for a screen.
type GrantError struct{ Code, Reason string }

func (e *GrantError) Error() string { return e.Reason + "; nothing was granted" }

// GrantClaudeRules is a person allowing claude agents rules: they are added to
// the project's .claude/settings.json and recorded in internal/grants, which
// is what reaches a worktree. It returns the rules the settings file did not
// have. Only a person's command or screen may call it, never an agent, an MCP
// tool or a run.
func GrantClaudeRules(root string, rules []string, via string) ([]string, error) {
	for _, r := range rules {
		if doctor.IsBlanketRule(r) {
			return nil, &GrantError{"claude.blanket_rule", fmt.Sprintf("orch does not add %q: it would allow more than one program", r)}
		}
	}
	if code, reason := doctor.ClaudeSettingsProblem(root); code != "" {
		return nil, &GrantError{code, reason}
	}
	ledger := filepath.Join(root, filepath.FromSlash(grants.Rel))
	raw, err := os.ReadFile(ledger) // #nosec G304 -- the project's own ledger
	if err != nil && !os.IsNotExist(err) {
		return nil, &GrantError{"claude.grants_invalid", err.Error()}
	}
	next, _, err := grants.Merge(raw, rules, via, time.Now())
	if err != nil {
		return nil, &GrantError{"claude.grants_invalid", err.Error()}
	}
	added, err := AllowClaudeRules(root, rules)
	if err != nil {
		return nil, &GrantError{"claude.settings_invalid", err.Error()}
	}
	if next != nil {
		if err := writeLedger(ledger, next); err != nil {
			return added, fmt.Errorf("the rules are in .claude/settings.json but were not recorded, so a worktree with its own copy will not get them: %w", err)
		}
	}
	return added, nil
}

// writeLedger replaces the ledger in one step: the engine reads it while a
// run goes.
func writeLedger(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".grants-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
