package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain lets the test binary play an ACP agent: with ACP_FAKE_AGENT set
// it answers on stdin/stdout like one, scripted from what real agents send
// (codex-acp 2.12.1's initialize and session/new, the spec's prompt turn).
func TestMain(m *testing.M) {
	if os.Getenv("ACP_FAKE_AGENT") != "" {
		fakeAgent()
		return
	}
	os.Exit(m.Run())
}

func fakeAgent() {
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; _ = out.Encode(m) }
	model := "model-a"
	nextID := 100
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params map[string]any   `json:"params"`
			Result json.RawMessage  `json:"result"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake-agent", "version": "0.0.1"},
				"agentCapabilities": map[string]any{"mcpCapabilities": map[string]bool{"http": true}}})
		case "session/new":
			if cwd, _ := m.Params["cwd"].(string); strings.HasPrefix(filepath.Base(cwd), "auth-") {
				code := -32000
				if filepath.Base(cwd) == "auth-other" {
					code = -32603
				}
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": code, "message": "authentication required"}})
				continue
			}
			fmt.Fprintf(os.Stderr, "session cwd: %v\n", m.Params["cwd"])
			servers, _ := m.Params["mcpServers"].([]any)
			fmt.Fprintf(os.Stderr, "mcp servers: %d\n", len(servers))
			if len(servers) > 0 {
				s, _ := servers[0].(map[string]any)
				fmt.Fprintf(os.Stderr, "mcp[0]: %v %v\n", s["name"], s["command"])
			}
			reply(map[string]any{"sessionId": "sess_1", "configOptions": []any{
				map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": model,
					"options": []any{map[string]string{"value": "model-a"}, map[string]string{"value": "model-b"}}},
			}})
		case "session/set_config_option":
			if m.Params["configId"] == "model" {
				model, _ = m.Params["value"].(string)
			}
			// The whole new list, as claude-agent-acp answers: picking a
			// model brings its effort levels.
			reply(map[string]any{"configOptions": []any{
				map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": model,
					"options": []any{map[string]string{"value": "model-a"}, map[string]string{"value": "model-b"}}},
				map[string]any{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": "high",
					"options": []any{map[string]string{"value": "low"}, map[string]string{"value": "high"}}},
			}})
		case "session/set_mode":
			if m.Params["modeId"] != "plan" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32602, "message": "no such mode"}})
				continue
			}
			reply(map[string]any{})
		case "session/prompt":
			if p, _ := m.Params["prompt"].([]any); len(p) > 0 {
				if b, _ := p[0].(map[string]any); b["text"] == "bad permission" {
					// Params that are not a permission request: the client
					// must answer with invalid params, not decide anything.
					nextID++
					send(map[string]any{"id": nextID, "method": "session/request_permission", "params": "not an object"})
					code := 0
					for in.Scan() {
						var r struct {
							ID    int `json:"id"`
							Error *struct {
								Code int `json:"code"`
							} `json:"error"`
						}
						if json.Unmarshal(in.Bytes(), &r) == nil && r.ID == nextID {
							if r.Error != nil {
								code = r.Error.Code
							}
							break
						}
					}
					stop := "refusal"
					if code == -32602 {
						stop = "end_turn"
					}
					reply(map[string]any{"stopReason": stop})
					continue
				}
				if b, _ := p[0].(map[string]any); b["text"] == "wait for cancel" {
					// Say the turn is under way, so the client knows when
					// a cancel can reach it.
					send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "sess_1",
						"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "waiting"}}}})
					for in.Scan() {
						var n struct {
							Method string `json:"method"`
						}
						if json.Unmarshal(in.Bytes(), &n) == nil && n.Method == "session/cancel" {
							break
						}
					}
					reply(map[string]any{"stopReason": "cancelled"})
					continue
				}
			}
			send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "sess_1",
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Hello from " + model + ". "}}}})
			// Ask permission; the client's answer decides the stop reason.
			nextID++
			send(map[string]any{"id": nextID, "method": "session/request_permission", "params": map[string]any{
				"sessionId": "sess_1", "toolCall": map[string]string{"toolCallId": "t1", "title": "Edit note.txt"},
				"options": []any{
					map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					map[string]string{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
				}}})
			var allowed bool
			for in.Scan() {
				var r struct {
					ID     int `json:"id"`
					Result struct {
						Outcome struct {
							Outcome  string `json:"outcome"`
							OptionID string `json:"optionId"`
						} `json:"outcome"`
					} `json:"result"`
				}
				if json.Unmarshal(in.Bytes(), &r) == nil && r.ID == nextID {
					allowed = r.Result.Outcome.OptionID == "yes"
					break
				}
			}
			send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "sess_1",
				"update": map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000,
					"cost": map[string]any{"amount": 0.0123, "currency": "USD"}}}})
			stop := "end_turn"
			if !allowed {
				stop = "refusal"
			}
			reply(map[string]any{"stopReason": stop})
		default:
			if m.ID != nil && m.Method != "" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown"}})
			}
		}
	}
}

func startFake(t *testing.T) (*Client, *syncWriter) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stderr := &syncWriter{b: &strings.Builder{}}
	c, err := Start(context.Background(), StartOptions{Argv: []string{exe}, Dir: t.TempDir(), Env: append(os.Environ(), "ACP_FAKE_AGENT=1"), Stderr: stderr})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, stderr
}

type syncWriter struct {
	mu sync.Mutex
	b  *strings.Builder
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// String reads what was written so far, under the same lock: the agent's
// process writes from its own goroutine.
func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

func TestPromptTurnEndToEnd(t *testing.T) {
	c, stderr := startFake(t)
	var mu sync.Mutex
	var text strings.Builder
	var cost float64
	c.OnUpdate(func(raw json.RawMessage) {
		var u Update
		if json.Unmarshal(raw, &u) != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		text.WriteString(u.Text())
		if u.Update.Cost != nil {
			cost = u.Update.Cost.Amount
		}
	})
	c.OnPermission(AllowOnce)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	info, err := c.Initialize(ctx, "orch", "test")
	if err != nil || info.AgentInfo.Name != "fake-agent" {
		t.Fatalf("Initialize = %+v, %v", info, err)
	}
	s, err := c.NewSession(ctx, t.TempDir(), []MCPServer{{Name: "orch", Command: "orch", Args: []string{"mcp"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetOption(ctx, s, "model", "model-z"); err == nil || !strings.Contains(err.Error(), "model-a, model-b") {
		t.Errorf("an unoffered model: err = %v, want the choices listed", err)
	}
	if _, err := c.SetOption(ctx, s, "model", "model-b"); err != nil {
		t.Fatal(err)
	}
	stop, err := c.Prompt(ctx, s.ID, "say hello")
	if err != nil || stop != "end_turn" {
		t.Fatalf("Prompt = %q, %v; want end_turn (permission allowed)", stop, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if text.String() != "Hello from model-b. " || cost != 0.0123 {
		t.Errorf("text %q, cost %v", text.String(), cost)
	}
	if !strings.Contains(stderr.String(), "mcp[0]: orch orch") {
		t.Errorf("the agent did not get orch's MCP server: %q", stderr.String())
	}
}

// With nobody to ask, a permission request with no allow option is
// cancelled, and the agent's turn reports it.
func TestPermissionDeniedWithoutAHandler(t *testing.T) {
	c, _ := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, "orch", "test"); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if stop, err := c.Prompt(ctx, s.ID, "say hello"); err != nil || stop != "refusal" {
		t.Errorf("Prompt = %q, %v; want refusal", stop, err)
	}
}

// An agent that exits mid-call fails the call instead of hanging it.
func TestAgentThatDiesFailsPendingCalls(t *testing.T) {
	c, err := Start(context.Background(), StartOptions{Argv: []string{"sh", "-c", "read line; exit 3"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, "orch", "test"); err == nil || ctx.Err() != nil {
		t.Errorf("Initialize = %v (ctx %v), want an error before the deadline", err, ctx.Err())
	}
}

// TestRealAgent runs one short prompt on a real ACP agent, named by
// ORCH_ACP_AGENT (a command line, e.g. "npx -y @agentclientprotocol/codex-acp@2.12.1")
// and optionally ORCH_ACP_MODEL. It spends a few cents, so it is skipped
// unless asked for.
func TestRealAgent(t *testing.T) {
	cmdline := os.Getenv("ORCH_ACP_AGENT")
	if cmdline == "" {
		t.Skip("set ORCH_ACP_AGENT to run against a real agent")
	}
	dir := t.TempDir()
	stderr := &syncWriter{b: &strings.Builder{}}
	c, err := Start(context.Background(), StartOptions{Argv: strings.Fields(cmdline), Dir: dir, Stderr: stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	var mu sync.Mutex
	var text strings.Builder
	kinds := map[string]int{}
	c.OnUpdate(func(raw json.RawMessage) {
		var u Update
		if json.Unmarshal(raw, &u) == nil {
			mu.Lock()
			text.WriteString(u.Text())
			kinds[u.Update.Kind]++
			mu.Unlock()
		}
	})
	c.OnPermission(AllowOnce)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	info, err := c.Initialize(ctx, "orch", "test")
	if err != nil {
		t.Fatalf("%v\nstderr: %s", err, stderr.String())
	}
	s, err := c.NewSession(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := os.Getenv("ORCH_ACP_MODEL"); m != "" {
		if _, err := c.SetOption(ctx, s, "model", m); err != nil {
			t.Fatal(err)
		}
	}
	stop, err := c.Prompt(ctx, s.ID, "Reply with exactly: OK")
	mu.Lock()
	defer mu.Unlock()
	t.Logf("agent %s %s · stop %q · updates %v · text %q", info.AgentInfo.Name, info.AgentInfo.Version, stop, kinds, text.String())
	if err != nil || stop != "end_turn" || !strings.Contains(text.String(), "OK") {
		t.Errorf("Prompt = %q, %v; text %q", stop, err, text.String())
	}
}

// Run writes the session's updates and a result line, and answers the
// agent's permission request itself.
func TestRunWritesATranscript(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := &syncWriter{b: &strings.Builder{}}
	stderr := &syncWriter{b: &strings.Builder{}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := Run(ctx, RunOptions{
		Argv: []string{exe}, Dir: t.TempDir(), Env: append(os.Environ(), "ACP_FAKE_AGENT=1"),
		Model: "model-b", Effort: "max", Prompt: "say hello",
		MCP: []MCPServer{{Name: "orch", Command: "orch", Args: []string{"mcp"}}},
		Out: out, Stderr: stderr, Client: "orch", Ver: "test",
	})
	if res.Error != "" || res.StopReason != "end_turn" || res.Text != "Hello from model-b. " || res.Cost != 0.0123 || res.Currency != "USD" {
		t.Fatalf("result = %+v", res)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var last Result
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Type != ResultType || last.SessionID != "sess_1" {
		t.Errorf("last line = %q", lines[len(lines)-1])
	}
	if !strings.Contains(out.String(), `"sessionUpdate":"agent_message_chunk"`) {
		t.Errorf("transcript lacks the updates: %q", out.String())
	}
	// The fake offers effort levels only once a model is set, and not
	// "max": the effort is read from the refreshed options, and one the
	// agent lacks is reported, not fatal.
	if !strings.Contains(stderr.String(), `effort "max" not applied`) || !strings.Contains(stderr.String(), "offers low, high") {
		t.Errorf("stderr = %q", stderr.String())
	}
	// A model the agent does not offer fails the run, with the choices.
	bad := Run(ctx, RunOptions{Argv: []string{exe}, Dir: t.TempDir(), Env: append(os.Environ(), "ACP_FAKE_AGENT=1"),
		Model: "model-z", Prompt: "x", Out: io.Discard, Client: "orch", Ver: "test"})
	if !strings.Contains(bad.Error, "model-a, model-b") {
		t.Errorf("bad model: %+v", bad)
	}
}

// Review of #642: with no allow_once on offer, the unattended answer is to
// cancel, never allow_always (a lasting grant nobody decided).
func TestAllowOnceNeverGrantsAlways(t *testing.T) {
	onlyAlways := PermissionRequest{Options: []PermissionOption{
		{OptionID: "always", Kind: "allow_always"},
		{OptionID: "no", Kind: "reject_once"},
	}}
	if got := AllowOnce(onlyAlways); got != "" {
		t.Errorf("AllowOnce = %q, want \"\" (cancel)", got)
	}
	both := PermissionRequest{Options: []PermissionOption{{OptionID: "always", Kind: "allow_always"}, {OptionID: "once", Kind: "allow_once"}}}
	if got := AllowOnce(both); got != "once" {
		t.Errorf("AllowOnce = %q, want once", got)
	}
}

// Cancel stops the session's turn: the agent answers the open prompt with
// stopReason "cancelled" (spec, prompt-turn).
func TestCancelEndsTheTurn(t *testing.T) {
	c, _ := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, "orch", "test"); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	c.OnUpdate(func(json.RawMessage) {
		select {
		case started <- struct{}{}:
		default:
		}
	})
	done := make(chan string, 1)
	go func() {
		stop, _ := c.Prompt(ctx, s.ID, "wait for cancel")
		done <- stop
	}()
	select {
	case <-started: // the agent is in the turn
	case <-ctx.Done():
		t.Fatal("the prompt never reached the agent")
	}
	if err := c.Cancel(s.ID); err != nil {
		t.Fatal(err)
	}
	if stop := <-done; stop != "cancelled" {
		t.Errorf("stop = %q, want cancelled", stop)
	}
}

// Cancelling Start's context stops the agent; a hung one does not block.
func TestStartContextStopsTheAgent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, err := Start(ctx, StartOptions{Argv: []string{"sleep", "60"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- c.Close() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the agent outlived its context")
	}
}

// Unreadable permission params get a JSON-RPC invalid-params error back
// (the fake agent ends its turn with end_turn only when it sees -32602).
func TestUnreadablePermissionRequestIsAnError(t *testing.T) {
	c, _ := startFake(t)
	c.OnPermission(AllowOnce)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, "orch", "test"); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if stop, err := c.Prompt(ctx, s.ID, "bad permission"); err != nil || stop != "end_turn" {
		t.Errorf("Prompt = %q, %v; want end_turn (the agent got -32602)", stop, err)
	}
}

func TestNewSessionAuthRequired(t *testing.T) {
	for _, tc := range []struct {
		dir  string
		auth bool
		code int
	}{{"auth-required", true, -32000}, {"auth-other", false, -32603}} {
		t.Run(tc.dir, func(t *testing.T) {
			c, _ := startFake(t)
			ctx := context.Background()
			if _, err := c.Initialize(ctx, "orch-test", "0"); err != nil {
				t.Fatal(err)
			}
			_, err := c.NewSession(ctx, filepath.Join(t.TempDir(), tc.dir), nil)
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := errors.Is(err, ErrAuthRequired); got != tc.auth {
				t.Fatalf("errors.Is(ErrAuthRequired) = %v, want %v (%v)", got, tc.auth, err)
			}
			var rpc *RPCError
			if !errors.As(err, &rpc) || rpc.Code != tc.code {
				t.Fatalf("code not exposed: %v", err)
			}
		})
	}
}

// The client's own -32000 (the agent's output ended) is not an auth request.
func TestAgentDeathIsNotAuthRequired(t *testing.T) {
	if (&RPCError{Code: -32000, local: true}).Is(ErrAuthRequired) {
		t.Fatal("a synthesized error matched ErrAuthRequired")
	}
}
