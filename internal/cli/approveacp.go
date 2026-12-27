package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
)

// approveACP is `orch approve acp <agent>`: the person sees the command an
// unattended run starts the agent with, and approves that one.
func approveACP(c *cobra.Command, flags *projectFlags, agent string, revoke, leave bool) error {
	// Any id can be left: leaving only holds.
	if err := approvals.ValidACP(agent); err != nil && !leave {
		return err
	}
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return err
	}
	out := c.OutOrStdout()
	if leave {
		if err := acpgate.Leave(c.Context(), paths.Root, flags.configPath, []string{agent}); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Left unapproved: its tasks wait here until `orch approve acp %s`.\n", approvals.Printable(agent))
		return err
	}
	if revoke {
		if err := acpgate.Revoke(paths.Root, agent); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Removed.")
		return err
	}
	a, err := acpgate.Inspect(c.Context(), paths.Root, paths.Root, flags.configPath, agent)
	if err != nil {
		return err
	}
	if a.Problem != "" {
		return errors.New(a.Problem)
	}
	key, err := approvals.ProjectKey(paths.Root)
	if err != nil {
		return err
	}
	origin, err := approvals.Origin(c.Context(), key)
	if err != nil {
		return err
	}
	shownOrigin := "none"
	if origin != "" {
		shownOrigin = approvals.Printable(origin)
	}
	_, _ = fmt.Fprintf(out, "Project: %s\nOrigin:  %s\n\n%s\n\n", approvals.Printable(key), shownOrigin, a.Sentence)
	if a.Approved {
		_, _ = fmt.Fprintln(out, "Already approved.")
		return nil
	}
	_, _ = fmt.Fprintln(out, "It holds for this folder until the origin, the command or a file outside the project that it names changes.\n"+
		"A package run with npx or uvx is pinned by its version, not its content, and what the command loads by itself is not covered.")
	if err := saidYes(c); err != nil {
		return err
	}
	if err := acpgate.ApproveIn(c.Context(), paths.Root, flags.configPath, agent, a.Pin); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Approved.")
	return err
}
