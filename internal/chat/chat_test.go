package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
)

// TestMain lets the test binary play an ACP agent (CHAT_FAKE_AGENT set): each
// prompt streams "echo: <text>", asks to edit a file, and ends the turn by
// the answer: allowed → end_turn, rejected → refusal, cancelled → cancelled.
func TestMain(m *testing.M) {
	if os.Getenv("CHAT_FAKE_AGENT") != "" {
		fakeAgent()
		return
	}
	os.Exit(m.Run())
}

func fakeAgent() {
	if os.Getenv("CHAT_FAKE_STUBBORN") != "" {
		// An agent that ignores SIGTERM and outlives its stdin.
		signal.Ignore(syscall.SIGTERM)
		// Wait for a signal that never comes: unlike select{}, a pending
		// signal.Notify keeps the runtime from calling it a deadlock.
		hang := make(chan os.Signal, 1)
		signal.Notify(hang, syscall.SIGUSR1)
		defer func() { <-hang }()
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; _ = out.Encode(m) }
	update := func(u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
	}
	nextID := 100
	var servers []acp.MCPServer // session/new's, for the show bridge (show_test.go)
	// CHAT_FAKE_RICH plays claude-agent-acp's session state: a model
	// option, a mode option with grouped choices (CHAT_FAKE_MODES=option)
	// or only session/new's modes (=modes), an effort option that arrives
	// after session/new in a config_option_update and whose levels follow
	// the model, and the model named in _meta.
	rich := os.Getenv("CHAT_FAKE_RICH") != ""
	modesVia := os.Getenv("CHAT_FAKE_MODES")
	model, mode, effort := "a", "default", "low"
	effortSent := false
	options := func() []any {
		list := []any{map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": model,
			"options": []any{map[string]string{"value": "a", "name": "Model A"}, map[string]string{"value": "b", "name": "Model B"}}}}
		if !rich {
			return list
		}
		if modesVia == "option" {
			list = append(list, map[string]any{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": mode,
				"options": []any{
					map[string]any{"group": "safe", "name": "Safe", "options": []any{map[string]string{"value": "default", "name": "Default"}, map[string]string{"value": "plan", "name": "Plan"}}},
					map[string]any{"group": "danger", "name": "Danger", "options": []any{map[string]string{"value": "bypassPermissions", "name": "Bypass"}}},
				}})
		}
		if effortSent {
			levels := []any{map[string]string{"value": "low", "name": "Low"}, map[string]string{"value": "high", "name": "High"}}
			if model == "b" {
				levels = append(levels, map[string]string{"value": "max", "name": "Max"})
			}
			list = append(list, map[string]any{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": effort, "options": levels})
		}
		return list
	}
	modes := map[string]any{"currentModeId": "default", "availableModes": []any{
		map[string]string{"id": "default", "name": "Default"}, map[string]string{"id": "plan", "name": "Plan"}, map[string]string{"id": "bypassPermissions", "name": "Bypass"},
	}}
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params struct {
				Prompt    json.RawMessage `json:"prompt"`
				ConfigID  string          `json:"configId"`
				Value     string          `json:"value"`
				ModeID    string          `json:"modeId"`
				SessionID string          `json:"sessionId"`
				MCP       []acp.MCPServer `json:"mcpServers"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		commands := func(list []any) {
			update(map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": list})
		}
		switch m.Method {
		case "initialize":
			caps := map[string]any{"loadSession": os.Getenv("CHAT_FAKE_NO_LOAD") == ""}
			if os.Getenv("CHAT_FAKE_IMAGES") != "" {
				caps["promptCapabilities"] = map[string]bool{"image": true, "embeddedContext": true}
			}
			reply(map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake", "version": "1.0"}, "agentCapabilities": caps})
		case "session/new":
			servers = m.Params.MCP
			res := map[string]any{"sessionId": "s1", "configOptions": options()}
			if rich {
				res["modes"] = modes
				res["_meta"] = map[string]any{"_claude/model": "Model A (1M)"}
			}
			reply(res)
			if rich {
				// The effort option is absent at open and comes later.
				effortSent = true
				update(map[string]any{"sessionUpdate": "config_option_update", "configOptions": options()})
			}
			if os.Getenv("CHAT_FAKE_COMMANDS") != "" {
				// After session/new, as agents send it.
				commands([]any{
					map[string]any{"name": "web", "description": "Search the web", "input": map[string]string{"hint": "query"}},
					map[string]any{"name": "compact", "description": "Compact the session"},
				})
			}
		case "session/load":
			if os.Getenv("CHAT_FAKE_NO_LOAD") != "" {
				os.Exit(3) // the protocol forbids the call: fail whoever made it
			}
			// The history comes back first, as the protocol asks; a session
			// the agent does not know replays some of it and then fails.
			update(map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]string{"type": "text", "text": "earlier question"}})
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "earlier answer"}})
			update(map[string]any{"sessionUpdate": "usage_update", "used": 700, "size": 200000})
			if m.Params.SessionID != "known" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32002, "message": "no session " + m.Params.SessionID}})
				continue
			}
			reply(nil)
		case "session/set_config_option":
			switch m.Params.ConfigID {
			case "model":
				model = m.Params.Value
				if effort == "max" && model != "b" {
					effort = "high"
				}
			case "effort":
				effort = m.Params.Value
			case "mode":
				if modesVia != "option" {
					send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32602, "message": "no mode option"}})
					continue
				}
				mode = m.Params.Value
			}
			// The whole new list, as claude-agent-acp answers.
			reply(map[string]any{"configOptions": options()})
		case "session/set_mode":
			if modesVia != "modes" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
				continue
			}
			mode = m.Params.ModeID
			reply(map[string]any{})
		case "session/prompt":
			var blocks []struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(m.Params.Prompt, &blocks)
			text := ""
			if len(blocks) > 0 {
				text = blocks[0].Text
			}
			switch text {
			case "replace commands":
				commands([]any{map[string]any{"name": "review", "description": "Review changes"}})
			case "drop commands":
				commands([]any{})
			case "usage":
				update(map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000,
					"cost": map[string]any{"amount": 0.5, "currency": "USD"}, "_meta": map[string]any{"_claude/model": "Model B"}})
			}
			if id, ok := strings.CutPrefix(text, "mode:"); ok {
				mode = id
				update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": id})
			}
			if fakeShow(text, servers, update, in) {
				reply(map[string]any{"stopReason": "end_turn"})
				continue
			}
			if os.Getenv("CHAT_FAKE_ECHO_PROMPT") != "" {
				text = string(m.Params.Prompt) // the prompt as it arrived
			}
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "echo: " + text}})
			if text == "late permission" {
				// Ask only once the client has cancelled: the request
				// reaches it after Cancel released what was pending.
				for in.Scan() {
					var n struct {
						Method string `json:"method"`
					}
					if json.Unmarshal(in.Bytes(), &n) == nil && n.Method == "session/cancel" {
						break
					}
				}
			}
			nextID++
			send(map[string]any{"id": nextID, "method": "session/request_permission", "params": map[string]any{
				"sessionId": "s1", "toolCall": map[string]string{"toolCallId": "t1", "title": "Edit note.txt"},
				"options": []any{
					map[string]string{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
					map[string]string{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
					map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"},
				}}})
			stop := ""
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
				if json.Unmarshal(in.Bytes(), &r) != nil || r.ID != nextID {
					continue // session/cancel arrives first; the answer follows
				}
				switch {
				case r.Result.Outcome.Outcome == "cancelled":
					stop = "cancelled"
				case r.Result.Outcome.OptionID == "yes" || r.Result.Outcome.OptionID == "always":
					stop = "end_turn"
				default:
					stop = "refusal"
				}
				break
			}
			if stop == "" {
				return // stdin closed before the answer: the client is gone
			}
			reply(map[string]any{"stopReason": stop})
		}
	}
}

type recorder chan Event

func (r recorder) emit(e Event) { r <- e }

// next is the next event of kind, skipping others; it fails after 10 s.
func (r recorder) next(t *testing.T, kind string) Event {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e := <-r:
			if e.Kind == kind {
				return e
			}
		case <-deadline:
			t.Fatalf("no %s event", kind)
		}
	}
}

func open(t *testing.T, env ...string) (*Session, recorder) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rec := make(recorder, 64)
	s, err := Open(context.Background(), Options{
		Argv: []string{exe}, Dir: t.TempDir(), Env: append(append(os.Environ(), "CHAT_FAKE_AGENT=1"), env...),
		Client: "orch-test", Version: "0", Emit: rec.emit,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, rec
}

// A conversation: the person's choice on each permission card decides the
// turn, turns follow one another in one session, and the session's options
// are there for the model picker.
func TestConversation(t *testing.T) {
	s, rec := open(t)
	if name, _ := s.Agent(); name != "fake" {
		t.Errorf("agent = %q", name)
	}
	if opts := s.ConfigOptions(); len(opts) != 1 || opts[0].Category != "model" {
		t.Errorf("config options = %+v", opts)
	}
	if err := s.SetOption(context.Background(), "model", "b"); err != nil {
		t.Errorf("SetOption: %v", err)
	}
	if err := s.SetOption(context.Background(), "model", "z"); err == nil {
		t.Error("SetOption accepted a model the agent does not offer")
	}

	for _, c := range []struct{ option, stop string }{
		{"yes", "end_turn"},
		{"no", "refusal"},
		{"always", "end_turn"}, // a person may grant allow_always; the bridge never does
	} {
		if err := s.Send("hello " + c.option); err != nil {
			t.Fatal(err)
		}
		if u := rec.next(t, KindUpdate); !strings.Contains(string(u.Update), "echo: hello "+c.option) {
			t.Errorf("update = %s", u.Update)
		}
		p := rec.next(t, KindPermission)
		if p.Permission == nil || len(p.Permission.Options) != 3 || !strings.Contains(string(p.Permission.ToolCall), "note.txt") {
			t.Fatalf("permission = %+v", p.Permission)
		}
		if err := s.Answer(p.Permission.ID, c.option); err != nil {
			t.Fatal(err)
		}
		if d := rec.next(t, KindPermissionDone); d.Permission.ID != p.Permission.ID || d.Choice != c.option {
			t.Errorf("permission done = %+v", d)
		}
		if e := rec.next(t, KindTurnEnd); e.StopReason != c.stop || e.Error != "" {
			t.Errorf("%s: turn end = %+v, want %s", c.option, e, c.stop)
		}
	}
}

// One turn at a time, and an answer must name a pending request and one of
// its options.
func TestSendAndAnswerAreChecked(t *testing.T) {
	s, rec := open(t)
	if err := s.Send("first"); err != nil {
		t.Fatal(err)
	}
	p := rec.next(t, KindPermission)
	if err := s.Send("second"); !errors.Is(err, ErrBusy) {
		t.Errorf("Send during a turn: %v, want ErrBusy", err)
	}
	if err := s.Answer("nope", "yes"); err == nil {
		t.Error("Answer accepted an unknown request")
	}
	if err := s.Answer(p.Permission.ID, "maybe"); err == nil {
		t.Error("Answer accepted an option the agent did not offer")
	}
	if err := s.Answer(p.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if e := rec.next(t, KindTurnEnd); e.StopReason != "end_turn" {
		t.Errorf("turn end = %+v", e)
	}
	if err := s.Send("third"); err != nil {
		t.Errorf("Send after the turn ended: %v", err)
	}
}

// Cancel stops the turn and, as the protocol asks, answers the agent's
// pending permission request with cancelled.
func TestCancelAnswersPendingPermissions(t *testing.T) {
	s, rec := open(t)
	if err := s.Send("go"); err != nil {
		t.Fatal(err)
	}
	p := rec.next(t, KindPermission)
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	if d := rec.next(t, KindPermissionDone); d.Permission.ID != p.Permission.ID || d.Choice != "" {
		t.Errorf("permission done = %+v, want cancelled", d)
	}
	if e := rec.next(t, KindTurnEnd); e.StopReason != "cancelled" {
		t.Errorf("turn end = %+v, want cancelled", e)
	}
}

// Close with a card still open releases it and ends the turn with an error,
// instead of leaving the agent waiting.
func TestCloseEndsTheTurn(t *testing.T) {
	s, rec := open(t)
	if err := s.Send("go"); err != nil {
		t.Fatal(err)
	}
	rec.next(t, KindPermission)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	rec.next(t, KindPermissionDone)
	if e := rec.next(t, KindTurnEnd); e.Error == "" && e.StopReason != "cancelled" {
		t.Errorf("turn end = %+v, want an error or cancelled", e)
	}
	if err := s.Send("again"); err == nil {
		t.Error("Send after Close succeeded")
	}
}

// Review of #643: a permission request the agent sends after the client
// cancelled must be answered cancelled too, not left pending with the turn
// waiting on it.
func TestCancelAnswersALateRequest(t *testing.T) {
	s, rec := open(t)
	if err := s.Send("late permission"); err != nil {
		t.Fatal(err)
	}
	rec.next(t, KindUpdate) // the turn is under way
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	if e := rec.next(t, KindTurnEnd); e.StopReason != "cancelled" {
		t.Errorf("turn end = %+v, want cancelled", e)
	}
	if err := s.Send("next"); err != nil {
		t.Fatalf("Send after a cancelled turn: %v", err)
	}
	p := rec.next(t, KindPermission) // a new turn asks again
	if err := s.Answer(p.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if e := rec.next(t, KindTurnEnd); e.StopReason != "end_turn" {
		t.Errorf("turn after cancel = %+v, want end_turn", e)
	}
}

// Review of #643: Close must not hang on an agent that ignores SIGTERM; after
// the grace period it kills it.
func TestCloseKillsAStubbornAgent(t *testing.T) {
	defer func(g time.Duration) { closeGrace = g }(closeGrace)
	closeGrace = 100 * time.Millisecond
	s, _ := open(t, "CHAT_FAKE_STUBBORN=1")
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Close hung on an agent that ignores SIGTERM")
	}
}

// finish answers the turn's permission request and waits for its end.
func finish(t *testing.T, s *Session, rec recorder) {
	t.Helper()
	p := rec.next(t, KindPermission)
	if err := s.Answer(p.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if e := rec.next(t, KindTurnEnd); e.StopReason != "end_turn" {
		t.Fatalf("turn end = %+v", e)
	}
}

// waitCommands polls Commands until it has n entries.
func waitCommands(t *testing.T, s *Session, n int) []acp.AvailableCommand {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c := s.Commands()
		if len(c) == n {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("commands = %+v, want %d", c, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The capabilities come from initialize: an agent that sends no
// promptCapabilities takes text and resource links only.
func TestCapabilities(t *testing.T) {
	plain, _ := open(t)
	if c := plain.Capabilities(); c != (Capabilities{LoadSession: true}) {
		t.Errorf("plain agent = %+v", c)
	}
	rich, _ := open(t, "CHAT_FAKE_IMAGES=1")
	if c := rich.Capabilities(); c != (Capabilities{Image: true, EmbeddedContext: true, LoadSession: true}) {
		t.Errorf("agent with images = %+v", c)
	}
}

// The session keeps the agent's latest command list: each update replaces
// it, an empty one empties it; the updates still reach the view raw.
func TestCommandsFollowTheAgent(t *testing.T) {
	none, _ := open(t)
	if c := none.Commands(); len(c) != 0 {
		t.Errorf("an agent that sent no commands has %+v", c)
	}

	s, rec := open(t, "CHAT_FAKE_COMMANDS=1")
	c := waitCommands(t, s, 2)
	if c[0].Name != "web" || c[0].Input == nil || c[0].Input.Hint != "query" || c[1].Name != "compact" || c[1].Input != nil {
		t.Errorf("commands = %+v", c)
	}
	if u := rec.next(t, KindUpdate); !strings.Contains(string(u.Update), "available_commands_update") {
		t.Errorf("first update = %s", u.Update)
	}
	c[0].Name = "mutated" // a copy: the caller cannot change the session's list
	if s.Commands()[0].Name != "web" {
		t.Error("Commands returned the session's own slice")
	}

	if err := s.Send("replace commands"); err != nil {
		t.Fatal(err)
	}
	finish(t, s, rec)
	if c := waitCommands(t, s, 1); c[0].Name != "review" {
		t.Errorf("after the second update = %+v", c)
	}
	if err := s.Send("drop commands"); err != nil {
		t.Fatal(err)
	}
	finish(t, s, rec)
	if c := waitCommands(t, s, 0); c == nil {
		t.Error("an empty update gave nil, want an empty list")
	}
}

// SendBlocks puts each block on the wire in its kind's shape, in order.
func TestSendBlocksJSON(t *testing.T) {
	s, rec := open(t, "CHAT_FAKE_IMAGES=1", "CHAT_FAKE_ECHO_PROMPT=1")
	err := s.SendBlocks([]acp.ContentBlock{
		acp.TextBlock("look at "),
		acp.ResourceLinkBlock("file:///p/a%20b.go", "a b.go", ""),
		acp.ImageBlock("image/png", "iVBORw0KGgo="),
	})
	if err != nil {
		t.Fatal(err)
	}
	u := rec.next(t, KindUpdate)
	var got struct {
		Update struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(u.Update, &got); err != nil {
		t.Fatal(err)
	}
	want := `echo: [{"type":"text","text":"look at "},{"type":"resource_link","uri":"file:///p/a%20b.go","name":"a b.go"},{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="}]`
	if got.Update.Content.Text != want {
		t.Errorf("the agent received\n %s\nwant\n %s", got.Update.Content.Text, want)
	}
	finish(t, s, rec)

	// Send is a single text block, as before.
	if err := s.Send("plain"); err != nil {
		t.Fatal(err)
	}
	if u := rec.next(t, KindUpdate); !strings.Contains(string(u.Update), `[{\"type\":\"text\",\"text\":\"plain\"}]`) {
		t.Errorf("Send's prompt = %s", u.Update)
	}
	finish(t, s, rec)
}

// An image goes only to an agent that said it takes images; an empty prompt
// goes nowhere. Neither starts a turn.
func TestSendBlocksIsGated(t *testing.T) {
	s, rec := open(t)
	if err := s.SendBlocks([]acp.ContentBlock{acp.TextBlock("see"), acp.ImageBlock("image/png", "iVBORw0KGgo=")}); err == nil || !strings.Contains(err.Error(), "does not accept images") {
		t.Errorf("an image to an agent without the capability: %v", err)
	}
	if err := s.SendBlocks(nil); err == nil {
		t.Error("an empty prompt was sent")
	}
	if err := s.SendBlocks([]acp.ContentBlock{{Type: "audio"}}); err == nil {
		t.Error("an unknown block kind was sent")
	}
	// No turn started: the next one is not busy.
	if err := s.Send("after"); err != nil {
		t.Fatalf("Send after refused blocks: %v", err)
	}
	finish(t, s, rec)
}

// TestRealAgent holds a two-turn conversation with a real agent, named by
// ORCH_CHAT_AGENT (a command line, e.g. "npx -y @agentclientprotocol/codex-acp@2.12.1"),
// answering each permission request with its allow_once option. It spends a
// few cents, so it is skipped unless asked for.
func TestRealAgent(t *testing.T) {
	cmdline := os.Getenv("ORCH_CHAT_AGENT")
	if cmdline == "" {
		t.Skip("set ORCH_CHAT_AGENT to run against a real agent")
	}
	dir := t.TempDir()
	rec := make(recorder, 4096)
	s, err := Open(context.Background(), Options{Argv: strings.Fields(cmdline), Dir: dir, Client: "orch-test", Version: "0", Emit: rec.emit})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	name, version := s.Agent()
	t.Logf("agent %s %s", name, version)
	for _, prompt := range []string{
		"Create a file named note.txt containing the word hello. Then reply with exactly: DONE",
		"What word is in note.txt? Reply with only that word.",
	} {
		if err := s.Send(prompt); err != nil {
			t.Fatal(err)
		}
		kinds := map[string]int{}
	turn:
		for {
			select {
			case e := <-rec:
				kinds[e.Kind]++
				switch e.Kind {
				case KindPermission:
					t.Logf("permission: %s", e.Permission.ToolCall)
					if id := acp.AllowOnce(acp.PermissionRequest{Options: e.Permission.Options}); id != "" {
						if err := s.Answer(e.Permission.ID, id); err != nil {
							t.Error(err)
						}
					}
				case KindTurnEnd:
					t.Logf("turn end: %s %s; events %v", e.StopReason, e.Error, kinds)
					if e.StopReason != "end_turn" {
						t.Errorf("stop = %q, %q", e.StopReason, e.Error)
					}
					break turn
				}
			case <-time.After(4 * time.Minute):
				t.Fatal("the turn did not end")
			}
		}
	}
	if b, err := os.ReadFile(dir + "/note.txt"); /* #nosec G304 -- the test's temp dir */ err != nil || !strings.Contains(string(b), "hello") {
		t.Errorf("note.txt = %q, %v", b, err)
	}
}

// Busy is true from Send until the turn's end.
func TestBusy(t *testing.T) {
	s, rec := open(t)
	if s.Busy() {
		t.Error("Busy before any turn")
	}
	if err := s.Send("go"); err != nil {
		t.Fatal(err)
	}
	p := rec.next(t, KindPermission)
	if !s.Busy() {
		t.Error("not Busy while a permission card waits")
	}
	if err := s.Answer(p.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	rec.next(t, KindTurnEnd)
	if s.Busy() {
		t.Error("Busy after the turn ended")
	}
}
