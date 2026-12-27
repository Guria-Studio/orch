package local

import (
	"errors"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// A person's claude allow rules, from the app's window: the same on this Mac
// and, through the daemon, on a server. record is the person's record of
// approved rules (internal/grants), which the caller chooses, never the page.

const (
	claudeSettingsRel = ".claude/settings.json"
	claudeRecordName  = "~/.orch/" + grants.Name
)

// GrantClaude approves rules for the folder at root and adds them to its
// settings; it returns those the settings did not have.
func GrantClaude(record, root string, rules []string) ([]string, error) {
	added, err := scaffold.GrantClaudeRulesAt(record, root, rules, "desktop")
	return claudeAnswer(added, err)
}

// RemoveClaude refuses rules for the folder at root and takes them out of its
// settings; it returns those that were there.
func RemoveClaude(record, root string, rules []string) ([]string, error) {
	removed, err := scaffold.RemoveClaudeRulesAt(record, root, rules, "desktop")
	return claudeAnswer(removed, err)
}

// LeaveClaude records that the person was shown the rules and approved none of
// them; it returns nothing.
func LeaveClaude(record, root string, ids []string) ([]string, error) {
	return claudeAnswer(nil, scaffold.LeaveClaudeRulesAt(record, root, ids, "desktop"))
}

// claudeAnswer gives a refusal the code the window translates.
func claudeAnswer(rules []string, err error) ([]string, error) {
	if rules == nil {
		rules = []string{}
	}
	var refused *scaffold.GrantError
	if !errors.As(err, &refused) {
		return rules, err
	}
	text := refused.Error()
	switch refused.Code {
	case "claude.blanket_rule":
		return nil, workspace.NewCoded("claude.blanket_rule", text, "rule", refused.Rule)
	case "claude.settings_readonly":
		return nil, workspace.NewCoded("claude.settings_readonly", text, "file", claudeSettingsRel)
	case "claude.settings_link":
		return nil, workspace.NewCoded("claude.settings_link", text, "file", claudeSettingsRel)
	case "claude.grants_invalid":
		return nil, workspace.NewCoded("claude.grants_invalid", text, "file", claudeRecordName, "reason", refused.Reason)
	case "claude.grants_not_recorded":
		return nil, workspace.NewCoded("claude.grants_not_recorded", text, "file", claudeRecordName, "reason", refused.Reason)
	}
	return nil, workspace.NewCoded("claude.settings_invalid", text, "file", claudeSettingsRel, "reason", refused.Reason)
}
