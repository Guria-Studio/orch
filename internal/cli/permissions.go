package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// permissionCommands are the CLIs orch writes rules for, and the command
// that writes them. The others need none (codex is granted per dispatch,
// opencode and muse run without approvals) or orch does not know (gemini):
// `orch doctor` reports each one.
var permissionCommands = map[string]string{
	"claude": doctor.ClaudePermissionsCommand,
	"agy":    doctor.AgyPermissionsCommand,
}

// usedBackends is every backend the project routes to: its tasks' models and
// the default models init stamped, which new tasks get. Unlike
// doctor.ReferencedBackends there is no fallback: a CLI nothing routes to is
// not used.
func usedBackends(tasks []model.Task, rtr router.Router, tasksJSON string) []string {
	used := map[string]bool{}
	for _, t := range tasks {
		if b := routeBackend(rtr, t.Model); b != "" {
			used[b] = true
		}
	}
	for _, key := range tierDefaults(tasksJSON) {
		if b := routeBackend(rtr, key); b != "" {
			used[b] = true
		}
	}
	out := make([]string, 0, len(used))
	for b := range used {
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

// projectBackends is usedBackends for the project at root, read from its
// files; a file that does not load contributes nothing.
func projectBackends(root string) []string {
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return nil
	}
	return usedBackends(loadDAG(paths), loadRouterTolerant(paths), paths.TasksJSON())
}

// routeBackend is the backend a model key routes to — the project's router,
// else the packaged one, else the key's `<backend>/` prefix — or "" when
// none knows it.
func routeBackend(rtr router.Router, key string) string {
	if e, ok := rtr[key]; ok {
		return string(e.Backend)
	}
	if packaged, err := scaffold.PackagedRouter(); err == nil {
		if e, ok := packaged[key]; ok {
			return string(e.Backend)
		}
	}
	// A key the packaged router no longer ships (claude/claude-sonnet-4-6
	// after #534) still names its backend.
	if e, err := router.InferEntry(key, ""); err == nil {
		return string(e.Backend)
	}
	return ""
}

// grantPermissions is what init and start do (#400): add orch's rules for
// each used CLI that is on PATH and lacks them, printing the file and the
// rules. ask nil writes without asking. With skip set it writes nothing and
// names the commands that would.
// consented says the person said yes to every question beforehand (--yes).
// Rules are approved only for a person who did, or who answers ask: otherwise
// they are written and wait for one.
func grantPermissions(ask func(question string) (bool, error), consented bool, out io.Writer, root string, used []string, skip bool) error {
	for _, b := range used {
		cmd, ok := permissionCommands[b]
		if !ok || !router.OnPath(model.Backend(b)) || !missingPermissions(b, root, doctor.UnwrittenOrchRules) {
			continue
		}
		_, _ = fmt.Fprintln(out)
		if skip {
			_, _ = fmt.Fprintf(out, "%s agents cannot report a task done yet (--no-permissions); `%s` adds the rules.\n", b, cmd)
			continue
		}
		var err error
		if b == "claude" {
			approve := (ask != nil || consented) && !startedByOrch()
			var declined bool
			declined, err = offerClaudePermissions(ask, out, root, nil, false, func(root string, rules []string) ([]string, error) {
				if approve {
					added, err := scaffold.GrantClaudeRules(root, rules, "cli")
					var refused *scaffold.GrantError
					if !errors.As(err, &refused) || refused.Code != "claude.grants_invalid" {
						return added, err
					}
					// The record cannot say which project this is: the
					// rules are written and wait for a person.
					approve = false
				}
				return scaffold.AllowClaudeRules(root, rules)
			})
			if err == nil && !declined && !approve {
				_, _ = fmt.Fprintf(out, "Claude agents get them once you approve them: `%s`.\n", doctor.ClaudePermissionsCommand)
			}
		} else {
			err = offerAgyPermissions(ask, out, false, false)
		}
		if err != nil {
			return fmt.Errorf("writing %s's settings failed: %w", b, err)
		}
	}
	return nil
}

// claude says which of orch's rules a claude agent lacks: what its settings
// file does not have, for a command that writes them, or what it would not be
// given, for a warning.
func missingPermissions(backend, root string, claude func(string) []string) bool {
	if backend == "claude" {
		return len(claude(root)) > 0
	}
	path := agySettingsPath()
	return path != "" && len(doctor.MissingAgyRules(path, doctor.AgyToolRules)) > 0
}

// warnACPPermissions says, once a run, that an acp route's agents are not
// bound by the permissions.
func warnACPPermissions(w io.Writer, used []string) {
	if slices.Contains(used, "acp") {
		_, _ = fmt.Fprintf(w, "note: %s.\n", doctor.ACPPermissionsNote)
	}
}

// warnMissingPermissions is `orch run`'s guard (#400): a used CLI on PATH
// whose rules are missing is named before the first dispatch, not found out
// after the attempt fails.
func warnMissingPermissions(w io.Writer, root string, used []string) {
	for _, b := range used {
		if cmd, ok := permissionCommands[b]; ok && router.OnPath(model.Backend(b)) && missingPermissions(b, root, doctor.MissingOrchRules) {
			_, _ = fmt.Fprintf(w, "note: %s agents cannot report a task done or blocked: orch's rules are missing; `%s` adds them.\n", b, cmd)
		}
	}
}

// warnMissingToolchain is the same guard for the commands the project's
// checks run (#618): a claude agent refused them cannot check its work, so
// it blocks after the attempt is paid for.
func warnMissingToolchain(w io.Writer, root string, cfg config.Config, used []string) {
	if !slices.Contains(used, "claude") || !router.OnPath(model.BackendClaude) {
		return
	}
	gaps := doctor.ToolchainGaps(root, cfg)
	// The commands whose rule orch never writes are said apart.
	var rules, manual []string
	for _, rule := range gaps.Missing {
		if doctor.IsBlanketRule(rule) {
			manual = append(manual, "`"+strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")+"`")
		} else {
			rules = append(rules, rule)
		}
	}
	if len(rules) > 0 {
		_, _ = fmt.Fprintf(w, "note: claude agents cannot run the project's checks: %s not allowed; `%s` adds them.\n",
			printable(rules), doctor.ClaudePermissionsCommand)
	}
	if len(manual) > 0 {
		_, _ = fmt.Fprintf(w, "note: claude agents are not allowed to run %s, and orch adds no rule for it (add it to .claude/settings.json and approve it, or change the check).\n",
			printable(manual))
	}
	if len(gaps.Refused) > 0 {
		_, _ = fmt.Fprintf(w, "note: claude agents cannot run the project's checks: refused %s; remove the deny or ask rule, or change the check.\n",
			printable(gaps.Refused))
	}
}

// cliOnPath is whether a provider's CLI is installed, as `orch run` sees it.
func cliOnPath(b string) bool { return router.OnPath(model.Backend(b)) }

// warnReviewer is the same guard for verify's review (#624): a task whose
// work no installed provider but its writer can review merges unreviewed.
func warnReviewer(w io.Writer, cfg config.Config, used []string) {
	if c := doctor.CheckReviewer(cfg, used, cliOnPath); c.Status == doctor.StatusWarn {
		_, _ = fmt.Fprintf(w, "note: %s. %s\n", c.Detail, c.Remediation)
	}
}
