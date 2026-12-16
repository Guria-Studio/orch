package local_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F8.4.T1: @-mentions in a remote chat resolve on the server (arch 002, C11;
// FR-48). A loopback daemon holds the folder; the client sends blocks whose
// mention is a path relative to it, and the agent (this test binary, chat_test.go's
// fakeAgent, told to echo the prompt as it arrived) shows the file:// URI the
// server made: a server path. A mention that leaves the folder is refused
// before the agent sees anything.

// mentionWorld is a synced folder holding an agent config, src/main.go, a
// symlink out and a file outside it, and a conversation open in it.
type mentionWorld struct {
	dir, outside string
	secret       string
	conn         *wire.Conn
	agents       workspace.Agents
	id           string

	mu     sync.Mutex
	events []string
}

func newMentionWorld(t *testing.T) *mentionWorld {
	t.Helper()
	base := realTemp(t)
	w := &mentionWorld{
		dir:     filepath.Join(base, "project"),
		outside: filepath.Join(base, "outside.txt"),
		secret:  "CANARY-mention-7c2e-do-not-leak",
	}
	exe := testBinary(t)
	files := map[string]string{
		filepath.Join(w.dir, "src", "main.go"):               "package main\n",
		filepath.Join(w.dir, ".orchestrator", "config.yaml"): fmt.Sprintf("acp:\n  agents:\n    fake: [%q]\n", exe),
		w.outside: w.secret,
	}
	for p, content := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(w.outside, filepath.Join(w.dir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	home := realTemp(t)
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	// The daemon takes its environment as it is when it is built: the agent
	// it starts is this binary, echoing its prompt.
	t.Setenv("DESKTOP_FAKE_AGENT", "1")
	t.Setenv("DESKTOP_FAKE_ECHO_PROMPT", "1")
	d, err := daemon.New(daemon.Options{Home: home, Version: "v0.0.0-test", Logf: t.Logf,
		Foreign: func(context.Context) *workspace.Notice { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	t.Setenv("DESKTOP_FAKE_AGENT", "") // the test's own children are not agents
	t.Setenv("DESKTOP_FAKE_ECHO_PROMPT", "")

	conn := pipeClient(t, d)
	w.conn = conn
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := conn.Call(ctx, wire.MethodFoldersSync, map[string]any{"client": "mac-a", "folders": []string{w.dir}}, nil); err != nil {
		t.Fatalf("folders.sync: %v", err)
	}
	w.agents = remote.New(conn, "loopback").Agents()
	// The folder's own command, as the person allowed it on the Mac.
	opened, err := w.agents.Open(workspace.WithTrustedCommand(ctx, []string{exe}), w.dir, "fake", "")
	if err != nil {
		t.Fatalf("agents.open: %v", err)
	}
	w.id = opened.ID
	detach, err := w.agents.Attach(ctx, w.id, 0, func(c workspace.ChatChunk) {
		w.mu.Lock()
		w.events = append(w.events, string(c.Event.Update))
		w.mu.Unlock()
	})
	if err != nil {
		t.Fatalf("agents.attach: %v", err)
	}
	t.Cleanup(func() {
		detach()
		_ = w.agents.Close(context.Background(), w.id)
	})
	return w
}

// echoed waits for an agent message holding want and returns it.
func (w *mentionWorld) echoed(t *testing.T, want string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		w.mu.Lock()
		for _, e := range w.events {
			if strings.Contains(e, "echo: ") && strings.Contains(e, want) {
				w.mu.Unlock()
				return e
			}
		}
		w.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the agent never echoed %q; events: %q", want, w.events)
	return ""
}

func (w *mentionWorld) send(rel string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Over the bare wire: remote's Agents.SendBlocks is not filled in yet.
	return w.conn.Call(ctx, wire.MethodChatSendBlocks, map[string]any{"id": w.id, "blocks": []workspace.PromptBlock{
		{Kind: "text", Text: "LEAK-PROBE look at this"},
		{Kind: "resource_link", Path: rel},
	}}, nil)
}

func TestARemoteMentionCarriesTheServersPath(t *testing.T) {
	w := newMentionWorld(t)
	if err := w.send("src/main.go"); err != nil {
		t.Fatalf("SendBlocks(@src/main.go): %v", err)
	}
	want := "file://" + filepath.Join(w.dir, "src", "main.go")
	if got := w.echoed(t, want); !strings.Contains(got, `"name":"main.go"`) && !strings.Contains(got, `\"name\":\"main.go\"`) {
		t.Errorf("the agent's block = %s; want a link named main.go at %s", got, want)
	}
}

func TestARemoteMentionLeavingTheFolderIsRefused(t *testing.T) {
	w := newMentionWorld(t)
	for _, rel := range []string{
		"../outside.txt", // ..
		w.outside,        // absolute
		"link.txt",       // a symlink out
		"src/../../outside.txt",
	} {
		err := w.send(rel)
		if err == nil {
			t.Errorf("SendBlocks(@%s) = nil; want a refusal", rel)
			continue
		}
		if strings.Contains(err.Error(), w.secret) {
			t.Errorf("SendBlocks(@%s): the error carries the canary: %v", rel, err)
		}
	}
	// Nothing reached the agent: a good mention afterwards is the first
	// prompt it echoes, and no event names the probe, the outside file or
	// its secret.
	if err := w.send("src/main.go"); err != nil {
		t.Fatalf("SendBlocks(@src/main.go) after the refusals: %v", err)
	}
	w.echoed(t, "src/main.go")
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range w.events {
		if strings.Contains(e, w.secret) || strings.Contains(e, "outside.txt") || strings.Contains(e, "link.txt") {
			t.Errorf("the conversation carries a refused mention: %s", e)
		}
	}
}
