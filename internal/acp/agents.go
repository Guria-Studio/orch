package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RegistryURL is the official ACP registry (https://agentclientprotocol.com/get-started/registry).
const RegistryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

// registryTTL is how long a fetched registry is reused before fetching again.
const registryTTL = 24 * time.Hour

// Registry is the ACP registry's agent list.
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
			return nil, fmt.Errorf("acp.agents.%s is empty: give the command that runs the agent, e.g. [\"opencode\", \"acp\"]", agent)
		}
		return argv, nil
	}
	if reg == nil {
		return nil, fmt.Errorf("acp agent %q is not in acp.agents and the ACP registry could not be read: add it to acp.agents in config.yaml", agent)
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
				return nil, fmt.Errorf("acp agent %q runs with npx, which is not on PATH: install Node.js, or set acp.agents.%s", agent, agent)
			}
			return append([]string{"npx", "-y", d.Npx.Package}, d.Npx.Args...), nil
		case d.Uvx != nil && d.Uvx.Package != "":
			if _, err := lookPath("uvx"); err != nil {
				return nil, fmt.Errorf("acp agent %q runs with uvx, which is not on PATH: install uv, or set acp.agents.%s", agent, agent)
			}
			return append([]string{"uvx", d.Uvx.Package}, d.Uvx.Args...), nil
		}
		for _, b := range d.Binary {
			name := filepath.Base(b.Cmd)
			if _, err := lookPath(name); err == nil {
				return append([]string{name}, b.Args...), nil
			}
			return nil, fmt.Errorf("acp agent %q ships a binary, %s, which is not on PATH: install it, or set acp.agents.%s", agent, name, agent)
		}
		return nil, fmt.Errorf("acp agent %q has no distribution orch can run: set acp.agents.%s", agent, agent)
	}
	sort.Strings(known)
	return nil, fmt.Errorf("acp agent %q is not in acp.agents nor the ACP registry (it lists %s)", agent, strings.Join(known, ", "))
}

// LoadRegistry is the registry from the cache under cacheDir when it is
// fresher than a day, else fetched and cached; a failed fetch falls back to
// an older cache.
func LoadRegistry(ctx context.Context, cacheDir string) (*Registry, error) {
	path := filepath.Join(cacheDir, "acp-registry.json")
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < registryTTL {
		if reg, err := readRegistry(path); err == nil {
			return reg, nil
		}
	}
	body, fetchErr := fetchRegistry(ctx)
	if fetchErr == nil {
		var reg Registry
		if err := json.Unmarshal(body, &reg); err == nil && len(reg.Agents) > 0 {
			if os.MkdirAll(cacheDir, 0o750) == nil {
				_ = os.WriteFile(path, body, 0o600)
			}
			return &reg, nil
		}
		fetchErr = errors.New("the registry's JSON lists no agents")
	}
	if reg, err := readRegistry(path); err == nil {
		return reg, nil
	}
	return nil, fmt.Errorf("reading the ACP registry: %w", fetchErr)
}

func readRegistry(path string) (*Registry, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- orch's own cache file
	if err != nil {
		return nil, err
	}
	var reg Registry
	if err := json.Unmarshal(b, &reg); err != nil {
		return nil, err
	}
	return &reg, nil
}

func fetchRegistry(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, RegistryURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", RegistryURL, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// LookPath is exec.LookPath, for Command's callers.
var LookPath = exec.LookPath
