package main

import (
	"context"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// The tasks view's "Allow…" on a task whose claude agent was refused tool
// calls (the task's permission_denials, internal/dashboard): the rules to
// propose, and the write of the ones the person kept into the folder's
// .claude/settings.json, which the run passes to every claude dispatch
// (internal/engine/claudesettings.go).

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

// AllowClaude is bound: a person allowing root's claude agents rules. They
// are added to permissions.allow in the folder's .claude/settings.json and
// approved in the person's own ~/.orch record (internal/grants), which is
// what a dispatch passes. It returns the rules settings.json did not have. A
// server's folder is written on the server, by the app's part there, into the
// server user's record; a part from before that answers
// claude.server_unsupported and writes nothing. Bound to the window only: a
// person grants, never an agent.
func (f *Files) AllowClaude(root string, rules []string) ([]string, error) {
	return f.decideClaude(root, rules, claudeDecider.GrantClaude, local.GrantClaude)
}

// RemoveClaudeRules is bound: a person refusing allow rules. They are taken
// out of the folder's settings files and recorded as refused, so no dispatch
// passes them; it returns those that were there. A server's folder as
// AllowClaude.
func (f *Files) RemoveClaudeRules(root string, rules []string) ([]string, error) {
	return f.decideClaude(root, rules, claudeDecider.RemoveClaude, local.RemoveClaude)
}

// LeaveClaudeRules is bound: a person was shown these ids and approved none of
// them, so the rules among them are denied to claude dispatches until approved.
// A server's folder as AllowClaude.
func (f *Files) LeaveClaudeRules(root string, ids []string) ([]string, error) {
	return f.decideClaude(root, ids, claudeDecider.LeaveClaude, local.LeaveClaude)
}

// claudeDecider is a server's part of a decision (internal/workspace/remote).
type claudeDecider interface {
	GrantClaude(ctx context.Context, root string, rules []string) ([]string, error)
	RemoveClaude(ctx context.Context, root string, rules []string) ([]string, error)
	LeaveClaude(ctx context.Context, root string, ids []string) ([]string, error)
}

func (f *Files) decideClaude(root string, rules []string,
	there func(claudeDecider, context.Context, string, []string) ([]string, error),
	here func(record, root string, rules []string) ([]string, error),
) ([]string, error) {
	h, p, remote, err := f.router.folder(root)
	if err != nil {
		return nil, err
	}
	if remote {
		server, ok := h.(claudeDecider)
		if !ok {
			return nil, badTarget(root)
		}
		return there(server, context.Background(), p, rules)
	}
	dir, err := f.open(p)
	if err != nil {
		return nil, err
	}
	_ = dir.Close() // opened to be admitted
	record, err := grants.Path()
	if err != nil {
		return nil, err
	}
	return here(record, p, rules)
}
