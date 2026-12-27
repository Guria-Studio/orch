package engine

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
)

// claudeSettingsFiles are the project-level settings claude loads from its
// working directory, lowest precedence first.
var claudeSettingsFiles = []string{"settings.json", "settings.local.json"}

// projectClaudeSettings returns the project's claude settings for
// `--settings`, merged into one JSON document.
//
// A repo that gitignores .claude/ (settings.local.json is ignored by default)
// checks out worktrees without them, so an agent there ran with no
// allow-list: under acceptEdits every Bash, web and MCP call was refused and
// the run still succeeded (#231). Such a file is passed whole.
//
// A file the dispatch directory has is passed for its `permissions` only
// (#361). Claude ignores a project file's allow rules in a directory nobody
// accepted its trust dialog in, and every worktree is a new directory beside
// the project — so the rules the operator wrote counted nowhere an agent
// worked. `--settings` is honoured untrusted. The rest of that file claude
// loads itself; passing it again would run its hooks twice.
//
// A worktree's own copy is as much the task's as the rest of its tree, so only
// its deny and ask rules and the project's own allow rules (onlyProjectRules)
// are passed from it; every other permission key comes from the project's
// folder. Empty when there are no settings.
func projectClaudeSettings(root, workdir string) string {
	if root == "" {
		return ""
	}
	var merged map[string]any
	add := func(doc map[string]any) { merged = mergeSettings(merged, doc) }
	for _, name := range claudeSettingsFiles {
		rootFile, own := filepath.Join(root, ".claude", name), filepath.Join(workdir, ".claude", name)
		doc, ok := readSettings(rootFile)
		if !fileExists(own) {
			if ok {
				add(doc)
			}
			continue
		}
		if perms, has := doc["permissions"]; has {
			add(map[string]any{"permissions": perms})
		}
		if workdir == root {
			continue
		}
		copied, _ := readSettings(own)
		p, _ := copied["permissions"].(map[string]any)
		known := map[string]any{}
		for _, k := range []string{"allow", "ask", "deny"} {
			if v, ok := p[k].([]any); ok {
				known[k] = v
			}
		}
		if len(known) > 0 {
			onlyProjectRules(known, root)
			add(map[string]any{"permissions": known})
		}
	}
	if merged == nil {
		return ""
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return ""
	}
	return string(out)
}

// readSettings is a settings file as claude reads it; false when there is none
// or claude would refuse it too.
func readSettings(path string) (map[string]any, bool) {
	raw, err := os.ReadFile(path) // #nosec G304 -- the project's own settings file
	if err != nil {
		return nil, false
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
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

func dispatchClaudeSettings(root, workdir string) string {
	out, _, _ := dispatchSettings(root, workdir)
	return out
}

// dispatchSettings is projectClaudeSettings with only the allow rules the
// person approved (internal/grants), and orch's own denials: on the ways of
// granting, which are a person's only, and readingDenials. pending are the
// rules left out; err says why none could be approved.
func dispatchSettings(root, workdir string) (settings string, pending []grants.Pending, err error) {
	if root == "" {
		return "", nil, nil
	}
	doc := map[string]any{}
	if base := projectClaudeSettings(root, workdir); base != "" {
		if err := json.Unmarshal([]byte(base), &doc); err != nil {
			return "", nil, err
		}
	}
	record, err := grants.Path()
	var state grants.State
	if err == nil {
		// The first dispatch of a folder records what it allows now.
		err = grants.Adopt(record, root, time.Now())
	}
	if err == nil {
		state, err = grants.Check(record, root)
	}
	perms, _ := doc["permissions"].(map[string]any)
	if perms == nil {
		perms = map[string]any{}
		doc["permissions"] = perms
	}
	if list, ok := perms["allow"].([]any); ok {
		kept := []any{}
		for _, r := range list {
			if s, ok := r.(string); ok && slices.Contains(state.Approved, s) {
				kept = append(kept, s)
			}
		}
		perms["allow"] = kept
	}
	deny := []any{"Bash(orch claude-permissions:*)", "Bash(orch agy-permissions:*)"}
	for _, r := range readingDenials {
		deny = append(deny, r)
	}
	var personal []string
	if abs, aerr := filepath.Abs(root); aerr == nil {
		personal = append(personal, filepath.Join(abs, ".claude", "settings.json"), filepath.Join(abs, ".claude", "settings.local.json"))
	}
	if record != "" {
		personal = append(personal, record)
	}
	for _, p := range personal {
		// `//path` is claude's spelling of an absolute path.
		deny = append(deny, "Edit(/"+p+")")
	}
	out, merr := json.Marshal(mergeSettings(doc, map[string]any{"permissions": map[string]any{"deny": deny}}))
	if merr != nil {
		return "", state.Pending, merr
	}
	return string(out), state.Pending, err
}

// onlyProjectRules drops from a worktree copy's allow rules those that no
// copy of the project's own settings has, committed or in its folder: a
// worktree's file is as much the task's as the rest of its tree. Outside a
// git repository there are no worktrees, and it is left as it is.
func onlyProjectRules(perms map[string]any, root string) {
	list, ok := perms["allow"].([]any)
	if !ok || exec.Command("git", "-C", root, "rev-parse", "--git-dir").Run() != nil { // #nosec G204 -- fixed git argv
		return
	}
	known := map[any]bool{}
	for _, name := range claudeSettingsFiles {
		working, _ := os.ReadFile(filepath.Join(root, ".claude", name))                          // #nosec G304 -- the project's own settings file
		committed, _ := exec.Command("git", "-C", root, "show", "HEAD:./.claude/"+name).Output() // #nosec G204 -- fixed git argv and file names
		for _, raw := range [][]byte{working, committed} {
			var doc struct {
				Permissions struct{ Allow []any }
			}
			if json.Unmarshal(raw, &doc) != nil {
				continue
			}
			for _, r := range doc.Permissions.Allow {
				if s, ok := r.(string); ok {
					known[s] = true
				}
			}
		}
	}
	kept := []any{}
	for _, r := range list {
		if s, ok := r.(string); ok && known[s] {
			kept = append(kept, s)
		}
	}
	perms["allow"] = kept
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

// claudeSettings is the dispatch's settings, saying once, for a claude task,
// each allow rule it leaves out.
func (s *Scheduler) claudeSettings(workdir string, backend model.Backend) string {
	if backend != model.BackendClaude {
		return projectClaudeSettings(s.Opts.Cwd, workdir)
	}
	out, pending, err := dispatchSettings(s.Opts.Cwd, workdir)
	say := func(key, msg string, args ...any) {
		if s.saidRules[key] {
			return
		}
		if s.saidRules == nil {
			s.saidRules = map[string]bool{}
		}
		s.saidRules[key] = true
		s.logger().Warn(msg, args...)
	}
	if err != nil {
		say("", "claude agents get none of the project's allow rules: the record of approved rules cannot be used", "err", err)
	}
	for _, p := range pending {
		say(p.Rule, "a claude allow rule nobody approved is not passed to agents; `orch claude-permissions` approves or removes it", "rule", p.Rule)
	}
	return out
}
