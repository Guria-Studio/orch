package local

import (
	"os"
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/acp"
)

// mcpServers is what an agent in dir is given: ChatOptions.MCP when the
// owner of this Chats set one, else the installed orch's (orchServer).
func (c *Chats) mcpServers(dir string) []acp.MCPServer {
	if c.mcp != nil {
		return c.mcp(dir)
	}
	return c.orchServer(dir)
}

// orchServer gives the agent orch's MCP tools from the installed orch,
// ~/.orch/bin/current/orch, with ORCH_PROJECT_ROOT naming dir (FR-51);
// without one the conversation runs without them.
func (c *Chats) orchServer(dir string) []acp.MCPServer {
	if c.home == "" {
		return nil
	}
	orch := filepath.Join(CurrentDir(c.home), "orch")
	if fi, err := os.Stat(orch); err != nil || fi.IsDir() {
		return nil
	}
	return []acp.MCPServer{{Name: "orch", Command: orch, Args: []string{"mcp"},
		Env: []acp.EnvVar{{Name: "ORCH_PROJECT_ROOT", Value: dir}}}}
}
