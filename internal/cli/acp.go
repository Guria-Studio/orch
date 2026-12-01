package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/acp"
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
	var agent, effort string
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
			argv, err := acpCommand(cmd.Context(), flags, id)
			if err != nil {
				return withExitCode(2, err)
			}
			dir, err := os.Getwd()
			if err != nil {
				return withExitCode(2, err)
			}
			res := acp.Run(cmd.Context(), acp.RunOptions{
				Argv: argv, Dir: dir, Model: model, Effort: effort, Prompt: string(prompt),
				MCP: acpOrchServer(), Out: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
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
	root.AddCommand(run)
	return root
}

// acpCommand is the argv that runs agent id: config.yaml's acp.agents, else
// the ACP registry (cached under the user cache directory).
func acpCommand(ctx context.Context, flags *projectFlags, id string) ([]string, error) {
	var configured map[string][]string
	if paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath); err == nil {
		if res, err := config.Load(paths.ConfigYAML, paths.Root); err == nil {
			configured = res.Config.ACP.Agents
		}
	}
	var reg *acp.Registry
	if _, ok := configured[id]; !ok {
		cache, err := os.UserCacheDir()
		if err != nil {
			cache = os.TempDir()
		}
		reg, _ = acp.LoadRegistry(ctx, filepath.Join(cache, "orch"))
	}
	return acp.Command(id, configured, reg, acp.LookPath)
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
