package local

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/acp"
)

// installFakeOrch puts an executable at <home>/.orch/bin/current/orch.
func installFakeOrch(t *testing.T, home string) string {
	t.Helper()
	dir := CurrentDir(home)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "orch")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { // #nosec G306 -- a test executable
		t.Fatal(err)
	}
	return bin
}

func TestDaemonHostGivesTheAgentTheInstalledOrch(t *testing.T) {
	home := t.TempDir()
	want := installFakeOrch(t, home)
	folder := filepath.Join(t.TempDir(), "app")

	got := NewChats(ChatOptions{Home: home}).mcpServers(folder)
	if len(got) != 1 {
		t.Fatalf("mcpServers = %+v, want one entry", got)
	}
	s := got[0]
	if s.Name != "orch" || s.Command != want || s.Command != filepath.Join(home, ".orch", "bin", "current", "orch") {
		t.Errorf("entry = %q %q, want orch %q", s.Name, s.Command, want)
	}
	if len(s.Args) != 1 || s.Args[0] != "mcp" {
		t.Errorf("args = %v, want [mcp]", s.Args)
	}
	// No secrets beyond what the session already has: the one variable is
	// the project's path.
	if len(s.Env) != 1 || s.Env[0].Name != "ORCH_PROJECT_ROOT" || s.Env[0].Value != folder {
		t.Errorf("env = %+v, want only ORCH_PROJECT_ROOT=%s", s.Env, folder)
	}
}

func TestNoInstalledOrchMeansNoOrchTools(t *testing.T) {
	if got := NewChats(ChatOptions{Home: t.TempDir()}).mcpServers("/x"); got != nil {
		t.Errorf("nothing installed: mcpServers = %+v, want none", got)
	}
	if got := NewChats(ChatOptions{}).mcpServers("/x"); got != nil {
		t.Errorf("no home: mcpServers = %+v, want none", got)
	}
}

func TestMacHostKeepsItsOwnOrch(t *testing.T) {
	home := t.TempDir()
	installFakeOrch(t, home) // present, but the Mac's own wins
	mac := func(dir string) []acp.MCPServer {
		return []acp.MCPServer{{Name: "orch", Command: "/opt/mac/orch", Args: []string{"mcp"},
			Env: []acp.EnvVar{{Name: "ORCH_PROJECT_ROOT", Value: dir}}}}
	}
	got := NewChats(ChatOptions{Home: home, MCP: mac}).mcpServers("/proj")
	if len(got) != 1 || got[0].Command != "/opt/mac/orch" || got[0].Env[0].Value != "/proj" {
		t.Errorf("mcpServers = %+v, want the Mac's orch", got)
	}
}

func TestOrchMCPListsTheProjectsTasks(t *testing.T) {
	if testing.Short() {
		t.Skip("builds orch")
	}
	_, file, _, _ := runtime.Caller(0)
	repo := filepath.Join(filepath.Dir(file), "..", "..", "..") // internal/workspace/local → root

	home := t.TempDir()
	dir := CurrentDir(home)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(dir, "orch"), "./cmd/orch") // #nosec G204 -- fixed argv
	build.Dir = repo
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/orch: %v\n%s", err, out)
	}

	project := filepath.Join(t.TempDir(), "proj")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(repo, "testdata", "parity-project"))); err != nil {
		t.Fatal(err)
	}

	servers := NewChats(ChatOptions{Home: home}).mcpServers(project)
	if len(servers) != 1 {
		t.Fatalf("mcpServers = %+v", servers)
	}
	s := servers[0]
	cmd := exec.Command(s.Command, s.Args...) // #nosec G204 -- the entry under test, by argv
	cmd.Env = os.Environ()
	for _, e := range s.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil).
		Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect to orch mcp: %v", err)
	}
	defer func() { _ = cs.Close() }()

	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "orch_list_tasks", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("orch_list_tasks: %v %+v", err, res)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	for _, id := range []string{"F0.T1", "F1.T1"} {
		if !strings.Contains(string(raw), id) {
			t.Errorf("task list lacks %s: %s", id, raw)
		}
	}
}
