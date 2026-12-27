package scaffold

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Guria-Studio/orch/internal/approvals"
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

const settingPrefix = "setting:"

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

// GrantClaudeRulesAt is GrantClaudeRules with the record at path record. ids
// name rules, or settings of the project as internal/grants names them
// (grants.SettingID), which are approved and not written.
func GrantClaudeRulesAt(record, root string, ids []string, via string) ([]string, error) {
	worktrees := doctor.WorktreeMode(root)
	have := grants.ProjectRules(root)
	items := grants.Items(root, worktrees)
	var rules []string
	ids = slices.Clone(ids)
	for i, id := range ids {
		if strings.HasPrefix(id, settingPrefix) {
			if !slices.ContainsFunc(items, func(it grants.Item) bool { return it.ID == id && it.Reason == "" }) {
				return nil, &GrantError{Code: "claude.settings_invalid", Reason: "that setting is not in the project's files as it was shown, or cannot be approved"}
			}
			continue
		}
		id = grants.RuleOf(id)
		ids[i] = grants.RuleID(id)
		// A rule orch would not write itself is approved only when a person
		// already wrote it in the project, and it names a program.
		if len(id) > maxRule || approvals.Printable(id) != id || strings.ContainsFunc(id, unicode.IsControl) || grants.Unbounded(id) ||
			(doctor.IsBlanketRule(id) && !slices.Contains(have, id)) {
			return nil, &GrantError{Code: "claude.blanket_rule", Rule: id, Reason: fmt.Sprintf("orch does not add %q: it would allow more than one program", id)}
		}
		rules = append(rules, id)
	}
	if err := checkProject(record, root); err != nil {
		return nil, err
	}
	added, err := AllowClaudeRules(root, rules)
	if err != nil {
		return nil, &GrantError{Code: "claude.settings_invalid", Reason: err.Error()}
	}
	// orch's own need no approval, and one would outlast the script it was
	// given for: they are only no longer refused.
	own := grants.Own(root, root)
	var approve, restore []string
	for _, id := range ids {
		if slices.Contains(own, grants.RuleOf(id)) {
			restore = append(restore, id)
		} else {
			approve = append(approve, id)
		}
	}
	err = grants.Approve(record, root, approve, worktrees, via, time.Now())
	if err == nil && len(restore) > 0 {
		err = grants.Restore(record, root, restore)
	}
	if err != nil {
		return added, &GrantError{Code: "claude.grants_not_recorded", Reason: fmt.Sprintf(
			"the rules are in .claude/settings.json but were not recorded, so agents do not get them: %v", err)}
	}
	return added, nil
}

// LeaveClaudeRules records that the person was shown ids and approved none of
// them: from here on the rules among them are denied to claude dispatches.
// Only a person's command or screen may call it.
func LeaveClaudeRules(root string, ids []string, via string) error {
	record, err := grants.Path()
	if err != nil {
		return &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return LeaveClaudeRulesAt(record, root, ids, via)
}

// LeaveClaudeRulesAt is LeaveClaudeRules with the record at path record.
func LeaveClaudeRulesAt(record, root string, ids []string, via string) error {
	if err := grants.Left(record, root, ids, via, time.Now()); err != nil {
		return &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return nil
}

// RemoveClaudeRules is a person refusing or revoking rules and settings: the
// record keeps them refused and they are taken out of the project's files. It
// returns those that were in one. Only a person's command or screen may call
// it.
func RemoveClaudeRules(root string, ids []string, via string) ([]string, error) {
	record, err := grants.Path()
	if err != nil {
		return nil, &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return RemoveClaudeRulesAt(record, root, ids, via)
}

// RemoveClaudeRulesAt is RemoveClaudeRules with the record at path record.
func RemoveClaudeRulesAt(record, root string, ids []string, via string) ([]string, error) {
	if err := checkProject(record, root); err != nil {
		return nil, err
	}
	items := grants.Items(root, doctor.WorktreeMode(root))
	ids = slices.Clone(ids)
	var texts []string
	for i, id := range ids {
		if !strings.HasPrefix(id, settingPrefix) {
			text := grants.RuleOf(id)
			texts, ids[i] = append(texts, text), grants.RuleID(text)
		}
	}
	// Refused first: from here on no dispatch gets them.
	if err := grants.Refuse(record, root, ids, via, time.Now()); err != nil {
		return nil, &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	var removed []string
	gone := func(list []string) {
		for _, id := range list {
			if !slices.Contains(removed, id) {
				removed = append(removed, id)
			}
		}
	}
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json", ".mcp.json"} {
		path := filepath.Join(root, name)
		err := editFile(path, root, false, func(raw []byte) ([]byte, error) {
			var settings []grants.Item
			for _, it := range items {
				if it.Kind == grants.KindSetting && slices.Contains(ids, it.ID) && slices.Contains(it.Files, filepath.Base(name)) {
					settings = append(settings, it)
				}
			}
			out, took, err := RemoveAllowRules(raw, texts)
			if err != nil {
				return nil, err
			}
			gone(took)
			if out != nil {
				raw = out
			}
			cut, took, err := removeSettings(root, raw, settings)
			if err != nil {
				return nil, err
			}
			gone(took)
			if cut != nil {
				return cut, nil
			}
			return out, nil
		})
		if err != nil {
			return removed, &GrantError{Code: "claude.settings_invalid", Reason: err.Error()}
		}
	}
	return removed, nil
}

// removeSettings is raw, a settings file or .mcp.json, without the settings
// items that still have the value shown, and their ids; a nil out means
// nothing to write.
func removeSettings(root string, raw []byte, items []grants.Item) (out []byte, removed []string, err error) {
	if len(items) == 0 || len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, nil
	}
	top, err := decodeOrdered(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w (%w)", ErrNotAnObject, err)
	}
	same := func(v json.RawMessage, value string) bool {
		var a, b any
		return json.Unmarshal(v, &a) == nil && json.Unmarshal([]byte(value), &b) == nil && reflect.DeepEqual(a, b)
	}
	for _, it := range items {
		parent, key := "", it.Key
		if k, ok := strings.CutPrefix(key, "permissions."); ok {
			parent, key = "permissions", k
		} else if k, ok := strings.CutPrefix(key, ".mcp.json."); ok {
			parent, key = "mcpServers", k
		}
		if k, literal := grants.LiteralKey(key); literal {
			key = k
		}
		obj := top
		if parent != "" {
			p, ok := top.get(parent)
			if !ok {
				continue
			}
			if obj, err = decodeOrdered(p); err != nil {
				return nil, nil, fmt.Errorf("%s is not an object (%w)", parent, err)
			}
		}
		v, ok := obj.get(key)
		if !ok {
			continue
		}
		var list []json.RawMessage
		switch {
		case it.Key == "permissions.additionalDirectories" && json.Unmarshal(v, &list) == nil:
			kept := slices.DeleteFunc(slices.Clone(list), func(e json.RawMessage) bool { return grants.DirValue(root, e) == it.Value })
			if len(kept) == len(list) {
				continue
			}
			b, err := json.Marshal(kept)
			if err != nil {
				return nil, nil, err
			}
			obj.set(key, b)
		case same(v, it.Value):
			obj.remove(key)
		default:
			continue
		}
		if parent != "" {
			top.set(parent, obj.encode())
		}
		removed = append(removed, it.ID)
	}
	if len(removed) == 0 {
		return nil, nil, nil
	}
	var b bytes.Buffer
	if err := json.Indent(&b, top.encode(), "", "  "); err != nil {
		return nil, nil, fmt.Errorf("format the settings: %w", err)
	}
	b.WriteByte('\n')
	return b.Bytes(), removed, nil
}

// checkProject is why the project's settings or the record cannot be written.
func checkProject(record, root string) error {
	if code, reason := doctor.ClaudeFileProblem(root); code != "" {
		return &GrantError{Code: code, Reason: reason}
	}
	if _, err := grants.Check(record, root, doctor.WorktreeMode(root)); err != nil {
		return &GrantError{Code: "claude.grants_invalid", Reason: err.Error()}
	}
	return nil
}
