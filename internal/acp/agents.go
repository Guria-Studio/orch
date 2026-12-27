package acp

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Registry is the ACP registry's agent list
// (https://agentclientprotocol.com/get-started/registry).
type Registry struct {
	Agents []RegistryAgent `json:"agents"`
}

// RegistryAgent is one agent of the registry and how to run it.
type RegistryAgent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Distribution struct {
		Npx *struct {
			Package string   `json:"package"`
			Args    []string `json:"args"`
		} `json:"npx"`
		Uvx *struct {
			Package string   `json:"package"`
			Args    []string `json:"args"`
		} `json:"uvx"`
		Binary map[string]struct {
			Cmd  string   `json:"cmd"`
			Args []string `json:"args"`
		} `json:"binary"`
	} `json:"distribution"`
}

// SplitSpec splits a route's cli_model, "<agent>[/<model>]", at its first
// slash: a model id may itself hold slashes (opencode/big-pickle).
func SplitSpec(spec string) (agent, model string) {
	agent, model, _ = strings.Cut(spec, "/")
	return agent, model
}

// Command is the argv that runs agent: the operator's own command from
// config (acp.agents), else the registry's npx or uvx package, else its
// binary's command name on PATH. lookPath is exec.LookPath outside tests.
func Command(agent string, configured map[string][]string, reg *Registry, lookPath func(string) (string, error)) ([]string, error) {
	if argv, ok := configured[agent]; ok {
		if len(argv) == 0 {
			return nil, Coded(ProblemCommandEmpty, "", "", fmt.Errorf("acp.agents.%s is empty: give the command that runs the agent, e.g. [\"opencode\", \"acp\"]", agent))
		}
		return argv, nil
	}
	if reg == nil {
		return nil, fmt.Errorf("acp agent %q is not in acp.agents and orch's ACP registry snapshot could not be read: add it to acp.agents in config.yaml", agent)
	}
	var known []string
	for _, a := range reg.Agents {
		known = append(known, a.ID)
		if a.ID != agent {
			continue
		}
		d := a.Distribution
		switch {
		case d.Npx != nil && d.Npx.Package != "":
			if _, err := lookPath("npx"); err != nil {
				return nil, Coded(ProblemProgramNotFound, "program", "npx", fmt.Errorf("acp agent %q runs with npx, which is not on PATH: install Node.js, or set acp.agents.%s", agent, agent))
			}
			return append([]string{"npx", "-y", d.Npx.Package}, d.Npx.Args...), nil
		case d.Uvx != nil && d.Uvx.Package != "":
			if _, err := lookPath("uvx"); err != nil {
				return nil, Coded(ProblemProgramNotFound, "program", "uvx", fmt.Errorf("acp agent %q runs with uvx, which is not on PATH: install uv, or set acp.agents.%s", agent, agent))
			}
			return append([]string{"uvx", d.Uvx.Package}, d.Uvx.Args...), nil
		}
		platforms := make([]string, 0, len(d.Binary))
		for p := range d.Binary {
			platforms = append(platforms, p)
		}
		sort.Strings(platforms)
		// This machine's entry, else the first: the same one every time.
		if _, ok := d.Binary[platformKey()]; ok {
			platforms = []string{platformKey()}
		}
		if len(platforms) > 0 {
			b := d.Binary[platforms[0]]
			name := filepath.Base(b.Cmd)
			if _, err := lookPath(name); err != nil {
				return nil, Coded(ProblemProgramNotFound, "program", name, fmt.Errorf("acp agent %q ships a binary, %s, which is not on PATH: install it, or set acp.agents.%s", agent, name, agent))
			}
			return append([]string{name}, b.Args...), nil
		}
		return nil, Coded(ProblemNoDistribution, "", "", fmt.Errorf("acp agent %q has no distribution orch can run: set acp.agents.%s", agent, agent))
	}
	sort.Strings(known)
	return nil, Coded(ProblemUnknownAgent, "", "", fmt.Errorf("acp agent %q is not in acp.agents nor orch's ACP registry snapshot (it lists %s): add its command to acp.agents in config.yaml", agent, strings.Join(known, ", ")))
}

// platformKey is this machine as the registry names it.
func platformKey() string {
	arch := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[runtime.GOARCH]
	return runtime.GOOS + "-" + cmp.Or(arch, runtime.GOARCH)
}

//go:embed registry.json
var registryJSON []byte

// EmbeddedRegistry is the ACP registry snapshot orch ships
// (internal/acp/registry.json, refreshed by scripts/update-acp-registry.sh
// before a release): orch makes no runtime call to the registry's CDN. An id
// it does not list goes in config.yaml's acp.agents.
func EmbeddedRegistry() (*Registry, error) {
	var reg Registry
	if err := json.Unmarshal(registryJSON, &reg); err != nil {
		return nil, fmt.Errorf("reading orch's ACP registry snapshot: %w", err)
	}
	return &reg, nil
}

// LookPath is exec.LookPath, for Command's callers.
var LookPath = exec.LookPath
