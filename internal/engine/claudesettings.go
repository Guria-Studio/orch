package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
)

// claudeSettingsFiles are the project-level settings claude loads from its
// working directory, lowest precedence first.
var claudeSettingsFiles = []string{"settings.json", "settings.local.json"}

// readSettings is a settings file as claude reads it; false when there is none
// or claude would refuse it too.
func readSettings(path string) (map[string]any, bool) {
	raw, err := os.ReadFile(path) // #nosec G304 -- the project's own settings file
	if err != nil {
		return nil, false
	}
	var doc map[string]any
	if json.Unmarshal(grants.Text(raw), &doc) != nil {
		return nil, false
	}
	return doc, true
}

// readingDenials deny the options that make a command in the recommended
// groups write a file or run a program. Rules match the text of a command, so
// these narrow what usually gets typed and are no wall.
var readingDenials = []string{
	"Bash(git log*--output*)", "Bash(git diff*--output*)", "Bash(git show*--output*)",
	"Bash(rg*--pre *)", "Bash(rg*--pre=*)", "Bash(rg*--hostname-bin*)",
}

// takenBack marks what the person took back and no deny holds.
const takenBack = "taken_back"

var errOriginChanged = errors.New("the repository's origin is not the one you approved in: approve again")

// ClaudeSettings are what a claude orch starts headless in workdir, on the
// project in root, is given with `--settings`: a task's dispatch, and any
// other. A record that cannot be used gives nothing approved, and says why.
func ClaudeSettings(root, workdir string) (string, error) {
	out, _, err := dispatchSettings(root, workdir)
	return out, err
}

func dispatchClaudeSettings(root, workdir string) string {
	out, _, _ := dispatchSettings(root, workdir)
	return out
}

// dispatchSettings are the claude settings orch passes with `--settings`: of
// the project's own, what only restricts (deny and ask rules) and what the
// person approved (internal/grants), with orch's denials — on the ways of
// granting, which are a person's only, readingDenials, and the rules the
// person was asked about and did not approve. workdir is where the agent
// works: a setting claude reads there by itself is not passed again. pending
// are the items left out; err says why none could be approved.
//
// `--settings` is honoured in a directory nobody trusted, and every worktree
// of an untrusted project is one (#231, #361).
func dispatchSettings(root, workdir string) (settings string, pending []grants.Pending, err error) {
	if root == "" {
		return "", nil, nil
	}
	perms := map[string]any{}
	doc := map[string]any{"permissions": perms}
	restrict := func(dir string) {
		for _, name := range claudeSettingsFiles {
			file, _ := readSettings(filepath.Join(dir, ".claude", name))
			p, _ := file["permissions"].(map[string]any)
			for _, k := range []string{"ask", "deny"} {
				if v, ok := p[k].([]any); ok {
					mergeSettings(perms, map[string]any{k: v})
				}
			}
		}
	}
	restrict(root)
	if workdir != root {
		restrict(workdir)
	}

	record, err := grants.Path()
	var st grants.State
	if err == nil {
		err = grants.Prune(record, root)
	}
	if err == nil {
		st, err = grants.CheckIn(record, root, workdir, workdir != root)
	} else {
		st = grants.DenyAll(root)
	}
	allow := []any{}
	for _, a := range st.Entries {
		switch {
		case a.Kind == grants.KindRule:
			allow = append(allow, a.Rule)
		case claudeHasIt(a.Item, workdir):
		// A folder inside the project is never passed as the project's own
		// path, which is not the agent's in a worktree: its working folder
		// covers its copy of it.
		case a.Key == "permissions.additionalDirectories" && inProject(root, a.Value):
		default:
			var value any
			if json.Unmarshal([]byte(a.Value), &value) != nil {
				continue
			}
			key, under := a.Key, doc
			if k, ok := strings.CutPrefix(a.Key, "permissions."); ok {
				key, under = k, perms
			}
			if key == "additionalDirectories" {
				value = []any{value}
			}
			mergeSettings(under, map[string]any{key: value})
		}
	}
	// orch's own rules, for the scripts in the folder the agent works in,
	// which it may then not edit. A record that cannot be read may hold that
	// the person took one back.
	var scripts []string
	if err == nil {
		for _, rule := range st.Own {
			if !slices.Contains(allow, any(rule)) {
				allow = append(allow, rule)
			}
			if script, ok := strings.CutPrefix(rule, "Bash("); ok {
				script = strings.TrimSuffix(script, ":*)")
				if abs, aerr := filepath.Abs(filepath.Join(workdir, script)); aerr == nil {
					scripts = append(scripts, abs)
				}
			}
		}
	}
	deny := []any{"Bash(orch claude-permissions:*)", "Bash(orch agy-permissions:*)"}
	for _, r := range readingDenials {
		deny = append(deny, r)
	}
	for _, r := range st.Deny {
		deny = append(deny, r)
	}
	if workdir != root {
		for _, r := range st.DeniedIn(workdir) {
			if !slices.Contains(deny, any(r)) {
				deny = append(deny, r)
			}
		}
	}
	var personal []string
	if abs, aerr := filepath.Abs(root); aerr == nil {
		personal = append(personal, filepath.Join(abs, ".claude", "settings.json"), filepath.Join(abs, ".claude", "settings.local.json"))
	}
	if record != "" {
		personal = append(personal, record)
	}
	for _, p := range append(personal, scripts...) {
		// `//path` is claude's spelling of an absolute path.
		deny = append(deny, "Edit(/"+literalPath(p)+")")
	}
	// A rule is never both passed and denied: the deny wins anyway.
	if merged, ok := perms["deny"].([]any); ok {
		allow = slices.DeleteFunc(allow, func(a any) bool { return slices.Contains(merged, a) })
	}
	allow = slices.DeleteFunc(allow, func(a any) bool { return slices.Contains(deny, a) })
	if len(allow) > 0 {
		perms["allow"] = allow
	}
	mergeSettings(perms, map[string]any{"deny": deny})
	out, merr := json.Marshal(doc)
	if merr != nil {
		return "", st.Pending, merr
	}
	if err == nil && st.OriginChanged {
		err = errOriginChanged
	}
	// What claude may still take from the files though nobody gave it.
	pending = st.Pending
	left := func(source string, rules []string) {
		for _, rule := range rules {
			if !slices.ContainsFunc(pending, func(p grants.Pending) bool { return p.Rule == rule }) {
				pending = append(pending, grants.Pending{Item: grants.Item{ID: grants.RuleID(rule), Kind: grants.KindRule, Rule: rule},
					Source: source, Unblockable: true})
			}
		}
	}
	left(takenBack, st.Undenied)
	if workdir != root {
		left("worktree", st.UndeniedIn(workdir))
	}
	return string(out), pending, err
}

// literalPath is path as a file rule's pattern. claude's rules follow
// gitignore's, and name no escape, so each character that is a pattern there is
// written as the one that matches any single character: a little more than the
// path is denied, never less.
func literalPath(path string) string {
	return strings.NewReplacer("[", "?", "*", "?", "\\", "?").Replace(path)
}

// unpassedOwn are orch's rules the settings neither pass nor deny.
func unpassedOwn(settings string) []string {
	var doc struct {
		Permissions struct{ Allow, Deny []string } `json:"permissions"`
	}
	if json.Unmarshal([]byte(settings), &doc) != nil {
		return nil
	}
	var out []string
	for _, rule := range grants.OwnRules {
		if !slices.Contains(doc.Permissions.Allow, rule) && !slices.Contains(doc.Permissions.Deny, rule) {
			out = append(out, rule)
		}
	}
	return out
}

// inProject reports whether the directory item's value, a resolved path, is
// the project's folder or lies in it.
func inProject(root, value string) bool {
	var dir string
	if json.Unmarshal([]byte(value), &dir) != nil {
		return false
	}
	// By the folders themselves, not their spelling: a name under dir is
	// inside the project when dir is, or cannot be told.
	return approvals.Outside(filepath.Join(dir, "_"), root) != nil
}

// claudeHasIt reports whether claude reads the setting by itself where the
// agent works: every file of the project's folder that has it is there too.
// Directories are the exception, honoured only from `--settings` in a folder
// nobody trusted.
func claudeHasIt(it grants.Item, workdir string) bool {
	if it.Key == "permissions.additionalDirectories" {
		return false
	}
	return !slices.ContainsFunc(it.Files, func(name string) bool {
		return !fileExists(filepath.Join(workdir, ".claude", name))
	})
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// mergeSettings layers src over dst the way claude layers settings files:
// objects merge key by key, lists (permission rules) accumulate, and any
// other value from the later file wins.
func mergeSettings(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range src {
		switch sv := v.(type) {
		case map[string]any:
			dv, _ := dst[k].(map[string]any)
			dst[k] = mergeSettings(dv, sv)
		case []any:
			dv, _ := dst[k].([]any)
			// Start from a non-nil slice: append(nil, empty...) is nil, which
			// marshals to null, and claude drops a settings document whose
			// "deny": null fails its schema — allow rules and all.
			out := append([]any{}, dv...)
			for _, x := range sv {
				// A rule in two files is passed once.
				if r, ok := x.(string); ok && slices.ContainsFunc(out, func(y any) bool { return y == any(r) }) {
					continue
				}
				out = append(out, x)
			}
			dst[k] = out
		default:
			dst[k] = v
		}
	}
	return dst
}

// EventClaudeUnapproved says which of the project's claude settings a run
// leaves out because nobody approved them.
const EventClaudeUnapproved = "claude_unapproved"

// claudeSettings is a claude dispatch's settings, saying once in a run what it
// leaves out: in the run's output and as one event.
func (s *Scheduler) claudeSettings(ctx context.Context, taskID, workdir string, backend model.Backend) string {
	if backend != model.BackendClaude {
		return ""
	}
	out, pending, err := dispatchSettings(s.Opts.Cwd, workdir)
	if s.saidRules == nil {
		s.saidRules = map[string]bool{}
	}
	if err != nil && !s.saidRules[""] {
		s.saidRules[""] = true
		s.logger().Warn("claude agents are denied the project's own allow rules: nothing of it is approved", "err", err)
	}
	if own := unpassedOwn(out); len(own) > 0 && !s.saidRules["own"] {
		s.saidRules["own"] = true
		s.logger().Warn("claude agents are not given rules to report their task: what they run is not orch's own, or was not approved",
			"rules", strings.Join(own, ", "))
	}
	var fresh []string
	for _, p := range pending {
		if s.saidRules[p.ID] {
			continue
		}
		s.saidRules[p.ID] = true
		fresh = append(fresh, p.ID)
		msg := "claude agents do not get something of the project's settings that nobody approved"
		switch {
		case p.Source == takenBack:
			msg = "claude may still have what you took back: orch cannot deny it"
		case p.Unblockable:
			msg = "claude applies this of the project's settings by itself: orch cannot deny it"
		case !p.Approvable:
			msg = "something of the project's settings is not one orch can approve"
		}
		s.logger().Warn(msg, "item", approvals.Printable(cmp.Or(p.Rule, p.Key+" "+p.Value)))
	}
	if len(fresh) == 0 {
		return out
	}
	s.logger().Warn("approve or remove what nobody approved with `orch claude-permissions`, or in the app", "count", len(fresh))
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventClaudeUnapproved, taskID, string(backend),
		map[string]any{"count": len(fresh), "ids": fresh}); err != nil {
		s.logger().Error("recording what nobody approved failed", "err", err)
	}
	return out
}
