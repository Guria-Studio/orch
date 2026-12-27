package scaffold

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
)

// GrantError is why nothing was granted, or with code claude.grants_not_recorded
// why a written rule was not recorded: Code names the case for a screen.
type GrantError struct {
	Code, Reason string
	// Rule is the rule refused, for claude.blanket_rule.
	Rule string
}

func (e *GrantError) Error() string {
	if e.Code == "claude.grants_not_recorded" {
		return e.Reason
	}
	return e.Reason + "; nothing was granted"
}

// maxRule caps a rule's length.
const maxRule = 512

// GrantClaudeRules is a person allowing claude agents rules: they are added to
// the project's .claude/settings.json and approved in the person's record
// (internal/grants). It returns the rules the settings file did not have. Only
// a person's command or screen may call it, never an agent, an MCP tool or a
// run.
func GrantClaudeRules(root string, rules []string, via string) ([]string, error) {
	record, err := grants.Path()
	if err != nil {
		return nil, &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return GrantClaudeRulesAt(record, root, rules, via)
}

// GrantClaudeRulesAt is GrantClaudeRules with the record at path record.
func GrantClaudeRulesAt(record, root string, rules []string, via string) ([]string, error) {
	// A rule orch would not write itself is approved only when a person
	// already wrote it in the project, and it names a program.
	have := grants.ProjectRules(root)
	for _, r := range rules {
		if len(r) > maxRule || strings.ContainsFunc(r, unicode.IsControl) || grants.Unbounded(r) ||
			(doctor.IsBlanketRule(r) && !slices.Contains(have, r)) {
			return nil, &GrantError{Code: "claude.blanket_rule", Rule: r, Reason: fmt.Sprintf("orch does not add %q: it would allow more than one program", r)}
		}
	}
	if err := checkProject(record, root); err != nil {
		return nil, err
	}
	added, err := AllowClaudeRules(root, rules)
	if err != nil {
		return nil, &GrantError{Code: "claude.settings_invalid", Reason: err.Error()}
	}
	if err := grants.Approve(record, root, rules, via, time.Now()); err != nil {
		return added, &GrantError{Code: "claude.grants_not_recorded", Reason: fmt.Sprintf(
			"the rules are in .claude/settings.json but were not recorded, so agents do not get them: %v", err)}
	}
	return added, nil
}

// RemoveClaudeRules is a person refusing allow rules: the record keeps them
// refused and they are taken out of the project's settings files. It returns
// the rules that were in one. Only a person's command or screen may call it.
func RemoveClaudeRules(root string, rules []string, via string) ([]string, error) {
	record, err := grants.Path()
	if err != nil {
		return nil, &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return RemoveClaudeRulesAt(record, root, rules, via)
}

// RemoveClaudeRulesAt is RemoveClaudeRules with the record at path record.
func RemoveClaudeRulesAt(record, root string, rules []string, via string) ([]string, error) {
	if err := checkProject(record, root); err != nil {
		return nil, err
	}
	// Refused first: from here on no dispatch gets them.
	if err := grants.Refuse(record, root, rules, via, time.Now()); err != nil {
		return nil, &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	var removed []string
	for _, name := range []string{"settings.json", "settings.local.json"} {
		path := filepath.Join(root, ".claude", name)
		err := editFile(path, root, false, func(raw []byte) ([]byte, error) {
			out, gone, err := RemoveAllowRules(raw, rules)
			for _, r := range gone {
				if !slices.Contains(removed, r) {
					removed = append(removed, r)
				}
			}
			return out, err
		})
		if err != nil {
			return removed, &GrantError{Code: "claude.settings_invalid", Reason: err.Error()}
		}
	}
	return removed, nil
}

// checkProject is why the project's settings or the record cannot be written.
func checkProject(record, root string) error {
	if code, reason := doctor.ClaudeFileProblem(root); code != "" {
		return &GrantError{Code: code, Reason: reason}
	}
	if _, err := grants.Check(record, root); err != nil {
		return &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return nil
}
