package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/config"
)

// newACPCmd is `orch acp run`, the bridge the acp backend dispatches: it runs
// one prompt turn on an Agent Client Protocol agent in the current directory
// and writes the session as JSONL, ending with a result line the provider
// parses. Hidden: only the dispatch calls it.
func newACPCmd(flags *projectFlags, version string) *cobra.Command {
	root := &cobra.Command{
		Use:    "acp",
		Short:  "Run tasks on Agent Client Protocol agents",
		Hidden: true,
	}
	var agent, effort, pin, runnerDir string
	run := &cobra.Command{
		Use:   "run --agent <id>[/<model>] < prompt",
		Short: "Run one prompt turn, read from stdin, on an ACP agent",
		RunE: func(cmd *cobra.Command, _ []string) error {
			prompt, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return withExitCode(2, fmt.Errorf("reading the prompt: %w", err))
			}
			id, model := acp.SplitSpec(agent)
			if id == "" {
				return withExitCode(2, errors.New("--agent is empty: want <id>[/<model>], e.g. codex-acp/gpt-5.6-luna"))
			}
			argv, err := acpCommand(flags, id)
			if err != nil {
				return withExitCode(2, err)
			}
			dir, err := os.Getwd()
			if err != nil {
				return withExitCode(2, err)
			}
			// Every unattended start of an agent comes through here.
			paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
			if err != nil {
				return withExitCode(2, err)
			}
			if a := acpgate.Check(cmd.Context(), paths.Root, dir, id, argv); a.HeldWith(pin) {
				return withExitCode(2, errors.New(a.Why()))
			}
			// The engine stops a task with SIGTERM, then SIGKILL, to the
			// bridge's process group, which the agent shares (SameGroup).
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, os.Interrupt)
			defer stop()
			res := acp.Run(ctx, acp.RunOptions{
				Argv: argv, Dir: dir, Model: model, Effort: effort, Prompt: string(prompt),
				MCP: acpOrchServer(), RunnerDir: runnerDir, Out: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
				Client: "orch", Ver: version,
			})
			if res.Error != "" || res.StopReason != "end_turn" {
				return withSilentExitCode(1)
			}
			return nil
		},
	}
	run.Flags().StringVar(&agent, "agent", "", "the agent id, and the model after a slash (acp.agents or the ACP registry)")
	run.Flags().StringVar(&effort, "effort", "", "the reasoning effort, when the agent offers one")
	run.Flags().StringVar(&pin, "approved-pin", "", "the pin the engine checked, for where the approvals cannot be read (dispatch.sandbox)")
	run.Flags().StringVar(&runnerDir, "runner-dir", "", "the folder the engine made for a package runner to start in")
	root.AddCommand(run)
	return root
}

// acpCommand is the argv that runs agent id: config.yaml's acp.agents, else
// orch's ACP registry snapshot. A config that exists but cannot be read stops
// here: falling back to the registry would run a package (npx, uvx) the
// operator may have pinned or replaced in that file.
func acpCommand(flags *projectFlags, id string) ([]string, error) {
	configured, err := acpConfiguredAgents(flags)
	if err != nil {
		return nil, err
	}
	reg, _ := acp.EmbeddedRegistry()
	return acp.Command(id, configured, reg, acp.LookPath)
}

// acpConfiguredAgents is config.yaml's acp.agents. No config file is a
// project without one (nil, no error); a file that exists but does not read
// or load is an error.
func acpConfiguredAgents(flags *projectFlags) (map[string][]string, error) {
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return nil, fmt.Errorf("resolving the project for acp.agents: %w", err)
	}
	if _, err := os.Stat(paths.ConfigYAML); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("reading acp.agents: %w", err)
	}
	// config.Load reads a file it cannot open as empty; here that would
	// mean the registry, so an unreadable file is an error first.
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the project's own config path
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents: %w", err)
	}
	_ = f.Close()
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents from %s: %w; fix the file before running an acp task", paths.ConfigYAML, err)
	}
	return res.Config.ACP.Agents, nil
}

// acpOrchServer is orch's MCP server for the agent: this binary's `mcp`, with
// the variables that name the project, since the worktree sits outside it.
func acpOrchServer() []acp.MCPServer {
	self, err := os.Executable()
	if err != nil {
		self = "orch"
	}
	var env []acp.EnvVar
	for _, k := range []string{"ORCH_PROJECT_ROOT", "ORCH_PROJECT_ID"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, acp.EnvVar{Name: k, Value: v})
		}
	}
	return []acp.MCPServer{{Name: "orch", Command: self, Args: []string{"mcp"}, Env: env}}
}
