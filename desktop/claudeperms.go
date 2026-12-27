package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// The tasks view's "Allow…" on a task whose claude agent was refused tool
// calls (the task's permission_denials, internal/dashboard): the rules to
// propose, and the write of the ones the person kept into the folder's
// .claude/settings.json, which the run passes to every claude dispatch
// (internal/engine/claudesettings.go).

// claudeSettingsRel is the project settings file a worktree checks out and
// the run passes on; settings.local.json is the person's own.
const claudeSettingsRel = ".claude/settings.json"

// ClaudeAllowProposal is bound: the claude allow rules that would let the
// denied calls through, as doctor.DeniedCallRules proposes them — one
// `Bash(<program>:*)` per program a command ran, other tools by name, never a
// blanket rule. Empty when none can be proposed.
func (f *Files) ClaudeAllowProposal(denied []string) []string {
	rules := doctor.DeniedCallRules(denied)
	if rules == nil {
		return []string{}
	}
	return rules
}

// AllowClaude is bound: adds rules to permissions.allow in root's
// .claude/settings.json, creating the folder and the file when there are
// none, and records them in the project's grants (internal/grants), which is
// what reaches a task whose worktree has its own settings file. It returns
// the rules settings.json did not have (none when all were there). Bound to
// the window only: a person grants, never an agent. Every
// other key and rule is kept, in its order; a rule already allowed is not
// repeated. A blanket rule (doctor.IsBlanketRule) is refused before anything
// is read, and a file that is not a settings object is refused, never
// rewritten. A server's folder is read and written on the server, through
// the seam the editor saves with.
func (f *Files) AllowClaude(root string, rules []string) ([]string, error) {
	for _, rule := range rules {
		if doctor.IsBlanketRule(rule) {
			return nil, codedErr("claude.blanket_rule", "orch does not add "+quoteRule(rule)+": it would allow more than one program", "rule", rule)
		}
	}
	h, p, remote, err := f.router.folder(root)
	if err != nil {
		return nil, err
	}
	var files settingsFiles = f.localFiles("")
	if remote {
		files = h.Files()
	}
	if !remote {
		// What the seam's write would not notice: a read-only file, a link.
		if err := localSettingsProblem(p); err != nil {
			return nil, err
		}
	}
	ctx := context.Background()
	// The ledger is read first, so a broken one stops before anything is
	// written.
	ledger, version, err := readGrants(ctx, files, p)
	if err != nil {
		return nil, err
	}
	next, _, err := grants.Merge(ledger, rules, "desktop", time.Now())
	if err != nil {
		return nil, codedErr("claude.grants_invalid", grants.Rel+" is not a grants file orch can read; nothing was granted", "file", grants.Rel)
	}
	added, err := allowClaudeRules(ctx, files, p, rules)
	if err != nil || next == nil {
		return added, err
	}
	if err := writeGrants(ctx, files, p, next, version); err != nil {
		return nil, codedErr("claude.grants_not_recorded", "the rules are in "+claudeSettingsRel+" but could not be recorded in "+grants.Rel+" ("+err.Error()+"); try again",
			"file", grants.Rel, "reason", err.Error())
	}
	return added, nil
}

func localSettingsProblem(root string) error {
	code, reason := doctor.ClaudeSettingsProblem(root)
	switch code {
	case "claude.settings_readonly":
		return codedErr("claude.settings_readonly", claudeSettingsRel+" is read-only; nothing was written", "file", claudeSettingsRel)
	case "claude.settings_link":
		return codedErr("claude.settings_link", claudeSettingsRel+" leads outside the project; nothing was written", "file", claudeSettingsRel)
	case "claude.grants_invalid":
		return codedErr("claude.grants_invalid", grants.Rel+" is not a grants file orch can read; nothing was granted", "file", grants.Rel)
	case "claude.settings_invalid":
		return codedErr("claude.settings_invalid", claudeSettingsRel+" cannot take the rules ("+reason+"); nothing was written",
			"file", claudeSettingsRel, "reason", reason)
	}
	return nil
}

// readGrants is the project's ledger and the version the write must expect;
// no file is an empty one.
func readGrants(ctx context.Context, files settingsFiles, root string) ([]byte, string, error) {
	content, err := files.Read(ctx, root, grants.Rel)
	if err != nil {
		return nil, "", nil // the write expects no file, and conflicts with one
	}
	if content.Binary || content.Truncated {
		return nil, "", codedErr("claude.grants_invalid", grants.Rel+" is not a grants file orch can read; nothing was granted", "file", grants.Rel)
	}
	return []byte(content.Text), content.Version, nil
}

// writeGrants writes the ledger against the version read, making its folders
// when a project that never ran has none.
func writeGrants(ctx context.Context, files settingsFiles, root string, data []byte, version string) error {
	res, err := files.Write(ctx, root, grants.Rel, string(data), version)
	if err != nil && version == "" {
		// Either folder may be there already: the write says what is wrong.
		_, _ = files.Create(ctx, root, "", ".orchestrator", true)
		_, _ = files.Create(ctx, root, ".orchestrator", "state", true)
		res, err = files.Write(ctx, root, grants.Rel, string(data), "")
	}
	if err == nil && res.Conflict {
		err = errors.New("it changed while orch was writing it")
	}
	return err
}

// settingsFiles is the part of the workspace seam the write needs.
type settingsFiles interface {
	Read(ctx context.Context, root, rel string) (workspace.FileContent, error)
	Write(ctx context.Context, root, rel, text, expected string) (workspace.WriteResult, error)
	Create(ctx context.Context, root, rel, name string, isDir bool) (string, error)
}

// allowClaudeRules reads the settings, merges the rules in and writes them
// back against the version read, so an edit made in between is never
// overwritten: the merge is redone once on the new text. A read that fails
// is taken for no file; the write then expects none, and a file that is
// there after all is a conflict, answered with the read's error. A missing
// .claude folder is created on the way.
func allowClaudeRules(ctx context.Context, files settingsFiles, root string, rules []string) ([]string, error) {
	for range 2 {
		var raw []byte
		content, readErr := files.Read(ctx, root, claudeSettingsRel)
		if readErr == nil {
			if content.Binary || content.Truncated {
				return nil, codedErr("claude.settings_invalid", claudeSettingsRel+" cannot take the rules (it is not a text file orch can read); nothing was written",
					"file", claudeSettingsRel, "reason", "not a text file")
			}
			raw = []byte(content.Text)
		}
		out, added, err := scaffold.MergeAllowRules(raw, rules)
		if err != nil {
			return nil, codedErr("claude.settings_invalid", claudeSettingsRel+" cannot take the rules ("+err.Error()+"); nothing was written",
				"file", claudeSettingsRel, "reason", err.Error())
		}
		if len(added) == 0 {
			return nil, nil
		}
		res, err := files.Write(ctx, root, claudeSettingsRel, string(out), content.Version)
		if err != nil && readErr != nil {
			// No file, and maybe no folder for it: make the folder, write again.
			if _, mkErr := files.Create(ctx, root, "", ".claude", true); mkErr == nil {
				res, err = files.Write(ctx, root, claudeSettingsRel, string(out), "")
			}
		}
		if err != nil {
			return nil, err
		}
		if !res.Conflict {
			return added, nil
		}
		if readErr != nil {
			return nil, readErr // it exists, and could not be read
		}
	}
	return nil, codedErr("claude.settings_changed", claudeSettingsRel+" kept changing while orch added the rules; nothing was written", "file", claudeSettingsRel)
}

func quoteRule(rule string) string {
	if strings.TrimSpace(rule) == "" {
		return "an empty rule"
	}
	return "`" + rule + "`"
}
