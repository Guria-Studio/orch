package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Moved from desktop/agents_test.go (F8.3.T2): the picker's tests, over the
// code that now runs on the host that serves the folder.

type AgentInfo = workspace.AgentInfo

func touch(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil { // #nosec G306 -- a fake CLI must be executable
		t.Fatal(err)
	}
}

// findCLI is the usage panel's binary lookup, shared with the agent picker:
// PATH first, then the well-known install dirs, only ever stat'ed.
func TestFindCLI(t *testing.T) {
	home, bin, system := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	SystemInstallDirs = []string{system}
	t.Cleanup(func() { SystemInstallDirs = nil }) // TestMain's
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(system, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(system, "opencode"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "muse"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "pi"), "not executable")
	if err := os.Chmod(filepath.Join(home, ".local", "bin", "pi"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ bin, path, kind string }{
		{"claude", filepath.Join(bin, "claude"), "PATH"},
		{"muse", filepath.Join(home, ".local", "bin", "muse"), "install dir"},
		{"opencode", filepath.Join(system, "opencode"), "install dir"},
		{"pi", "", ""},
		{"codex", "", ""},
	} {
		path, kind := findCLI(home, c.bin)
		if path != c.path || kind != c.kind {
			t.Errorf("findCLI(%s) = %q, %q; want %q, %q", c.bin, path, kind, c.path, c.kind)
		}
	}
}

func agentByID(list []AgentInfo, id string) (AgentInfo, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return AgentInfo{}, false
}

// The picker lists only the agents whose CLI is on this machine (the usage
// panel's detection) and the project's own acp.agents whose command is found;
// each says whether a chat can start it here and whether a terminal can run it.
func TestConnectedAgents(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")                 // binary on PATH
	touch(t, filepath.Join(bin, "npx"), "#!/bin/sh\n")                    // so the npx agents can start
	touch(t, filepath.Join(home, ".local", "bin", "muse"), "#!/bin/sh\n") // install dir only
	touch(t, filepath.Join(home, ".gemini", "oauth_creds.json"), "{}")    // config only
	touch(t, filepath.Join(bin, "mytool"), "#!/bin/sh\n")                 // a configured agent's command
	configured := map[string][]string{"mine": {"mytool", "acp"}, "ghost": {"not-installed"}}
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}

	got := connectedAgents(home, configured, reg)
	var ids []string
	for _, a := range got {
		ids = append(ids, a.ID)
	}
	if want := "claude-acp gemini muse-code mine"; strings.Join(ids, " ") != want {
		t.Fatalf("agents = %v, want %s", ids, want)
	}

	if a, _ := agentByID(got, "claude-acp"); a.Name != "Claude" || a.CLI != "claude" || a.Via != "PATH" || a.Launch != "npx" || a.ChatError != "" || !a.Terminal {
		t.Errorf("claude-acp = %+v", a)
	}
	// Set up but no binary: a chat can start it (npx), a terminal cannot.
	if a, _ := agentByID(got, "gemini"); a.Via != "config" || a.Terminal || a.ChatError != "" || a.Launch != "npx" {
		t.Errorf("gemini = %+v", a)
	}
	// Its binary is in ~/.local/bin, not on PATH: the terminal runs it by its
	// path, the ACP launch (which looks on PATH) says why it cannot.
	if a, _ := agentByID(got, "muse-code"); a.Name != "Muse" || !a.Terminal || a.ChatError == "" || a.Launch != "binary" {
		t.Errorf("muse-code = %+v", a)
	}
	if a, _ := agentByID(got, "mine"); a.Name != "mine" || a.Via != "acp.agents" || a.Launch != "acp.agents" || a.ChatError != "" || a.Terminal {
		t.Errorf("mine = %+v", a)
	}

	// No npx: the npx agents stay listed, with the reason a chat cannot start.
	if err := os.Remove(filepath.Join(bin, "npx")); err != nil {
		t.Fatal(err)
	}
	got = connectedAgents(home, nil, reg)
	if a, _ := agentByID(got, "claude-acp"); !strings.Contains(a.ChatError, "npx") || !a.Terminal {
		t.Errorf("claude-acp without npx = %+v", a)
	}
}

// A project's acp.agents entry for a known id keeps that agent's name and
// terminal, and is launched the way the config says.
func TestConnectedAgentsConfiguredKnownID(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "opencode"), "#!/bin/sh\n")
	reg, _ := acp.EmbeddedRegistry()
	got := connectedAgents(home, map[string][]string{"opencode": {"opencode", "acp"}}, reg)
	if len(got) != 1 {
		t.Fatalf("agents = %+v", got)
	}
	if a := got[0]; a.ID != "opencode" || a.Name != "OpenCode" || a.Launch != "acp.agents" || !a.Terminal || a.ChatError != "" {
		t.Errorf("opencode = %+v", a)
	}
}

// DESKTOP_FAKE_AUTH makes the test binary an ACP agent that is not logged in:
// it initializes and refuses session/new with ACP's authentication code.
func init() {
	if os.Getenv("DESKTOP_FAKE_AUTH") == "" {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil || m.ID == nil {
			continue
		}
		switch m.Method {
		case "initialize":
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{
				"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake", "version": "1.0"}}})
		case "session/new":
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID,
				"error": map[string]any{"code": -32000, "message": "Authentication required"}})
		}
	}
	os.Exit(0)
}

// hostProject is a folder Admit lets in, whose config.yaml names agents (id →
// command), and the Chats that serve it with a host environment of just PATH.
func hostProject(t *testing.T, agents map[string]string, path string) (root string, c *Chats) {
	t.Helper()
	root = chatTemp(t)
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	cfg := "acp:\n  agents:\n"
	for id, cmd := range agents {
		cfg += fmt.Sprintf("    %s: [%q]\n", id, cmd)
	}
	if len(agents) == 0 {
		cfg = ""
	}
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := func(context.Context) ([]string, []string, error) { return []string{root}, nil, nil }
	c = NewChats(ChatOptions{
		Admit: func(ctx context.Context, dir string) (*os.Root, error) { return Admit(ctx, roots, dir) },
		Env:   []string{"PATH=" + path},
		Home:  t.TempDir(),
	})
	t.Cleanup(c.Shutdown)
	return root, c
}

func wantParams(t *testing.T, err error, want map[string]string) {
	t.Helper()
	var coded *workspace.Coded
	if !errors.As(err, &coded) {
		t.Fatalf("error = %v, want a coded one", err)
	}
	for k, v := range want {
		if coded.Params[k] != v {
			t.Errorf("param %s = %q, want %q (%v)", k, coded.Params[k], v, coded.Params)
		}
	}
}

// A CLI on the host's PATH that refuses session/new with -32000 is not logged
// in: Open answers agent.not_logged_in naming the CLI's login command.
func TestChatsOpenNotLoggedIn(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	touch(t, filepath.Join(bin, "claude"), fmt.Sprintf("#!/bin/sh\nDESKTOP_FAKE_AUTH=1 exec %q\n", exe))
	root, c := hostProject(t, map[string]string{"claude-acp": "claude"}, bin)

	_, err = c.Open(context.Background(), root, "claude-acp", "")
	wantCode(t, err, "agent.not_logged_in")
	wantParams(t, err, map[string]string{"agent": "claude-acp", "command": "claude login"})
}

// An agent whose CLI is not on the host's PATH is agent.not_installed, whether
// the project names its command or the registry would run it with npx.
func TestChatsOpenNotInstalled(t *testing.T) {
	empty := t.TempDir()
	root, c := hostProject(t, map[string]string{"ghost": "no-such-cli"}, empty)

	for _, agent := range []string{"ghost", "claude-acp"} {
		_, err := c.Open(context.Background(), root, agent, "")
		wantCode(t, err, "agent.not_installed")
		wantParams(t, err, map[string]string{"agent": agent})
	}
}

// List answers for the host's PATH, not this process's: the fake CLIs on the
// host's PATH are listed, the ones only this process could find are not.
func TestChatsListAgentsOfThisHost(t *testing.T) {
	mine := t.TempDir()
	t.Setenv("PATH", mine)
	touch(t, filepath.Join(mine, "codex"), "#!/bin/sh\n") // on the Mac, not the host
	host := t.TempDir()
	touch(t, filepath.Join(host, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(host, "gemini"), "#!/bin/sh\n")
	root, c := hostProject(t, nil, host)

	got, err := c.List(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	// The fake CLIs of the host's PATH are found on it.
	for id, cli := range map[string]string{"claude-acp": "claude", "gemini": "gemini"} {
		if a, ok := agentByID(got, id); !ok || a.Via != "PATH" || !a.Terminal || a.CLI != cli {
			t.Errorf("%s = %+v, %v", id, a, ok)
		}
	}
	// codex is only on this process's PATH, never the host's.
	if a, ok := agentByID(got, "codex-acp"); ok {
		t.Errorf("codex-acp = %+v: found on the process's PATH, not the host's", a)
	}

	// A folder no one added is refused before anything is looked up.
	_, err = c.List(context.Background(), t.TempDir())
	wantCode(t, err, "files.not_added")
}
