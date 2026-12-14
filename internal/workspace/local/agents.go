package local

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/config"
)

// IDs lists the agent ids a conversation in dir can use: the project's
// acp.agents first, then orch's ACP registry snapshot. dir must be one Admit
// lets in.
func (c *Chats) IDs(ctx context.Context, dir string) ([]string, error) {
	if err := c.admitDir(ctx, dir); err != nil {
		return nil, err
	}
	configured, err := ConfiguredAgents(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for id := range configured {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		return ids, nil
	}
	for _, a := range reg.Agents {
		if _, dup := configured[a.ID]; !dup {
			ids = append(ids, a.ID)
		}
	}
	return ids, nil
}

// ConfiguredAgents is dir's acp.agents. No config.yaml is none; one that
// does not load is an error, never a quiet fall back to the registry.
func ConfiguredAgents(dir string) (map[string][]string, error) {
	paths, err := config.ResolvePaths(dir, "", "")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(paths.ConfigYAML); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// config.Load reads a file it cannot open as empty, which would mean
	// the registry's package: an unreadable file is an error first.
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the admitted project's own config path
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents: %w", err)
	}
	_ = f.Close()
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents from %s: %w", paths.ConfigYAML, err)
	}
	return res.Config.ACP.Agents, nil
}
