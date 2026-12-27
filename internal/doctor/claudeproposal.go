package doctor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
)

// The claude permissions a project is missing, in groups a person can say yes
// or no to, and what a task's refused calls would need. The CLI, the
// dashboard and through it the desktop app all read the classes from here.

// Risk says how orch proposes a rule.
type Risk string

const (
	// RiskRecommended comes checked.
	RiskRecommended Risk = "recommended"
	// RiskDecide is the person's call; unchecked.
	RiskDecide Risk = "decide"
	// RiskRisky can delete or reach outside; unchecked, with a warning.
	RiskRisky Risk = "risky"
)

// PermissionRule is one claude allow rule, in plain words.
type PermissionRule struct {
	Rule string `json:"rule"`
	// Action completes "allow agents to ...".
	Action string `json:"action"`
	// Asked is how many refused calls needed it; Examples are the first few.
	Asked    int      `json:"asked"`
	Examples []string `json:"examples,omitempty"`
	// BlockedBy is the deny or ask rule that refuses it even once allowed.
	BlockedBy string `json:"blocked_by,omitempty"`
	// Granted says the next attempt already has it.
	Granted bool   `json:"granted"`
	Group   string `json:"group"`
	Risk    Risk   `json:"risk"`
}

// PermissionGroup is the rules of one kind, with their texts.
type PermissionGroup struct {
	ID      string           `json:"id"`
	Title   string           `json:"title"`
	Detail  string           `json:"detail"`
	Warning string           `json:"warning,omitempty"`
	Risk    Risk             `json:"risk"`
	Checked bool             `json:"checked"`
	Rules   []PermissionRule `json:"rules"`
}

// permissionGroups are the groups, in the order they are shown.
var permissionGroups = []PermissionGroup{
	{ID: "read", Risk: RiskRecommended, Title: "Read and search files",
		Detail: "List, open and search files. These programs can also read files outside the project that your user can read."},
	{ID: "project", Risk: RiskRecommended, Title: "Use this project's tools",
		Detail: "Run what the project's checks run, search with rg and file, save work with git on this machine (not push), and report the task to orch. " +
			"These run programs as you: the project's own scripts, what git is configured to start, and programs a search can start. " +
			"An agent allowed them can change any file you can."},
	{ID: "web", Risk: RiskDecide, Title: "Read web pages",
		Detail: "Search the web and open pages. What a page says reaches the agent, and an address can carry data out."},
	{ID: "other", Risk: RiskDecide, Title: "Other programs and tools",
		Detail: "Programs orch does not know, or that can change files or run other programs."},
	{ID: "delete", Risk: RiskRisky, Title: "Delete files",
		Detail:  "Remove files and folders.",
		Warning: "An agent could delete any file your user can, outside the project too."},
	{ID: "outside", Risk: RiskRisky, Title: "Reach outside the project",
		Detail:  "Send data over the network, push, run containers, change the system or other processes, write anywhere.",
		Warning: "These can change things orch cannot undo, on this machine and elsewhere."},
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var (
	readPrograms   = words("cat ls head tail grep wc diff stat du which pwd basename dirname realpath readlink cmp cut tr jq echo column comm nl")
	deletePrograms = words("rm rmdir shred unlink truncate")
	outside        = words("curl wget ssh scp sftp rsync nc ncat telnet ftp docker podman kubectl helm gh glab aws gcloud az terraform mysql psql " +
		"kill pkill killall chmod chown chgrp dd mkfs launchctl systemctl brew apt apt-get osascript open security crontab defaults")
	// searchPrograms read, and can also start another program or write a
	// file, so they are no part of the group that only reads.
	searchPrograms = words("rg file")
	// projectGit are the git subcommands that stay on this machine and
	// discard nothing.
	projectGit = []string{"status", "diff", "log", "show", "add", "commit", "ls-files", "rev-parse", "blame", "merge-base"}
	// readBaseline is offered before anything was ever refused.
	readBaseline = []string{"cat", "ls", "head", "tail", "grep", "rg", "wc", "diff"}
)

// groupOf is the group a rule belongs to; tools are the programs the
// project's checks run.
func groupOf(rule string, tools map[string]bool) string {
	switch rule {
	case "WebFetch", "WebSearch":
		return "web"
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return "outside"
	}
	if slices.Contains(OrchToolRules, rule) || strings.HasPrefix(rule, "mcp__orch__") {
		return "project"
	}
	prefix, ok := rulePrefix(rule)
	if !ok {
		return "other"
	}
	program, sub, _ := strings.Cut(prefix, " ")
	switch base := path.Base(program); {
	case base == "git":
		switch {
		case sub == "" || sub == "push":
			return "outside"
		case slices.Contains(projectGit, sub):
			return "project"
		}
		return "other"
	case deletePrograms[base]:
		return "delete"
	case outside[base]:
		return "outside"
	case readPrograms[base] && program == base:
		return "read"
	case tools[program], searchPrograms[base] && program == base:
		return "project"
	}
	return "other"
}

// rulePrefix is the command prefix a `Bash(<prefix>:*)` rule allows.
func rulePrefix(rule string) (string, bool) {
	inner, ok := strings.CutPrefix(rule, "Bash(")
	if !ok {
		return "", false
	}
	inner = strings.TrimSuffix(inner, ")")
	if p, ok := strings.CutSuffix(inner, ":*"); ok {
		return p, true
	}
	p, _ := strings.CutSuffix(inner, " *")
	return p, true
}

// actionOf is the rule in plain words.
func actionOf(rule string) string {
	switch rule {
	case "WebFetch":
		return "read web pages"
	case "WebSearch":
		return "search the web"
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return "change files outside the task's folder"
	case "mcp__orch":
		return "report on its task to orch"
	case "Bash(scripts/task-finish.sh:*)":
		return "report a task done"
	case "Bash(scripts/task-block.sh:*)":
		return "report a task blocked"
	}
	if p, ok := rulePrefix(rule); ok {
		switch {
		case p == "git":
			return "use any git command, including push"
		case p == "git push":
			return "push to a remote with git"
		case deletePrograms[path.Base(p)]:
			return "delete files with " + p
		}
		return "use " + p
	}
	if rest, ok := strings.CutPrefix(rule, "mcp__"); ok {
		server, tool, found := strings.Cut(rest, "__")
		if !found {
			return "use the tools of " + server
		}
		return "use the " + tool + " tool of " + server
	}
	return "use the " + rule + " tool"
}

// claudeRules are the allow, ask and deny rules claude weighs for the
// project's next attempt: allow are the project's rules the person approved
// (internal/grants) and the user's own; ask and deny come from every file.
func claudeRules(root string) (allow, ask, deny []string) {
	for _, file := range []string{"settings.json", "settings.local.json"} {
		if working, ok := readClaudePermissions(filepath.Join(root, ".claude", file)); ok {
			ask = append(ask, working.Ask...)
			deny = append(deny, working.Deny...)
		}
		if raw, tracked := committedFile(root, ".claude/"+file); tracked {
			var doc struct {
				Permissions struct{ Allow, Ask, Deny []string }
			}
			if json.Unmarshal(raw, &doc) == nil {
				ask = append(ask, doc.Permissions.Ask...)
				deny = append(deny, doc.Permissions.Deny...)
			}
		}
	}
	// A record that cannot be trusted approves nothing.
	st, _ := claudeState(root)
	allow = append(allow, st.Approved...)
	if f, ok := readClaudePermissions(userClaudeSettings()); ok {
		allow, ask, deny = append(allow, f.Allow...), append(ask, f.Ask...), append(deny, f.Deny...)
	}
	return allow, ask, deny
}

func claudeState(root string) (grants.State, error) {
	path, err := grants.Path()
	if err != nil {
		return grants.State{}, err
	}
	return grants.Check(path, root)
}

// UnapprovedRule is an allow rule that no dispatch gets until the person
// approves it.
type UnapprovedRule struct {
	Rule   string `json:"rule"`
	Action string `json:"action"`
	Risk   Risk   `json:"risk"`
	Group  string `json:"group"`
	// Source is "project" (its settings have it) or "record" (an entry of the
	// person's record that is not accepted).
	Source string `json:"source"`
	// Approvable is false for a rule that names no particular program.
	Approvable bool `json:"approvable"`
}

// Unapproved are the project's allow rules that wait for the person.
func Unapproved(root string, cfg config.Config) []UnapprovedRule {
	st, err := claudeState(root)
	if err != nil {
		return nil // ClaudeSettingsProblem says why
	}
	_, tools := projectTools(root, cfg)
	var out []UnapprovedRule
	for _, p := range st.Pending {
		info := ruleInfo(p.Rule, tools)
		u := UnapprovedRule{Rule: p.Rule, Action: info.Action, Risk: info.Risk, Group: info.Group, Source: p.Source, Approvable: p.Approvable}
		if !p.Approvable {
			// What names no program can do anything.
			u.Group, u.Risk = "outside", RiskRisky
		}
		out = append(out, u)
	}
	return out
}

// committedFile is rel as root's HEAD has it; false when git has none.
func committedFile(root, rel string) ([]byte, bool) {
	raw, err := exec.Command("git", "-C", root, "show", "HEAD:./"+rel).Output() // #nosec G204 -- fixed git argv; rel is one of claude's settings files
	return raw, err == nil
}

// ClaudeSettingsTracked reports whether git tracks the project's
// .claude/settings.json.
func ClaudeSettingsTracked(root string) bool {
	return exec.Command("git", "-C", root, "ls-files", "--error-unmatch", "--", ".claude/settings.json").Run() == nil // #nosec G204 -- fixed git argv
}

// ruleAllowed reports whether allow already covers rule.
func ruleAllowed(allow []string, rule string) bool {
	if slices.Contains(allow, rule) {
		return true
	}
	if p, ok := rulePrefix(rule); ok {
		return allowed(allow, p)
	}
	server, _, isTool := strings.Cut(strings.TrimPrefix(rule, "mcp__"), "__")
	if strings.HasPrefix(rule, "mcp__") {
		return slices.Contains(allow, "mcp__"+server+"__*") || (isTool && slices.Contains(allow, "mcp__"+server))
	}
	return false
}

// blockedBy is the deny or ask rule that refuses rule's calls even once it is
// allowed, or "". examples are the refused command lines it was asked by.
func blockedBy(ask, deny []string, rule string, examples []string) string {
	for _, set := range []struct {
		name  string
		rules []string
	}{{"deny", deny}, {"ask", ask}} {
		prefix, isBash := rulePrefix(rule)
		if !isBash {
			for _, r := range set.rules {
				if r == rule || (strings.HasPrefix(rule, "mcp__") && strings.HasPrefix(rule, strings.TrimSuffix(r, "__*")+"__")) {
					return set.name + " " + r
				}
			}
			continue
		}
		lines := []string{prefix}
		for _, e := range examples {
			for _, w := range deniedCommands(strings.TrimSuffix(strings.TrimPrefix(e, "Bash("), ")")) {
				if ruleFor(w) == rule {
					lines = append(lines, strings.Join(w, " "))
				}
			}
		}
		for _, line := range lines {
			if r, ok := refusingRule(set.rules, line); ok {
				return set.name + " " + r
			}
		}
	}
	return ""
}

const maxExamples = 3

// asked is, per rule, how many of the denied calls need it, and a few of
// them; order is the rules as first seen; rest the calls no rule unblocks.
func asked(denied []string) (order []string, count map[string]int, examples map[string][]string, rest []string) {
	count, examples = map[string]int{}, map[string][]string{}
	for _, call := range denied {
		rules := callRules(call)
		if len(rules) == 0 && !slices.Contains(rest, call) {
			rest = append(rest, call)
		}
		for _, r := range rules {
			if count[r] == 0 {
				order = append(order, r)
			}
			count[r]++
			if len(examples[r]) < maxExamples && !slices.Contains(examples[r], call) {
				examples[r] = append(examples[r], call)
			}
		}
	}
	return order, count, examples, rest
}

// projectTools are the rules the project's checks need, and their programs.
func projectTools(root string, cfg config.Config) (rules []string, programs map[string]bool) {
	programs = map[string]bool{}
	for _, c := range toolchainCommands(root, cfg) {
		if c.Line == "" {
			continue
		}
		words := strings.Fields(c.Line)
		programs[words[0]] = true
		if r := ruleFor(words); !IsBlanketRule(r) && !slices.Contains(rules, r) {
			rules = append(rules, r)
		}
	}
	return rules, programs
}

func ruleInfo(rule string, tools map[string]bool) PermissionRule {
	id := groupOf(rule, tools)
	i := slices.IndexFunc(permissionGroups, func(g PermissionGroup) bool { return g.ID == id })
	return PermissionRule{Rule: rule, Action: actionOf(rule), Group: id, Risk: permissionGroups[i].Risk}
}

// Proposal is the permissions the project is missing, grouped; denied are the
// calls past attempts were refused. Nothing missing is no groups.
func Proposal(root string, cfg config.Config, denied []string) []PermissionGroup {
	toolRules, tools := projectTools(root, cfg)
	order, count, examples, _ := asked(denied)

	var want []string
	for _, p := range readBaseline {
		want = append(want, "Bash("+p+":*)")
	}
	want = append(want, OrchToolRules...)
	want = append(want, toolRules...)
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		for _, sub := range projectGit {
			want = append(want, "Bash(git "+sub+":*)")
		}
	}
	want = append(want, "WebFetch", "WebSearch", "Bash(rm:*)")
	want = append(want, order...)

	allow, ask, deny := claudeRules(root)
	byGroup := map[string][]PermissionRule{}
	seen := map[string]bool{}
	for _, rule := range want {
		if seen[rule] || ruleAllowed(allow, rule) {
			continue
		}
		seen[rule] = true
		r := ruleInfo(rule, tools)
		r.Asked, r.Examples = count[rule], examples[rule]
		r.BlockedBy = blockedBy(ask, deny, rule, r.Examples)
		byGroup[r.Group] = append(byGroup[r.Group], r)
	}
	var out []PermissionGroup
	for _, g := range permissionGroups {
		if g.Rules = byGroup[g.ID]; len(g.Rules) > 0 {
			g.Checked = g.Risk == RiskRecommended
			out = append(out, g)
		}
	}
	return out
}

// DeniedPermissions are the rules a set of refused calls asked for, the
// granted ones marked, and the calls no rule unblocks.
func DeniedPermissions(root string, cfg config.Config, denied []string) (rules []PermissionRule, unfixable []string) {
	_, tools := projectTools(root, cfg)
	order, count, examples, rest := asked(denied)
	allow, ask, deny := claudeRules(root)
	for _, rule := range order {
		r := ruleInfo(rule, tools)
		r.Asked, r.Examples = count[rule], examples[rule]
		r.Granted = ruleAllowed(allow, rule)
		r.BlockedBy = blockedBy(ask, deny, rule, r.Examples)
		rules = append(rules, r)
	}
	return rules, rest
}

// NotGranted are the rules the project's next attempt would not have.
func NotGranted(root string, rules []string) []string {
	allow, _, _ := claudeRules(root)
	var out []string
	for _, r := range rules {
		if !ruleAllowed(allow, r) {
			out = append(out, r)
		}
	}
	return out
}

// ClaudeSettingsProblem is why orch will not grant in the project: a code and
// the reason, or two empty strings.
func ClaudeSettingsProblem(root string) (code, reason string) {
	if code, reason = ClaudeFileProblem(root); code != "" {
		return code, reason
	}
	if _, err := claudeState(root); err != nil {
		return "claude.grants_invalid", err.Error()
	}
	return "", ""
}

// ClaudeFileProblem is the part of it that is the project's settings file.
func ClaudeFileProblem(root string) (code, reason string) {
	const rel = ".claude/settings.json"
	dir := filepath.Join(root, ".claude")
	file := filepath.Join(dir, "settings.json")
	if info, err := os.Lstat(dir); err == nil && info.Mode()&fs.ModeSymlink != 0 && !within(root, dir) {
		return "claude.settings_link", ".claude is a link to a folder outside the project"
	}
	info, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "claude.settings_invalid", err.Error()
	case info.Mode()&fs.ModeSymlink != 0 && !within(root, file):
		return "claude.settings_link", rel + " is a link to a file outside the project"
	default:
		raw, err := os.ReadFile(file) // #nosec G304 -- the project's own settings file
		if err != nil {
			return "claude.settings_invalid", err.Error()
		}
		if st, err := os.Stat(file); err == nil && st.Mode().Perm()&0o200 == 0 {
			return "claude.settings_readonly", rel + " is read-only"
		}
		var doc struct {
			Permissions struct{ Allow, Ask, Deny []string }
		}
		if len(strings.TrimSpace(string(raw))) > 0 && json.Unmarshal(raw, &doc) != nil {
			return "claude.settings_invalid", rel + " is not a settings object orch can read"
		}
	}
	return "", ""
}

// within reports whether p resolves to somewhere under root.
func within(root, p string) bool {
	r, err1 := filepath.EvalSymlinks(root)
	t, err2 := filepath.EvalSymlinks(p)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(r, t)
	return err == nil && filepath.IsLocal(rel)
}
