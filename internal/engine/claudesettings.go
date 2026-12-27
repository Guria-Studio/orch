package engine

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/grants"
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
// loads itself; passing it again would run its hooks twice. Its allow rules
// pass only when the project's own copy of a settings file has them too
// (onlyProjectRules). Empty when there are no settings.
func projectClaudeSettings(root, workdir string) string {
	if root == "" {
		return ""
	}
	var merged map[string]any
	for _, name := range claudeSettingsFiles {
		path, permsOnly := filepath.Join(root, ".claude", name), false
		if own := filepath.Join(workdir, ".claude", name); fileExists(own) {
			path, permsOnly = own, true
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- the project's own settings file
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue // claude would refuse it too; not orch's to fix
		}
		if permsOnly {
			perms, ok := doc["permissions"]
			if !ok {
				continue
			}
			if p, ok := perms.(map[string]any); ok && workdir != root {
				onlyProjectRules(p, root)
			}
			doc = map[string]any{"permissions": perms}
		}
		merged = mergeSettings(merged, doc)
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

// dispatchClaudeSettings is projectClaudeSettings plus what orch itself puts
// in every claude dispatch: the rules a person granted (internal/grants), so
// one reaches the next attempt with no commit, and a deny on the ways of
// granting, which are a person's only.
func dispatchClaudeSettings(root, workdir string) string {
	if root == "" {
		return ""
	}
	doc := map[string]any{}
	if base := projectClaudeSettings(root, workdir); base != "" {
		if json.Unmarshal([]byte(base), &doc) != nil {
			return base
		}
	}
	deny := []any{"Bash(orch claude-permissions:*)", "Bash(orch agy-permissions:*)"}
	if abs, err := filepath.Abs(root); err == nil {
		for _, rel := range []string{".claude/settings.json", ".claude/settings.local.json", grants.Rel} {
			// `//path` is claude's spelling of an absolute path.
			deny = append(deny, "Edit(/"+filepath.Join(abs, filepath.FromSlash(rel))+")")
		}
	}
	allow := []any{}
	for _, rule := range grants.Read(root) {
		allow = append(allow, rule)
	}
	perms := map[string]any{"deny": deny}
	if len(allow) > 0 {
		perms["allow"] = allow
	}
	out, err := json.Marshal(mergeSettings(doc, map[string]any{"permissions": perms}))
	if err != nil {
		return ""
	}
	return string(out)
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
			dst[k] = append(append([]any{}, dv...), sv...)
		default:
			dst[k] = v
		}
	}
	return dst
}
