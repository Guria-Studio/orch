package cli

import (
	"bufio"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// newClaudePermissionsCmd is `orch claude-permissions`: add the claude allow
// rules orch's own tools need to the project's .claude/settings.json, after
// showing them and asking (#361).
func newClaudePermissionsCmd(flags *projectFlags) *cobra.Command {
	var dryRun, yes bool
	cmd := &cobra.Command{
		Use:   "claude-permissions",
		Short: "Allow claude agents orch's tools and the project's toolchain in .claude/settings.json",
		Long: "Show the claude permission rules orch's agents need — orch's MCP tools,\n" +
			"scripts/task-finish.sh / task-block.sh, and the programs the project's checks\n" +
			"run (verify.commands, or the checks orch detects: pnpm, uv, docker, ...) — that\n" +
			"the project's settings do not allow yet, then add them to .claude/settings.json\n" +
			"after asking. It only adds: no rule you wrote is removed or reordered.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			in := bufio.NewReader(cmd.InOrStdin())
			ask := func(q string) (bool, error) { return askYesNo(in, cmd.OutOrStdout(), q, true) }
			if yes {
				ask = nil
			}
			gaps := doctor.ToolchainGaps(paths.Root, cfg)
			if len(gaps.Refused) > 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Refused by a deny or ask rule, which an allow rule does not undo: %s.\n", strings.Join(gaps.Refused, ", "))
			}
			return offerClaudePermissions(ask, cmd.OutOrStdout(), paths.Root, gaps.Missing, dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the rules that would be added; write nothing")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Add them without asking")
	return cmd
}

// offerClaudePermissions shows the missing rules — orch's, then toolchain,
// the project's programs the caller found missing — and, unless dryRun, adds
// them once ask says yes (nil ask: without asking). `orch init`'s wizard
// asks the same question through it, for orch's rules only.
func offerClaudePermissions(ask func(question string) (bool, error), out io.Writer, root string, toolchain []string, dryRun bool) error {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	orch := doctor.MissingOrchRules(root)
	if len(orch) == 0 && len(toolchain) == 0 {
		say("claude settings already allow orch's tools; no allow rule is missing for the project's checks.")
		return nil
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
		return nil
	}
	if ask != nil {
		ok, err := ask("Add them?")
		if err != nil {
			return err
		}
		if !ok {
			say("Nothing written. `%s` asks again; or add them by hand.", doctor.ClaudePermissionsCommand)
			return nil
		}
	}
	added, err := scaffold.AllowClaudeRules(root, missing)
	if err != nil {
		return err
	}
	say("Added %s to %s.", strings.Join(added, ", "), path)
	return nil
}
