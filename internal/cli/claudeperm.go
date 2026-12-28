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

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// newClaudePermissionsCmd is `orch claude-permissions`: a person allows
// claude agents what the project is missing (#361), after seeing it.
func newClaudePermissionsCmd(flags *projectFlags) *cobra.Command {
	var dryRun, yes, recommended, approved bool
	var revoke []string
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
			"or not. Allow rules and other settings already in the project that you never\n" +
			"approved are listed first, to approve or remove; agents do not get them until\n" +
			"then. --approved lists what you approved, --revoke takes it back.\n" +
			"Only a person grants: inside what orch started, nothing is written.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			if slices.Contains(projectBackends(paths.Root), "acp") {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Note: %s.\n", doctor.ACPPermissionsNote)
				uses := acpgate.Uses(hydrateForDoctor(cmd.Context(), paths, cfg, loadDAG(paths)), loadRouterTolerant(paths), cfg.Supervision.HandoverTo)
				if c, ok := doctor.CheckACPApproval(cmd.Context(), paths.Root, paths.ConfigYAML, uses); ok {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ACP agents: %s. %s\n", c.Detail, c.Remediation)
				}
			}
			if approved {
				printApproved(cmd.OutOrStdout(), doctor.Approved(paths.Root, cfg))
				return nil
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
			if len(revoke) > 0 {
				if dryRun {
					say("Nothing revoked: --dry-run.")
					return nil
				}
				removed, err := scaffold.RemoveClaudeRules(paths.Root, revoke, "cli")
				if err != nil {
					return err
				}
				say("Revoked %s. Taken out of the project's files: %d.", printable(revoke), len(removed))
				if left := undenied(paths.Root, revoke); len(left) > 0 {
					say("Still with claude: %s. %s.", printable(left), doctor.NoteUndenied)
				}
				return nil
			}
			denied, err := pastClaudeDenials(cmd.Context(), paths, cfg)
			if err != nil {
				say("What past attempts were refused could not be read (%v).", err)
			}
			gaps := doctor.ToolchainGaps(paths.Root, cfg)
			if len(gaps.Refused) > 0 {
				say("Refused by a deny or ask rule, which an allow rule does not undo: %s.", printable(gaps.Refused))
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
			unapproved := doctor.Unapproved(paths.Root, cfg, denied...)
			var pending []string
			for _, r := range unapproved {
				pending = append(pending, r.ID)
			}
			if err := offerUnapproved(in, out, unapproved, dryRun, yes || recommended,
				func(ids []string) error { _, err := write(paths.Root, ids); return err },
				remove,
				func(ids []string) error { return scaffold.LeaveClaudeRules(paths.Root, ids, "cli") }); err != nil {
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
					say("%s is not added: it would allow more than one program.", approvals.Printable(rule))
					continue
				}
				// What is not recommended is asked about in its group.
				if doctor.RuleRisk(paths.Root, cfg, rule) != doctor.RiskRecommended {
					continue
				}
				toolchain = append(toolchain, rule)
			}
			orch := slices.DeleteFunc(doctor.UnwrittenOrchRules(paths.Root), func(rule string) bool {
				return doctor.RuleRisk(paths.Root, cfg, rule) != doctor.RiskRecommended
			})
			shown := slices.Concat(orch, toolchain)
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
	cmd.Flags().BoolVar(&approved, "approved", false, "List what you approved in this project; write nothing")
	cmd.Flags().StringArrayVar(&revoke, "revoke", nil, "Revoke an approved rule or setting (repeatable; the id --approved lists), in your record and in the project's files")
	cmd.MarkFlagsMutuallyExclusive("yes", "recommended", "approved", "revoke")
	return cmd
}

// printable is repository text as it may be shown in a terminal.
func printable(texts []string) string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = approvals.Printable(t)
	}
	return strings.Join(out, ", ")
}

// itemText is one item of the project's settings in a line.
func itemText(it doctor.ClaudeItem) string {
	what := it.Rule
	if it.Kind == grants.KindSetting {
		what = it.Key + " = " + it.Value
	}
	return approvals.Printable(what) + "  " + approvals.Printable(it.Action)
}

// noteText is why an item of the project's files is not recommended, with the
// refused command that made it so, if one did.
func noteText(note, example string) string {
	if example != "" {
		note += "; refused: " + approvals.Printable(example)
	}
	return note
}

var reasonText = map[string]string{
	grants.ReasonClaudeReads: "claude reads it from the project's own file, and orch cannot stop it.",
	grants.ReasonSkips:       "It skips permission prompts, so it cannot be approved.",
	grants.ReasonNoProgram:   "It names no single program, so it cannot be approved.",
	grants.ReasonHidden:      "It holds characters that do not show, so it cannot be approved.",
	grants.ReasonUnknownKey:  "Its key is not one claude reads this way, so it cannot be approved.",
}

func printApproved(out io.Writer, items []doctor.ApprovedItem) {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	if len(items) == 0 {
		say("Nothing is approved in this project.")
		return
	}
	for _, it := range items {
		say("  %s  (%s, %s)", itemText(it.ClaudeItem), it.At, it.Via)
		if it.Kind == grants.KindSetting {
			say("    id %s", it.ID)
		}
	}
	say("`orch claude-permissions --revoke <rule or id>` revokes one.")
}

// offerUnapproved lists what of the project's settings nobody here approved
// and, unless showOnly, asks: all that is recommended at once, then each of the
// rest, to approve it, else remove it, else leave it. Enter approves and
// removes nothing. What was asked and left is recorded with leave.
func offerUnapproved(in *bufio.Reader, out io.Writer, items []doctor.UnapprovedRule, dryRun, recommendedOnly bool,
	approve func(ids []string) error, remove func(ids []string) error, leave func(ids []string) error) error {
	if len(items) == 0 {
		return nil
	}
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	say("These are in the project's settings and nobody here approved them; agents do not get them:")
	var safe []string
	for _, r := range items {
		say("  %s", itemText(r.ClaudeItem))
		if r.Secrets != "" || r.Note == doctor.NoteReadsOutside || r.Note == doctor.NoteShowsContents {
			say("    %s", noteText(r.Note, r.Example))
		}
		if r.Approvable && r.Risk == doctor.RiskRecommended {
			safe = append(safe, r.ID)
		}
	}
	// --yes and --recommended take what is recommended and ask nothing.
	if recommendedOnly && !dryRun && len(safe) > 0 {
		if err := approve(safe); err != nil {
			return err
		}
		say("Approved the recommended ones: %d.", len(safe))
	}
	if dryRun || recommendedOnly {
		say("`%s` asks about the rest.", doctor.ClaudePermissionsCommand)
		return nil
	}
	done := map[string]bool{}
	if len(safe) > 0 {
		ok, err := askYesNo(in, out, fmt.Sprintf("Approve the %d recommended ones?", len(safe)), false)
		if err != nil {
			return err
		}
		if ok {
			if err := approve(safe); err != nil {
				return err
			}
			for _, id := range safe {
				done[id] = true
			}
		}
	}
	var left []string
	for _, r := range items {
		if done[r.ID] {
			continue
		}
		say("\n%s", itemText(r.ClaudeItem))
		if r.Approvable {
			ok, err := askYesNo(in, out, "Approve it?", false)
			if err != nil {
				return err
			}
			if ok {
				if err := approve([]string{r.ID}); err != nil {
					return err
				}
				continue
			}
		} else {
			say("%s", reasonText[r.Reason])
		}
		if r.Unblockable {
			say("Denying it would shut something you approved, so claude may apply it from the project's own file.")
		}
		ok, err := askYesNo(in, out, "Remove it from the settings?", false)
		if err != nil {
			return err
		}
		if ok {
			if err := remove([]string{r.ID}); err != nil {
				return err
			}
			continue
		}
		if r.Reason != grants.ReasonClaudeReads {
			left = append(left, r.ID)
		}
	}
	if len(left) == 0 {
		return nil
	}
	return leave(left)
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
		line := "  " + approvals.Printable(r.Rule) + "  " + approvals.Printable(r.Action)
		if r.Note != "" {
			line += " (" + r.Note + ")"
		}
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
		if r.Secrets != "" && len(r.Examples) > 0 {
			say("    refused: %s", approvals.Printable(r.Examples[0]))
		}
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
		_, _ = fmt.Fprintf(out, "Added %s.\n", printable(names))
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
		_, _ = fmt.Fprintf(out, "\nAdded the recommended rules: %s. The other groups were left out.\n", printable(names))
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
	// Only what is recommended is taken here; the rest is asked about by name.
	orch := slices.DeleteFunc(doctor.UnwrittenOrchRules(root), func(rule string) bool {
		return doctor.RuleRisk(root, config.Config{}, rule) != doctor.RiskRecommended
	})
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
		say("  %s", approvals.Printable(rule))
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
	say("Added %s to %s.", printable(added), path)
	return false, nil
}

// undenied are those of the rules just taken back that no deny holds.
func undenied(root string, taken []string) []string {
	record, err := grants.Path()
	if err != nil {
		return nil
	}
	st, err := grants.Check(record, root, doctor.WorktreeMode(root))
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(st.Undenied, func(rule string) bool {
		return !slices.ContainsFunc(taken, func(id string) bool { return grants.RuleOf(id) == rule })
	})
}
