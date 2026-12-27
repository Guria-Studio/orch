package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// newClaudePermissionsCmd is `orch claude-permissions`: a person allows
// claude agents what the project is missing (#361), after seeing it.
func newClaudePermissionsCmd(flags *projectFlags) *cobra.Command {
	var dryRun, yes, recommended bool
	cmd := &cobra.Command{
		Use:   "claude-permissions",
		Short: "Allow claude agents orch's tools and the project's toolchain in .claude/settings.json",
		Long: "Show the claude permission rules orch's agents need — orch's MCP tools,\n" +
			"scripts/task-finish.sh / task-block.sh, and the programs the project's checks\n" +
			"run (verify.commands, or the checks orch detects: pnpm, uv, docker, ...) — that\n" +
			"the project's settings do not allow yet, then add them to .claude/settings.json\n" +
			"after asking. It only adds: no rule you wrote is removed or reordered.\n\n" +
			"Then it offers the rest of what is missing, in groups, each asked on its own:\n" +
			"reading and searching, the project's tools, web pages, other programs, deleting\n" +
			"and reaching outside the project, with what past attempts were refused.\n" +
			"--recommended adds only the recommended groups, without asking; --yes adds only\n" +
			"the first list. What is granted reaches the next attempt of every task, committed\n" +
			"or not. Allow rules already in the settings that you never approved are listed\n" +
			"first, to approve or remove; agents do not get them until then.\n" +
			"Only a person grants: inside what orch started, nothing is written.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			if !dryRun && startedByOrch() {
				return errors.New("only a person grants permissions, and this is running inside something orch started (ORCH_TASK_ID, ORCH_HOOK_EVENT or ORCH_IN_RUN is set); run it from your own terminal, or add --dry-run to look")
			}
			out := cmd.OutOrStdout()
			say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
			in := bufio.NewReader(cmd.InOrStdin())
			ask := func(q string) (bool, error) { return askYesNo(in, out, q, true) }
			if yes || recommended {
				ask = nil
			}
			denied, err := pastClaudeDenials(cmd.Context(), paths, cfg)
			if err != nil {
				say("What past attempts were refused could not be read (%v).", err)
			}
			gaps := doctor.ToolchainGaps(paths.Root, cfg)
			if len(gaps.Refused) > 0 {
				say("Refused by a deny or ask rule, which an allow rule does not undo: %s.", strings.Join(gaps.Refused, ", "))
			}
			wrote := false
			write := func(root string, rules []string) ([]string, error) {
				added, err := scaffold.GrantClaudeRules(root, rules, "cli")
				wrote = wrote || len(added) > 0
				return added, err
			}
			defer func() {
				if wrote && doctor.ClaudeSettingsTracked(paths.Root) {
					say(".claude/settings.json is tracked by git, so this change shows in the project's diff.")
				}
			}()
			remove := func(rules []string) error {
				removed, err := scaffold.RemoveClaudeRules(paths.Root, rules, "cli")
				wrote = wrote || len(removed) > 0
				return err
			}
			// Asked about above, so no list below offers them a second time.
			unapproved := doctor.Unapproved(paths.Root, cfg)
			var pending []string
			for _, r := range unapproved {
				pending = append(pending, r.Rule)
			}
			if err := offerUnapproved(in, out, unapproved, dryRun || yes || recommended,
				func(rule string) error { _, err := write(paths.Root, []string{rule}); return err },
				func(rule string) error { return remove([]string{rule}) }); err != nil {
				return err
			}
			groups := doctor.Proposal(paths.Root, cfg, denied)
			for i := range groups {
				groups[i].Rules = slices.DeleteFunc(groups[i].Rules, func(r doctor.PermissionRule) bool { return slices.Contains(pending, r.Rule) })
			}
			groups = slices.DeleteFunc(groups, func(g doctor.PermissionGroup) bool { return len(g.Rules) == 0 })
			if recommended {
				return grantRecommended(out, paths.Root, groups, dryRun, write)
			}

			var toolchain []string
			for _, rule := range gaps.Missing {
				if slices.Contains(pending, rule) {
					continue
				}
				if doctor.IsBlanketRule(rule) {
					say("%s is not added: it would allow more than one program.", rule)
					continue
				}
				toolchain = append(toolchain, rule)
			}
			shown := slices.Concat(doctor.MissingOrchRules(paths.Root), toolchain)
			declined, err := offerClaudePermissions(ask, out, paths.Root, toolchain, dryRun, write)
			if err != nil || declined {
				return err
			}
			// --yes adds what it always added; the groups are only shown.
			return offerGroups(in, out, paths.Root, groups, shown, dryRun || yes, write)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the rules that would be added; write nothing")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Add orch's and the project's checks' rules without asking")
	cmd.Flags().BoolVar(&recommended, "recommended", false, "Add the recommended groups without asking, and nothing else")
	cmd.MarkFlagsMutuallyExclusive("yes", "recommended")
	return cmd
}

// offerUnapproved lists the allow rules nobody here approved and, unless
// showOnly, asks about each: approve it, else remove it, else leave it unused.
// Enter does neither.
func offerUnapproved(in *bufio.Reader, out io.Writer, rules []doctor.UnapprovedRule, showOnly bool,
	approve, remove func(rule string) error) error {
	if len(rules) == 0 {
		return nil
	}
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	say("These allow rules are in the project's settings and nobody here approved them; agents do not get them:")
	for _, r := range rules {
		say("  %s  %s", r.Rule, r.Action)
	}
	if showOnly {
		say("`%s` asks about them.", doctor.ClaudePermissionsCommand)
		return nil
	}
	for _, r := range rules {
		say("\n%s  %s", r.Rule, r.Action)
		if r.Approvable {
			ok, err := askYesNo(in, out, "Approve it?", false)
			if err != nil {
				return err
			}
			if ok {
				if err := approve(r.Rule); err != nil {
					return err
				}
				continue
			}
		} else {
			say("It names no single program, so it cannot be approved.")
		}
		ok, err := askYesNo(in, out, "Remove it from the settings?", false)
		if err != nil {
			return err
		}
		if ok {
			if err := remove(r.Rule); err != nil {
				return err
			}
		}
	}
	return nil
}

// startedByOrch reports whether what typed the command was started by orch:
// a task's agent, a hook or a run.
func startedByOrch() bool {
	return slices.ContainsFunc([]string{"ORCH_TASK_ID", "ORCH_HOOK_EVENT", inRunEnv}, func(name string) bool {
		_, set := os.LookupEnv(name)
		return set
	})
}

// pastClaudeDenials are the calls claude attempts of the project were
// refused; a project that has never run has none, and no database is made.
func pastClaudeDenials(ctx context.Context, paths config.Paths, cfg config.Config) ([]string, error) {
	if _, err := os.Stat(filepath.Join(paths.StateDir(), "orch.db")); err != nil {
		return nil, nil
	}
	p, err := project.OpenWith(ctx, paths, cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = p.Close() }()
	events, err := p.Backend.AllEvents(ctx, 0)
	if err != nil {
		return nil, err
	}
	return project.ClaudeDenials(events), nil
}

func printGroup(out io.Writer, g doctor.PermissionGroup, rules []doctor.PermissionRule) {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	label := map[doctor.Risk]string{doctor.RiskRecommended: "recommended", doctor.RiskDecide: "you decide", doctor.RiskRisky: "risky"}[g.Risk]
	say("\n%s (%s)", g.Title, label)
	say("  %s", g.Detail)
	if g.Warning != "" {
		say("  Warning: %s", g.Warning)
	}
	for _, r := range rules {
		line := "  " + r.Rule + "  " + r.Action
		switch {
		case r.Asked == 1:
			line += ", asked 1 time"
		case r.Asked > 1:
			line += fmt.Sprintf(", asked %d times", r.Asked)
		}
		if r.BlockedBy != "" {
			line += " (still refused by the " + r.BlockedBy + " rule)"
		}
		say("%s", line)
	}
}

// offerGroups shows each group's rules that shown has not listed and, unless
// showOnly, asks for each group on its own; Enter takes a recommended one.
func offerGroups(in *bufio.Reader, out io.Writer, root string, groups []doctor.PermissionGroup, shown []string, showOnly bool,
	write func(string, []string) ([]string, error)) error {
	for _, g := range groups {
		var rules []doctor.PermissionRule
		var names []string
		for _, r := range g.Rules {
			if !slices.Contains(shown, r.Rule) {
				rules, names = append(rules, r), append(names, r.Rule)
			}
		}
		if len(rules) == 0 {
			continue
		}
		printGroup(out, g, rules)
		if showOnly {
			continue
		}
		ok, err := askYesNo(in, out, "Add them?", g.Checked)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if _, err := write(root, names); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Added %s.\n", strings.Join(names, ", "))
	}
	return nil
}

// grantRecommended adds the recommended groups' rules and names the others.
func grantRecommended(out io.Writer, root string, groups []doctor.PermissionGroup, dryRun bool,
	write func(string, []string) ([]string, error)) error {
	var names []string
	for _, g := range groups {
		printGroup(out, g, g.Rules)
		if g.Checked {
			for _, r := range g.Rules {
				names = append(names, r.Rule)
			}
		}
	}
	switch {
	case len(names) == 0:
		_, _ = fmt.Fprintln(out, "\nNo recommended permission is missing.")
	case !dryRun:
		if _, err := write(root, names); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "\nAdded the recommended rules: %s. The other groups were left out.\n", strings.Join(names, ", "))
	}
	return nil
}

// offerClaudePermissions shows the missing rules — orch's, then toolchain,
// the project's programs the caller found missing — and, unless dryRun, adds
// them once ask says yes (nil ask: without asking). `orch init`'s wizard
// asks the same question through it, for orch's rules only.
func offerClaudePermissions(ask func(question string) (bool, error), out io.Writer, root string, toolchain []string, dryRun bool,
	write func(root string, rules []string) ([]string, error)) (declined bool, err error) {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	orch := doctor.MissingOrchRules(root)
	if len(orch) == 0 && len(toolchain) == 0 {
		say("claude settings already allow orch's tools; no allow rule is missing for the project's checks.")
		return false, nil
	}
	path := filepath.Join(root, ".claude", "settings.json")
	if len(orch) > 0 {
		say("Claude agents are refused orch's own tools until the project allows them.")
	}
	if len(toolchain) > 0 {
		say("Claude agents are refused the programs the project's checks run, so they cannot check their work, until the project allows them.")
	}
	missing := slices.Concat(orch, toolchain)
	say("These rules would be added to permissions.allow in %s:", path)
	for _, rule := range missing {
		say("  %s", rule)
	}
	if dryRun {
		return false, nil
	}
	if ask != nil {
		ok, err := ask("Add them?")
		if err != nil {
			return false, err
		}
		if !ok {
			say("Nothing written. `%s` asks again; or add them by hand.", doctor.ClaudePermissionsCommand)
			return true, nil
		}
	}
	added, err := write(root, missing)
	if err != nil {
		return false, err
	}
	say("Added %s to %s.", strings.Join(added, ", "), path)
	return false, nil
}
