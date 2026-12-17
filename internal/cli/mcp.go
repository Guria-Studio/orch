package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/mcp"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// newMCPCmd wires `orch mcp` — the stdio MCP server.
//
// No Python source: `orchestrator/` has no MCP server at all, so this is new
// capability rather than a port. The shape is the one every MCP client
// expects of a stdio server: it speaks JSON-RPC on stdin/stdout and nothing
// else, which is why there is no `--json`, no banner, and no progress output.
// **Anything this command printed to stdout would be framed as a protocol
// message and break the session**, so the only writes to stdout come from the
// SDK.
//
// It is meant to be launched by the agent, not by a human — `.mcp.json` in a
// scaffolded project names it, and `orch init` writes that file.
func newMCPCmd(flags *projectFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve orch's tools to an agent over stdio (MCP)",
		Long: "Serve orch's state to an MCP-capable agent over stdio.\n\n" +
			"Its tools read the project's tasks, run, budget, events and lessons;\n" +
			"report a task done or blocked, or ask the operator; and steer a task\n" +
			"on the operator's behalf. docs/MCP.md lists each one.\n\n" +
			"Speaks JSON-RPC on stdin/stdout; run it from an MCP client, not\n" +
			"from a terminal. See docs/MCP.md.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			backend, closeDB, err := openBackend(cmd.Context(), paths, cfg)
			if err != nil {
				return err
			}
			defer func() { _ = closeDB() }()

			// Seeded once at startup for the same reason `orch task-status`
			// seeds on every invocation: a project that has never been run
			// has no runtime rows, and the first tool call must not fail
			// with "unknown task" for a task tasks.json plainly contains.
			// Bootstrap is idempotent and never overwrites a status.
			if err := backend.Bootstrap(cmd.Context(), loadDAG(paths)); err != nil {
				return fmt.Errorf("bootstrap: %w", err)
			}

			opts := mcp.Options{
				Project:     project.New(paths, cfg, backend),
				TasksJSON:   paths.TasksJSON(),
				ProjectID:   paths.ID,
				ProjectRoot: paths.Root,
				StateDir:    paths.StateDir(),
				SpecRoot:    cfg.SpecRoot,
				Version:     cmd.Root().Version,
				Knowledge:   cfg.Knowledge.Enabled,
			}
			// A nil *budget.Gate must not be stored in the interface: the
			// tool checks `Budget == nil`, and a typed nil is not nil.
			if gate := newBudgetGate(paths, cfg, backend); gate != nil {
				opts.Budget = gate
			}
			// Opt-in: orch_report_finding files public issues with the
			// operator's own gh, so a project must ask for it.
			if cfg.ReportFindings.Enabled {
				opts.Findings = vcs.NewGitHubProvider()
			}
			// Only the desktop chat sets these, on the server it hands its
			// agent: orch_show is registered for that agent alone.
			opts.Show = showFromEnv(os.Getenv, cmd.ErrOrStderr())

			// SIGINT and SIGTERM end the session as cleanly as stdin
			// closing does — an agent that is killed takes its server with
			// it, and a half-open database is worse than a dropped
			// connection.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			return mcp.Serve(ctx, opts)
		},
	}
}

// showFromEnv is the desktop chat's show bridge, from the variables it puts
// on the `orch` MCP server it hands its agent (internal/chat/show.go): nil
// when they are not set — any other client of `orch mcp` — or when the
// socket does not answer, which leaves orch_show unregistered. A failure
// goes to stderr, never stdout, which is the protocol's.
func showFromEnv(getenv func(string) string, stderr io.Writer) *show.Client {
	socket, token := getenv(show.EnvSocket), getenv(show.EnvToken)
	if socket == "" && token == "" {
		return nil
	}
	c, err := show.Dial(socket, token)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "orch mcp: orch_show is off: %v\n", err)
		return nil
	}
	return c
}
