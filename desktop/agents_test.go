package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
)

// findCLI is the usage panel's binary lookup, shared with the agent picker:
// PATH first, then the well-known install dirs, only ever stat'ed.
func TestFindCLI(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "muse"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "pi"), "not executable")
	if err := os.Chmod(filepath.Join(home, ".local", "bin", "pi"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ bin, path, kind string }{
		{"claude", filepath.Join(bin, "claude"), "PATH"},
		{"muse", filepath.Join(home, ".local", "bin", "muse"), "install dir"},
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

// What a terminal runs for an agent: its CLI's binary by full path, no
// arguments; an unknown or uninstalled agent is refused.
func TestAgentTerminalArgv(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "agy"), "#!/bin/sh\n")

	for id, want := range map[string]string{
		"claude-acp":      filepath.Join(bin, "claude"),
		"claude":          filepath.Join(bin, "claude"),
		"antigravity-acp": filepath.Join(home, ".local", "bin", "agy"),
	} {
		argv, err := agentTerminalArgv(home, id)
		if err != nil || len(argv) != 1 || argv[0] != want {
			t.Errorf("agentTerminalArgv(%s) = %v, %v; want [%s]", id, argv, err, want)
		}
	}
	for _, id := range []string{"codex-acp", "no-such-agent", ""} {
		if argv, err := agentTerminalArgv(home, id); err == nil {
			t.Errorf("agentTerminalArgv(%q) = %v, want an error", id, argv)
		}
	}
}

// Start terminal: the agent's CLI runs on a pty in an added folder (a fake
// script here, never a real CLI); any other folder is refused.
func TestOpenAgentTerminal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\necho fake-claude-in-$(basename \"$PWD\")\n")
	dir := t.TempDir()
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(dir); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var out strings.Builder
	exited := make(chan struct{}, 1)
	terms := &Terminals{projects: p, emit: func(_ string, data any) {
		e := data.(TerminalEvent)
		if e.Exit {
			exited <- struct{}{}
			return
		}
		b, _ := base64.StdEncoding.DecodeString(e.Data)
		mu.Lock()
		out.Write(b)
		mu.Unlock()
	}}
	defer func() { _ = terms.ServiceShutdown() }()

	if _, err := terms.OpenAgent(t.TempDir(), "claude-acp", 80, 24); err == nil {
		t.Error("OpenAgent in a folder that was not added was accepted")
	}
	if _, err := terms.OpenAgent(dir, "codex-acp", 80, 24); err == nil {
		t.Error("OpenAgent for a CLI that is not installed was accepted")
	}
	if _, err := terms.OpenAgent(dir, "claude-acp", 80, 24); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the fake CLI never exited")
	}
	mu.Lock()
	got := out.String()
	mu.Unlock()
	if want := "fake-claude-in-" + filepath.Base(dir); !strings.Contains(got, want) {
		t.Errorf("output %q, want %q", got, want)
	}
}

// Settings → Agents lists the agents on this machine, with no folder: each
// with the CLI a terminal runs and what a chat runs, or why it cannot.
func TestInstalledAgents(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	touch(t, filepath.Join(bin, "npx"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "muse"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".pi", "agent", "auth.json"), "{}")
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}

	// (Only the seeded agents are checked: the absolute install dirs,
	// /opt/homebrew/bin and /usr/local/bin, can hold others on a dev Mac.)
	byID := map[string]InstalledAgent{}
	for _, a := range installedAgents(home, reg) {
		byID[a.ID] = a
	}
	for _, id := range []string{"claude-acp", "pi-acp", "muse-code"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("%s missing from %+v", id, byID)
		}
	}
	if _, ok := byID["antigravity-acp"]; ok {
		t.Errorf("antigravity-acp listed with nothing installed: %+v", byID["antigravity-acp"])
	}
	if a := byID["claude-acp"]; a.Name != "Claude" || a.CLI != "claude" || a.Command != "claude" || !a.Terminal || !a.Chat || !strings.HasPrefix(a.ChatCommand, "npx -y ") {
		t.Errorf("claude-acp = %+v", a)
	}
	// Set up but no binary: a chat, no terminal; the command is still named.
	if a := byID["pi-acp"]; a.Command != "pi" || a.Terminal || !a.Chat || a.ChatCommand == "" {
		t.Errorf("pi-acp = %+v", a)
	}
	// Its binary off PATH: a terminal, and the reason a chat cannot start.
	if a := byID["muse-code"]; a.Command != "muse" || !a.Terminal || a.Chat || a.ChatError == "" || a.ChatCommand != "" {
		t.Errorf("muse-code = %+v", a)
	}
}
