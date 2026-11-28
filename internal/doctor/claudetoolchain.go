package doctor

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
)

// ToolchainPrograms are the programs the project's checks run, in first-seen
// order: verify.commands, or what verify detects when there are none, then
// verify.app.start/stop and verify.e2e. An agent whose Done-when is those
// checks passing needs to run them itself; a claude agent refused them writes
// the code, cannot check it, and blocks (#618).
//
// Every command of a chain counts (`cd app && pnpm build` runs pnpm), shell
// builtins and words the shell expands do not.
func ToolchainPrograms(root string, cfg config.Config) []string {
	commands := cfg.Verify.Commands
	if len(commands) == 0 {
		if st, err := ci.Detect(root); err == nil {
			for _, p := range st.Packages {
				commands = append(commands, p.Install, p.Lint, p.Typecheck, p.Test, p.Build)
			}
		}
	}
	commands = append(commands, cfg.Verify.App.Start, cfg.Verify.App.Stop)
	commands = append(commands, cfg.Verify.E2E...)

	var out []string
	seen := map[string]bool{}
	for _, c := range commands {
		for _, segment := range strings.FieldsFunc(c, isCommandSeparator) {
			word := firstWord(segment)
			if shellBuiltins[word] || !programWord.MatchString(word) || !strings.ContainsFunc(word, isLetter) || seen[word] {
				continue
			}
			seen[word] = true
			out = append(out, word)
		}
	}
	return out
}

// isCommandSeparator splits a shell line into the commands it runs: `&&`,
// `||`, `;`, pipes, `&` and newlines. `2>&1` splits too, leaving a `1` that
// programWord drops.
func isCommandSeparator(r rune) bool {
	return r == '&' || r == '|' || r == ';' || r == '\n'
}

// programWord is a program name or a path to one, not a word the shell
// would expand; ToolchainPrograms also wants a letter in it, which drops
// numbers and operators.
var programWord = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.+/-]*$`)

// MissingToolchainRules are the `Bash(<program>:*)` rules a claude agent
// needs for ToolchainPrograms and neither the project's settings nor the
// user's allow. A narrower rule for a program (`Bash(docker compose:*)`)
// counts as allowing it: the operator chose what to allow.
func MissingToolchainRules(root string, cfg config.Config) []string {
	files := claudePermissions(root)
	if f, ok := readClaudePermissions(userClaudeSettings()); ok {
		files = append(files, f)
	}
	var allow []string
	for _, f := range files {
		allow = append(allow, f.Allow...)
	}
	var missing []string
	for _, program := range ToolchainPrograms(root, cfg) {
		if allowsProgram(allow, program) {
			continue
		}
		missing = append(missing, "Bash("+program+":*)")
	}
	return missing
}

func isLetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }

func allowsProgram(allow []string, program string) bool {
	for _, rule := range allow {
		if rule == "Bash" || rule == "Bash(*)" || rule == "Bash("+program+")" {
			return true
		}
		if rest, ok := strings.CutPrefix(rule, "Bash("+program); ok && (strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, " ")) {
			return true
		}
	}
	return false
}

// userClaudeSettings is claude's user settings file: it applies in every
// project, so a rule there allows a program here too.
func userClaudeSettings() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// CheckClaudeToolchain warns when a project whose tasks route to claude has
// not allowed the programs its checks run (#618).
func CheckClaudeToolchain(root string, cfg config.Config, usesClaude bool) Check {
	const name = "claude.toolchain"
	if !usesClaude {
		return Check{Name: name, Status: StatusSkip, Detail: "no task routes to claude"}
	}
	programs := ToolchainPrograms(root, cfg)
	if len(programs) == 0 {
		return Check{Name: name, Status: StatusSkip, Detail: "no verify.commands and no checks detected: nothing to compare with the claude allow-list"}
	}
	missing := MissingToolchainRules(root, cfg)
	if len(missing) == 0 {
		return Check{Name: name, Status: StatusOK, Detail: "claude settings allow the programs the project's checks run: " + strings.Join(programs, ", ")}
	}
	return Check{
		Name: name, Status: StatusWarn,
		Detail: "claude agents will be refused the programs the project's checks run, so they cannot check their own work and block — " +
			"not in .claude/settings.json: " + strings.Join(missing, ", "),
		Remediation: "Run `" + ClaudePermissionsCommand + "` (it shows the rules and asks before writing), or add them to permissions.allow by hand.",
	}
}
