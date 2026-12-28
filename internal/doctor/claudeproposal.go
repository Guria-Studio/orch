package doctor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/guard"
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
	// ID is what a decision on the rule sends (grants.RuleID).
	ID   string `json:"id"`
	Rule string `json:"rule"`
	// Action completes "allow agents to ...".
	Action string `json:"action"`
	// Note says why orch proposes it, or what it adds to another rule.
	Note string `json:"note,omitempty"`
	// Asked is how many refused calls needed it; Examples are the first few.
	Asked    int      `json:"asked"`
	Examples []string `json:"examples,omitempty"`
	// BlockedBy is the deny or ask rule that refuses it even once allowed.
	BlockedBy string `json:"blocked_by,omitempty"`
	// At is when the person refused or took the rule back.
	At string `json:"at,omitempty"`
	// Granted says the next attempt already has it.
	Granted bool   `json:"granted"`
	Group   string `json:"group"`
	Risk    Risk   `json:"risk"`
	// Secrets says whether a refused command behind the rule reaches a file
	// which may hold secrets or settings: SecretsNamed, SecretsUnknown or "".
	// Always sent, so that a window can tell an orch that judged it from one
	// that did not.
	Secrets string `json:"secrets"`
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
		Detail: "Run the commands orch already runs to check each task, exactly as written, save work with git on this machine (not push), and report the task to orch. " +
			"These run programs as you: the project's own scripts and what git is configured to start. " +
			"They run whatever the project's files say, files the agent can edit: an agent allowed them can change any file you can."},
	{ID: "checks", Risk: RiskDecide, Title: "Run the project's checks in other forms",
		Detail:  "Run the commands the project's checks run, in forms orch does not run by itself. They run whatever the project's files say, files the agent can edit.",
		Warning: "Options and arguments can change what such a command runs."},
	{ID: "web", Risk: RiskDecide, Title: "Read web pages",
		Detail:  "Search the web and open pages. What a page says reaches the agent, and an address can carry data out.",
		Warning: "An agent could send what it reads to any address."},
	{ID: "edit", Risk: RiskDecide, Title: "Edit files in this project",
		Detail: "Create and change files in the folders named."},
	{ID: "file", Risk: RiskDecide, Title: "Read one file",
		Detail: "Open the file named."},
	{ID: "unread", Risk: RiskDecide, Title: "Commands whose files cannot be told",
		Detail: "A refused command behind these may read files it does not name, files which may hold secrets among them."},
	{ID: "contents", Risk: RiskDecide, Title: "Read what files hold",
		Detail: "Allowing one lets the agents read what files hold: the programs, files outside this project too; git, past versions too."},
	{ID: "revoked", Risk: RiskDecide, Title: "Permissions you took back",
		Detail: "You refused or revoked these. Allowing one again is your choice."},
	{ID: "secret", Risk: RiskRisky, Title: "Files that may hold secrets or settings",
		Detail:  "Rules that reach a file which may hold secrets or settings.",
		Warning: "What an agent reads is sent to its model, and settings can change what runs."},
	{ID: "other", Risk: RiskRisky, Title: "Other programs and tools",
		Detail:  "Programs and tools orch does not vouch for: they can run other programs or change files.",
		Warning: "An agent allowed one of these may be able to do anything your user can."},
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
	// readPrograms name, count or echo; contentPrograms read what files hold,
	// any file the rule's arguments reach, so a rule for one is not recommended.
	readPrograms    = words("ls wc tr stat du which pwd basename dirname realpath readlink echo")
	contentPrograms = words("cat head tail grep diff cmp cut jq column comm nl")
	deletePrograms  = words("rm rmdir shred unlink truncate")
	outside         = words("curl wget ssh scp sftp rsync nc ncat telnet ftp docker podman kubectl helm gh glab aws gcloud az terraform mysql psql " +
		"kill pkill killall chmod chown chgrp dd mkfs launchctl systemctl brew apt apt-get osascript open security crontab defaults")
	// projectGit are the git subcommands that stay on this machine and
	// discard nothing.
	projectGit = []string{"status", "diff", "log", "show", "add", "commit", "ls-files", "rev-parse", "blame", "merge-base"}
	// contentGit are those of them that show what files hold.
	contentGit = []string{"diff", "log", "show", "blame"}
	// readBaseline is offered before anything was ever refused. No program that
	// reads what files hold: the person would be asked for what claude runs by
	// itself inside the project.
	readBaseline = []string{"ls", "rg", "wc"}
)

// Why a rule for a program that reads what files hold does not come ticked.
const (
	NoteReadsOutside  = "it also lets the agents read files outside this project"
	NoteShowsContents = "it shows what files hold, past versions included"
)

// claudeStrips are the wrappers claude itself removes before it matches a
// rule, so a rule with one of them is judged by what it wraps.
var claudeStrips = words("timeout time nice nohup stdbuf command builtin noglob")

var fileTools = words("Read Grep Glob Edit Write MultiEdit NotebookEdit")

// groupOf is the group a rule belongs to and what it risks. Only what is
// known to do no more than it says is put in a group below risky; a program
// or tool orch does not know is risky.
func groupOf(rule string) (group string, risk Risk) {
	if !canonical(rule) {
		return "other", RiskRisky
	}
	switch rule {
	case "WebFetch", "WebSearch":
		return "web", RiskDecide
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return "outside", RiskRisky
	case "mcp__orch":
		return "project", RiskRecommended
	}
	if tool, isOrch := strings.CutPrefix(rule, "mcp__orch__"); slices.Contains(OrchToolRules, rule) || isOrch && slices.Contains(grants.OrchTools, tool) {
		return "project", RiskRecommended
	}
	prefix, ok := rulePrefix(rule)
	if !ok {
		tool, spec, has := strings.Cut(rule, "(")
		spec = strings.TrimSuffix(spec, ")")
		// The path when the rule names one outright, whatever its tool.
		_, file, one := oneFileRule("Read(" + spec + ")")
		switch {
		case !fileTools[tool] || !has:
			return "other", RiskRisky
		case widePath(spec):
			return "outside", RiskRisky
		case one && (guard.SecretFile(file) || dotted(file)):
			return "secret", RiskRisky
		case one && tool == "Read":
			// It may be the file claude has just refused: never ticked.
			return "file", RiskDecide
		case tool == "Read" || tool == "Grep" || tool == "Glob":
			return "read", RiskRecommended
		case narrowPath(spec):
			return "edit", RiskDecide
		}
		return "other", RiskRisky
	}
	// More than one command, or what the shell expands, is not judged by its
	// first word.
	plain := !strings.ContainsAny(prefix, "&|;<>$`()\n\\*")
	all := strings.Fields(prefix)
	cmd := grants.Inner(all)
	if len(cmd) == 0 {
		return "outside", RiskRisky
	}
	wrapped := !plain || slices.ContainsFunc(all[:len(all)-len(cmd)], func(w string) bool {
		return grants.Runners[grants.Program(w)] && !claudeStrips[w] || strings.Contains(w, "=")
	})
	switch base := grants.Program(cmd[0]); {
	case deletePrograms[base]:
		return "delete", RiskRisky
	case outside[base]:
		return "outside", RiskRisky
	case base == "git":
		sub := ""
		if len(cmd) > 1 {
			sub = cmd[1]
		}
		switch {
		case sub == "" || sub == "push":
			return "outside", RiskRisky
		case cmd[0] == "git" && !wrapped && slices.Contains(contentGit, sub):
			return "contents", RiskDecide
		case cmd[0] == "git" && !wrapped && slices.Contains(projectGit, sub):
			return "project", RiskRecommended
		}
	case contentPrograms[cmd[0]] && !wrapped:
		return "contents", RiskDecide
	case readPrograms[cmd[0]] && !wrapped:
		return "read", RiskRecommended
	}
	return "other", RiskRisky
}

// ruleForm is a rule as claude's own are written: a tool's name, and at most
// one specifier in parentheses.
var ruleForm = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(\([^\n]*\))?$`)

// canonical reports whether rule is written that way, with no space around its
// specifier and none doubled. Only such a rule is judged by what it says.
func canonical(rule string) bool {
	if !ruleForm.MatchString(rule) {
		return false
	}
	_, spec, has := strings.Cut(rule, "(")
	if !has {
		return true
	}
	spec = strings.TrimSuffix(spec, ")")
	return spec == strings.TrimSpace(spec) && !strings.Contains(spec, "  ") && !strings.Contains(spec, "\t")
}

// widePath reports whether a file rule's path reaches outside the folder it is
// read in, or takes in all of it from an anchor.
func widePath(spec string) bool {
	return spec == "" || strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "~") ||
		strings.HasPrefix(spec, "*") || slices.Contains(strings.Split(spec, "/"), "..")
}

// narrowPath reports whether an edit rule's path, one widePath lets pass, names
// a file or folder of the project's own content: its first part is spelled out,
// no part is where the settings of the agent or git live, and it is not orch's
// scripts.
func narrowPath(spec string) bool {
	first, _, _ := strings.Cut(strings.TrimPrefix(spec, "./"), "/")
	return first != "" && !strings.ContainsAny(first, "*?[{") && !dotted(spec) && !strings.EqualFold(first, "scripts")
}

// dotted reports whether a part of path starts with a dot: a settings file or
// folder, wherever it sits.
func dotted(path string) bool {
	return slices.ContainsFunc(strings.Split(strings.TrimPrefix(path, "./"), "/"), func(part string) bool {
		return strings.HasPrefix(part, ".")
	})
}

// checkRule is a rule for one command the project's checks run.
type checkRule struct {
	group        string
	risk         Risk
	action, note string
	// at is when the person took the rule back.
	at string
}

// The notes of a check's rules.
const (
	NoteOrchRuns     = "orch already runs this command to check each task"
	NoteOtherOptions = "the same check with other options, for example a single test"
	// NoteOwn is the action of a rule orch passes by itself.
	NoteOwn = "orch's own, to report tasks"
)

// checkRules are the rules for the commands the project's checks run, in
// order: each command exactly, and apart from it the same with any options.
// orch runs them by itself only when verify is on, in worktrees; only then is
// the exact one recommended. A command that deletes, reaches outside or runs
// another program is judged as any other rule.
func checkRules(root string, cfg config.Config) (order []string, rules map[string]checkRule) {
	runs := cfg.Verify.Enabled && cfg.Dispatch.WorktreeMode
	rules = map[string]checkRule{}
	add := func(rule string, r checkRule) {
		if _, ok := rules[rule]; !ok {
			order, rules[rule] = append(order, rule), r
		}
	}
	for _, c := range toolchainCommands(root, cfg) {
		exact := "Bash(" + c.Line + ")"
		if c.Line == "" || strings.ContainsAny(c.Line, "*$`()\\") || IsBlanketRule(exact) {
			continue
		}
		cmd := strings.Fields(c.Line)
		base := grants.Program(cmd[0])
		dangerous := len(grants.Inner(cmd)) != len(cmd) || deletePrograms[base] || outside[base] ||
			base == "git" && (len(cmd) < 2 || !slices.Contains(projectGit, cmd[1]))
		if dangerous {
			group, risk := groupOf(exact)
			add(exact, checkRule{group: group, risk: risk})
			continue
		}
		if runs {
			add(exact, checkRule{group: "project", risk: RiskRecommended, note: NoteOrchRuns})
		} else {
			add(exact, checkRule{group: "checks", risk: RiskDecide})
		}
		add("Bash("+c.Line+" *)", checkRule{group: "checks", risk: RiskDecide,
			action: "use " + c.Line + " with other options", note: NoteOtherOptions})
	}
	return order, rules
}

// classify is checkRules with what else the project decides about a rule: one
// of orch's own whose script or server is not orch's is risky, and one the
// person took back is theirs to decide.
func classify(root string, cfg config.Config) (order []string, rules map[string]checkRule) {
	order, rules = checkRules(root, cfg)
	own := grants.Own(root, root)
	for _, rule := range grants.OwnRules {
		if !slices.Contains(own, rule) {
			rules[rule] = checkRule{group: "other", risk: RiskRisky}
		}
	}
	st, _ := claudeState(root)
	// Taking a rule back never lowers what it risks.
	for _, rule := range st.Refused {
		own := ruleInfo(rule, rules, cfg.Guard.ProtectedPaths)
		c := checkRule{group: own.Group, risk: own.Risk, action: rules[rule].action, note: own.Note, at: st.RefusedAt[rule]}
		if c.risk != RiskRisky {
			c.group, c.risk = "revoked", RiskDecide
		}
		rules[rule] = c
	}
	return order, rules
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
	if tool, file, ok := oneFileRule(rule); ok {
		if tool == "Read" {
			return "read " + file
		}
		return "change " + file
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
			if _, a, d, ok := grants.PermissionLists(raw); ok {
				ask = append(ask, a...)
				deny = append(deny, d...)
			}
		}
	}
	// A record that cannot be trusted approves nothing.
	st, _ := claudeState(root)
	for _, a := range st.Entries {
		if a.Kind == grants.KindRule {
			allow = append(allow, a.Rule)
		}
	}
	allow = append(allow, st.Own...)
	// What the dispatch denies is refused, whatever else allows it.
	deny = append(deny, st.Deny...)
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
	return grants.Check(path, root, WorktreeMode(root))
}

// WorktreeMode is whether the project's runs work in worktrees, as its config
// says; one that does not load says no.
func WorktreeMode(root string) bool {
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return false
	}
	loaded, err := config.Load(paths.ConfigYAML, paths.Root)
	return err == nil && loaded.Config.Dispatch.WorktreeMode
}

// ClaudeItem is one thing of the project's claude settings in plain words: an
// allow rule, or a setting with its exact value. ID is what a decision names.
type ClaudeItem struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Rule  string `json:"rule,omitempty"`
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	// Action completes "allow agents to ...".
	Action string `json:"action"`
	Risk   Risk   `json:"risk"`
	Group  string `json:"group"`
	// Secrets and Note are as a PermissionRule's, and Example the command that
	// made them: set for a rule which would allow a refused command that
	// reaches such a file.
	Secrets string `json:"secrets"`
	Note    string `json:"note,omitempty"`
	Example string `json:"example,omitempty"`
}

// UnapprovedRule is an item no dispatch gets until the person approves it.
type UnapprovedRule struct {
	ClaudeItem
	// Source is "project" (its settings have it) or "record" (an entry of the
	// person's record that is not accepted).
	Source     string `json:"source"`
	Approvable bool   `json:"approvable"`
	// Reason is why it is not approvable (internal/grants' Reason*).
	Reason string `json:"reason,omitempty"`
	// Unblockable says orch cannot deny it without shutting something
	// approved, so claude may apply it by itself.
	Unblockable bool `json:"unblockable,omitempty"`
}

// ApprovedItem is an item the person approved.
type ApprovedItem struct {
	ClaudeItem
	At  string `json:"at"`
	Via string `json:"via"`
}

func settingAction(key, value string) string {
	switch key {
	case "permissions.additionalDirectories":
		var dir string
		if json.Unmarshal([]byte(value), &dir) != nil {
			dir = value
		}
		return "read and change files in " + dir
	case "permissions.defaultMode":
		return "skip permission prompts"
	case "env":
		return "run with environment variables of the project's"
	case "hooks":
		return "run the project's hooks"
	case "apiKeyHelper":
		return "run the project's command for claude's key"
	}
	if name, ok := strings.CutPrefix(key, ".mcp.json."); ok {
		return "use the " + name + " MCP server"
	}
	return "change claude's " + key + " setting"
}

func claudeItem(it grants.Item, checks map[string]checkRule, protected []string) ClaudeItem {
	out := ClaudeItem{ID: it.ID, Kind: it.Kind, Rule: it.Rule, Key: it.Key, Value: it.Value}
	if it.Kind != grants.KindRule {
		out.Action, out.Risk, out.Group = settingAction(it.Key, it.Value), RiskRisky, "outside"
		return out
	}
	info := ruleInfo(it.Rule, checks, protected)
	out.Action, out.Risk, out.Group = info.Action, info.Risk, info.Group
	// What names no program, or cannot be read, can do anything.
	if it.Reason != "" {
		out.Group, out.Risk = "outside", RiskRisky
	}
	return out
}

// RuleRisk is what a proposal says rule risks in the project.
func RuleRisk(root string, cfg config.Config, rule string) Risk {
	_, checks := classify(root, cfg)
	return ruleInfo(rule, checks, cfg.Guard.ProtectedPaths).Risk
}

// foundLines are the allow rules of the project's settings that wait for the
// person and may be approved.
func foundLines(root string) []string {
	st, err := claudeState(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range st.Pending {
		if p.Kind == grants.KindRule && p.Approvable {
			out = append(out, p.Rule)
		}
	}
	return out
}

// keepLine recommends a content-reading rule the project's settings already
// hold: leaving it forbids the program, on the project's own files too. One
// whose own words name a secrets file stays the person's to decide.
func keepLine(r *PermissionRule, protected []string) {
	prefix, ok := rulePrefix(r.Rule)
	if !ok || r.Group != "contents" || lineReaches(prefix, protected, 0) == SecretsNamed {
		return
	}
	r.Group, r.Risk = "read", RiskRecommended
	if strings.HasPrefix(prefix, "git ") {
		r.Group = "project"
	}
}

// Unapproved are the items of the project's settings that wait for the person.
func Unapproved(root string, cfg config.Config, denied ...string) []UnapprovedRule {
	st, err := claudeState(root)
	if err != nil {
		return nil // ClaudeSettingsProblem says why
	}
	_, checks := classify(root, cfg)
	secrets := secretRules(cfg.Guard.ProtectedPaths, denied)
	var out []UnapprovedRule
	for _, p := range st.Pending {
		it := claudeItem(p.Item, checks, cfg.Guard.ProtectedPaths)
		if it.Kind == grants.KindRule {
			r := PermissionRule{Rule: it.Rule, Group: it.Group, Risk: it.Risk}
			if it.Group == "contents" {
				r.Note = ruleInfo(it.Rule, checks, cfg.Guard.ProtectedPaths).Note
				if p.Approvable {
					keepLine(&r, cfg.Guard.ProtectedPaths)
				}
			}
			secrets.mark(&r)
			it.Group, it.Risk, it.Secrets, it.Note = r.Group, r.Risk, r.Secrets, r.Note
			if len(r.Examples) > 0 {
				it.Example = r.Examples[0]
			}
		}
		out = append(out, UnapprovedRule{ClaudeItem: it, Source: p.Source,
			Approvable: p.Approvable, Reason: p.Reason, Unblockable: p.Unblockable})
	}
	return out
}

// Approved are the items of the project's settings the person approved.
func Approved(root string, cfg config.Config) []ApprovedItem {
	st, err := claudeState(root)
	if err != nil {
		return nil
	}
	_, checks := classify(root, cfg)
	var out []ApprovedItem
	for _, a := range st.Entries {
		out = append(out, ApprovedItem{ClaudeItem: claudeItem(a.Item, checks, cfg.Guard.ProtectedPaths), At: a.At, Via: a.Via})
	}
	// orch's own, which need no approval: listed so they can be taken back.
	for _, rule := range st.Own {
		if !slices.Contains(st.Approved, rule) {
			it := claudeItem(grants.Item{ID: rule, Kind: grants.KindRule, Rule: rule}, checks, cfg.Guard.ProtectedPaths)
			it.Action = NoteOwn
			out = append(out, ApprovedItem{ClaudeItem: it, Via: "orch"})
		}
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
	if slices.ContainsFunc(allow, func(a string) bool { return grants.Covers(a, rule) }) {
		return true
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

func ruleInfo(rule string, checks map[string]checkRule, protected []string) PermissionRule {
	out := PermissionRule{ID: grants.RuleID(rule), Rule: rule, Action: actionOf(rule)}
	if c, ok := checks[rule]; ok {
		out.Group, out.Risk, out.Note, out.At = c.group, c.risk, c.note, c.at
		if c.action != "" {
			out.Action = c.action
		}
		return out
	}
	out.Group, out.Risk = groupOf(rule)
	// True of a rule that takes any arguments, not of one command as written.
	if prefix, ok := rulePrefix(rule); ok && out.Group == "contents" && (strings.HasSuffix(rule, ":*)") || strings.HasSuffix(rule, " *)")) {
		out.Note = NoteReadsOutside
		if strings.HasPrefix(prefix, "git ") {
			out.Note = NoteShowsContents
		}
	}
	tool, file, one := oneFileRule(rule)
	if one && tool == "Edit" {
		out.Note = NoteMayRefuse
	}
	// What the project protects (guard.protected_paths) is as a secret file.
	if one && out.Group != "outside" && slices.ContainsFunc(protected, func(g string) bool { return guard.MatchPath(g, file) }) {
		out.Group, out.Risk = "secret", RiskRisky
	}
	// A tool of the server is no more orch's than the server.
	if c, ok := checks["mcp__orch"]; ok && strings.HasPrefix(rule, "mcp__orch__") && out.Risk == RiskRecommended {
		out.Group, out.Risk = c.group, c.risk
	}
	return out
}

// Proposal is the permissions the project is missing, grouped; denied are the
// calls past attempts were refused. Nothing missing is no groups.
func Proposal(root string, cfg config.Config, denied []string) []PermissionGroup {
	toolRules, checks := classify(root, cfg)
	order, count, examples, _ := asked(denied)

	var want []string
	for _, p := range readBaseline {
		want = append(want, "Bash("+p+":*)")
	}
	want = append(want, OrchToolRules...)
	want = append(want, toolRules...)
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		for _, sub := range projectGit {
			if slices.Contains(contentGit, sub) {
				continue
			}
			want = append(want, "Bash(git "+sub+":*)")
		}
	}
	want = append(want, "WebFetch", "WebSearch", "Bash(rm:*)")
	want = append(want, order...)
	// The project's own lines that wait are kept or forbidden, not added.
	found := foundLines(root)
	want = append(want, found...)

	allow, ask, deny := claudeRules(root)
	secrets := secretRules(cfg.Guard.ProtectedPaths, denied)
	byGroup := map[string][]PermissionRule{}
	seen := map[string]bool{}
	for _, rule := range want {
		if seen[rule] || ruleAllowed(allow, rule) {
			continue
		}
		seen[rule] = true
		r := ruleInfo(rule, checks, cfg.Guard.ProtectedPaths)
		r.Asked, r.Examples = count[rule], examples[rule]
		r.BlockedBy = blockedBy(ask, deny, rule, r.Examples)
		if slices.Contains(found, rule) {
			keepLine(&r, cfg.Guard.ProtectedPaths)
		}
		secrets.mark(&r)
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
func DeniedPermissions(root string, cfg config.Config, denied []string, history ...string) (rules []PermissionRule, unfixable []string) {
	_, checks := classify(root, cfg)
	order, count, examples, rest := asked(denied)
	allow, ask, deny := claudeRules(root)
	// What any attempt was refused stands behind a rule, not this task's alone.
	secrets := secretRules(cfg.Guard.ProtectedPaths, slices.Concat(denied, history))
	for _, rule := range order {
		r := ruleInfo(rule, checks, cfg.Guard.ProtectedPaths)
		r.Asked, r.Examples = count[rule], examples[rule]
		r.Granted = ruleAllowed(allow, rule)
		r.BlockedBy = blockedBy(ask, deny, rule, r.Examples)
		secrets.mark(&r)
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
		var ok = true
		if len(strings.TrimSpace(string(raw))) > 0 {
			_, _, _, ok = grants.PermissionLists(raw)
		}
		if !ok {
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
