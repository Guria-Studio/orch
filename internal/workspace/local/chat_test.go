package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Moved from desktop/chat_test.go (F8.2.T2): the conversation tests of
// ChatService, over Chats. The test binary plays an ACP agent when
// DESKTOP_FAKE_AGENT is set (init, not TestMain: init_test.go has it): a
// model option a/b, and each prompt streams "echo: <text>", asks to edit a
// file and ends the turn by the answer.

func init() {
	if os.Getenv("DESKTOP_FAKE_AGENT") != "" {
		fakeAgent()
		os.Exit(0)
	}
}

func fakeAgent() {
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; _ = out.Encode(m) }
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params struct {
				Prompt json.RawMessage `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		var blocks []struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(m.Params.Prompt, &blocks)
		echo := ""
		if len(blocks) > 0 {
			echo = blocks[0].Text
		}
		if os.Getenv("DESKTOP_FAKE_ECHO_PROMPT") != "" {
			echo = string(m.Params.Prompt) // the prompt as it arrived
		}
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			if fifo := os.Getenv("DESKTOP_FAKE_HANG_INIT"); fifo != "" {
				// Never answer; tell the test (through a FIFO, if named) we
				// are here, and our pid.
				if fifo != "1" {
					if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil { // #nosec G304 G703 -- the FIFO the test made
						_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
						_ = f.Close()
					}
				}
				continue
			}
			hello := map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake", "version": "1.0"}}
			if os.Getenv("DESKTOP_FAKE_IMAGES") != "" {
				hello["agentCapabilities"] = map[string]any{"promptCapabilities": map[string]bool{"image": true}}
			}
			reply(hello)
		case "session/new":
			res := map[string]any{"sessionId": "s1", "configOptions": []any{
				map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "a",
					"options": []any{map[string]string{"value": "a"}, map[string]string{"value": "b"}}},
			}}
			if os.Getenv("DESKTOP_FAKE_MODES") != "" {
				// Modes advertised as session/new's modes, and the model
				// named in _meta, as claude-agent-acp does.
				res["modes"] = map[string]any{"currentModeId": "default", "availableModes": []any{
					map[string]string{"id": "default", "name": "Default"}, map[string]string{"id": "plan", "name": "Plan"}}}
				res["_meta"] = map[string]any{"_claude/model": "Model A"}
			}
			reply(res)
			if os.Getenv("DESKTOP_FAKE_COMMANDS") != "" {
				send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1",
					"update": map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{
						map[string]any{"name": "web", "description": "Search the web", "input": map[string]string{"hint": "query"}},
					}}}})
			}
		case "session/set_config_option":
			if os.Getenv("DESKTOP_FAKE_HANG_OPTION") != "" {
				continue // never answer
			}
			var p struct {
				Params struct {
					Value string `json:"value"`
				} `json:"params"`
			}
			_ = json.Unmarshal(in.Bytes(), &p)
			// The whole new list, as claude-agent-acp answers.
			reply(map[string]any{"configOptions": []any{
				map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": p.Params.Value,
					"options": []any{map[string]string{"value": "a"}, map[string]string{"value": "b"}}},
			}})
		case "session/set_mode":
			reply(map[string]any{})
		case "session/prompt":
			if echo == "die" {
				os.Exit(3) // a crash mid-turn: no answer, no update
			}
			send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1",
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "echo: " + echo}}}})
			send(map[string]any{"id": 900, "method": "session/request_permission", "params": map[string]any{
				"sessionId": "s1", "toolCall": map[string]string{"toolCallId": "t1", "title": "Edit note.txt"},
				"options": []any{
					map[string]string{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
					map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"},
				}}})
			stop := ""
			for stop == "" && in.Scan() {
				var r struct {
					ID     int `json:"id"`
					Result struct {
						Outcome struct {
							Outcome  string `json:"outcome"`
							OptionID string `json:"optionId"`
						} `json:"outcome"`
					} `json:"result"`
				}
				if json.Unmarshal(in.Bytes(), &r) != nil || r.ID != 900 {
					continue
				}
				switch {
				case r.Result.Outcome.Outcome == "cancelled":
					stop = "cancelled"
				case r.Result.Outcome.OptionID == "yes":
					stop = "end_turn"
				default:
					stop = "refusal"
				}
			}
			if stop == "" {
				return
			}
			reply(map[string]any{"stopReason": stop})
		}
	}
}

// chatProject is a project whose acp.agents.fake is this test binary playing
// the agent, and the Chats that serve it (and nothing else). The agent reads
// its DESKTOP_FAKE_* knobs from the environment as it is when this runs.
func chatProject(t *testing.T, opts ChatOptions) (root string, c *Chats) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKTOP_FAKE_AGENT", "1")
	root = chatTemp(t)
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf("acp:\n  agents:\n    fake: [%q]\n", exe)
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := func(context.Context) ([]string, []string, error) { return []string{root}, nil, nil }
	opts.Admit = func(ctx context.Context, dir string) (*os.Root, error) { return Admit(ctx, roots, dir) }
	opts.Env = os.Environ()
	c = NewChats(opts)
	t.Cleanup(c.Shutdown)
	return root, c
}

// chunks collects a conversation's events.
type chunks chan workspace.ChatChunk

func (ev chunks) sink(c workspace.ChatChunk) { ev <- c }

func (ev chunks) next(t *testing.T, kind string) workspace.ChatChunk {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e := <-ev:
			if e.Event.Kind == kind {
				return e
			}
		case <-deadline:
			t.Fatalf("no %s event", kind)
		}
	}
}

func chatTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// wantCode checks err is the coded refusal code.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var coded *workspace.Coded
	if !errors.As(err, &coded) || coded.Code != code {
		t.Errorf("error = %v, want code %s", err, code)
	}
}

// A conversation: open an agent from the project's acp.agents with a model,
// a turn with a permission card, a second conversation kept apart from the
// first, cancel, and close; an unknown conversation is an error that says
// what to do.
func TestChatsConversation(t *testing.T) {
	root, c := chatProject(t, ChatOptions{})
	ev := make(chunks, 64)

	if _, err := c.Open(bg, root, "fake/z", ""); err == nil || !strings.Contains(err.Error(), "offers a, b") {
		t.Errorf("Open with a model the agent lacks: %v", err)
	}
	if _, err := c.Open(bg, root, "no-such-agent", ""); err == nil || !strings.Contains(err.Error(), "acp.agents") {
		t.Errorf("Open with an unknown agent: %v", err)
	}
	o, err := c.OpenAttached(bg, root, "fake/b", "", ev.sink)
	if err != nil {
		t.Fatal(err)
	}
	if o.Agent != "fake" || len(o.Options) != 1 {
		t.Errorf("opened = %+v", o)
	}
	if id, err := c.SessionID(o.ID); err != nil || id != "s1" {
		t.Errorf("SessionID = %q, %v", id, err)
	}

	if err := c.Send(bg, o.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	if u := ev.next(t, "update"); !strings.Contains(string(u.Event.Update), "echo: hi") {
		t.Errorf("update = %+v", u)
	}
	p := ev.next(t, "permission")
	if err := c.Answer(bg, o.ID, p.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if e := ev.next(t, "turn_end"); e.Event.StopReason != "end_turn" {
		t.Errorf("turn end = %+v", e.Event)
	}
	if err := c.SetOption(bg, o.ID, "model", "a"); err != nil {
		t.Errorf("SetOption: %v", err)
	}

	ev2 := make(chunks, 64)
	o2, err := c.OpenAttached(bg, root, "fake", "", ev2.sink)
	if err != nil {
		t.Fatal(err)
	}
	if o2.ID == o.ID {
		t.Fatalf("two conversations share the id %q", o.ID)
	}
	if err := c.Send(bg, o2.ID, "second"); err != nil {
		t.Fatal(err)
	}
	ev2.next(t, "permission")
	if err := c.Cancel(bg, o2.ID); err != nil {
		t.Fatal(err)
	}
	if e := ev2.next(t, "turn_end"); e.Event.StopReason != "cancelled" {
		t.Errorf("cancelled turn = %+v", e)
	}

	if err := c.Close(bg, o.ID); err != nil {
		t.Errorf("Close: %v", err)
	}
	for name, call := range map[string]func() error{
		"Send":      func() error { return c.Send(bg, o.ID, "x") },
		"Answer":    func() error { return c.Answer(bg, o.ID, "1", "yes") },
		"SetOption": func() error { return c.SetOption(bg, o.ID, "model", "a") },
		"Cancel":    func() error { return c.Cancel(bg, o.ID) },
	} {
		if err := call(); !errors.Is(err, ErrNoChat) || !strings.Contains(err.Error(), "open one first") {
			t.Errorf("%s on a closed conversation: %v", name, err)
		}
	}
	if err := c.Close(bg, o.ID); !errors.Is(err, ErrNoChat) {
		t.Errorf("Close twice: %v", err)
	}
}

// #819: an agent that exits on its own ends its conversation, as Close
// would: the running turn ends with the error, an "ended" event carrying
// the exit follows it as the last event, the Chats no longer holds the
// conversation (so a send is told to open one), OnEnd hears of it once, and
// Close after it is ErrNoChat rather than a second stop of the same process.
func TestChatsEndWhenTheAgentExits(t *testing.T) {
	ended := make(chan string, 4)
	root, c := chatProject(t, ChatOptions{OnEnd: func(id string) { ended <- id }})
	ev := make(chunks, 64)
	o, err := c.OpenAttached(bg, root, "fake", "", ev.sink)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(bg, o.ID, "die"); err != nil {
		t.Fatal(err)
	}
	if e := ev.next(t, "turn_end"); e.Event.Error == "" {
		t.Errorf("the turn the agent died in = %+v; want an error", e.Event)
	}
	end := ev.next(t, "ended")
	if !strings.Contains(end.Event.Error, "exit status 3") {
		t.Errorf("ended = %+v; want the agent's exit status", end.Event)
	}
	select {
	case id := <-ended:
		if id != o.ID {
			t.Errorf("OnEnd(%q); want %q", id, o.ID)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("OnEnd was not called")
	}
	select {
	case e := <-ev:
		t.Errorf("an event after ended: %+v", e)
	case id := <-ended:
		t.Errorf("OnEnd called again, for %q", id)
	case <-time.After(100 * time.Millisecond):
	}
	if err := c.Send(bg, o.ID, "x"); !errors.Is(err, ErrNoChat) {
		t.Errorf("Send after the agent exited: %v; want ErrNoChat", err)
	}
	if _, err := c.Attach(bg, o.ID, 0, ev.sink); !errors.Is(err, ErrNoChat) {
		t.Errorf("Attach after the agent exited: %v; want ErrNoChat", err)
	}
	if err := c.Close(bg, o.ID); !errors.Is(err, ErrNoChat) {
		t.Errorf("Close after the agent exited: %v; want ErrNoChat", err)
	}
}

// A conversation closed on purpose ends with no "ended" event and no OnEnd:
// Close owns its end, though its agent's process ends too.
func TestChatsCloseIsNotAnEnd(t *testing.T) {
	ended := make(chan string, 4)
	root, c := chatProject(t, ChatOptions{OnEnd: func(id string) { ended <- id }})
	ev := make(chunks, 64)
	o, err := c.OpenAttached(bg, root, "fake", "", ev.sink)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(bg, o.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case e := <-ev:
			if e.Event.Kind == "ended" {
				t.Errorf("an ended event after Close: %+v", e)
			}
		case id := <-ended:
			t.Errorf("OnEnd(%q) after Close", id)
		case <-deadline:
			return
		}
	}
}

// The composer's model pill, mode shield and context ring read the
// conversation's state: Opened carries the modes and the _meta model, State
// the options as the agent last answered, and SetMode switches a mode the
// agent advertised.
func TestChatsStateAndMode(t *testing.T) {
	t.Setenv("DESKTOP_FAKE_MODES", "1")
	root, c := chatProject(t, ChatOptions{})
	o, err := c.Open(bg, root, "fake/b", "")
	if err != nil {
		t.Fatal(err)
	}
	if o.Modes == nil || o.Modes.CurrentModeID != "default" || o.Model != "Model A" {
		t.Errorf("opened modes %+v, model %q", o.Modes, o.Model)
	}
	if len(o.Options) != 1 || o.Options[0].CurrentValue != "b" {
		t.Errorf("opened options = %+v, want the model the agent answered (b)", o.Options)
	}
	if err := c.SetMode(bg, o.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetMode(bg, o.ID, "nope"); err == nil {
		t.Error("SetMode with a mode the agent does not offer succeeded")
	}
	if err := c.SetOption(bg, o.ID, "model", "a"); err != nil {
		t.Fatal(err)
	}
	st, err := c.State(bg, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Modes == nil || st.Modes.CurrentModeID != "plan" || len(st.Options) != 1 || st.Options[0].CurrentValue != "a" || st.Model != "Model A" {
		t.Errorf("state = %+v (modes %+v)", st, st.Modes)
	}
	_ = c.Close(bg, o.ID)
	for name, call := range map[string]func() error{
		"SetMode": func() error { return c.SetMode(bg, o.ID, "plan") },
		"State":   func() error { _, err := c.State(bg, o.ID); return err },
	} {
		if err := call(); !errors.Is(err, ErrNoChat) {
			t.Errorf("%s on a closed conversation: %v", name, err)
		}
	}
}

// Review of #644: an agent that never answers a model change does not hang
// the call forever.
func TestChatsSetOptionTimesOut(t *testing.T) {
	t.Setenv("DESKTOP_FAKE_HANG_OPTION", "1") // the agent reads it as it starts
	root, c := chatProject(t, ChatOptions{OptionTimeout: 200 * time.Millisecond})
	o, err := c.Open(bg, root, "fake", "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.SetOption(bg, o.ID, "model", "b") }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("SetOption on a hung agent succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SetOption on a hung agent did not return")
	}
}

// Review of #644: an agent that hangs while starting is stopped after the
// open timeout, with an error that names it.
func TestChatsOpenTimesOut(t *testing.T) {
	t.Setenv("DESKTOP_FAKE_HANG_INIT", "1")
	root, c := chatProject(t, ChatOptions{OpenTimeout: 200 * time.Millisecond})
	if _, err := c.Open(bg, root, "fake", ""); err == nil || !strings.Contains(err.Error(), "did not start within") {
		t.Errorf("Open on a hung agent: %v", err)
	}
}

// Review of #644: closing the app while an agent is still starting stops
// that agent and the open fails; no conversation is registered after.
func TestChatsShutdownDuringOpen(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "started")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKTOP_FAKE_HANG_INIT", fifo)
	root, c := chatProject(t, ChatOptions{})

	opened := make(chan error, 1)
	go func() {
		_, err := c.Open(bg, root, "fake", "")
		opened <- err
	}()
	f, err := os.Open(fifo) // #nosec G304 -- the test's FIFO; blocks until the agent is in initialize
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	_, _ = fmt.Fscan(f, &pid)
	_ = f.Close()

	shut := make(chan struct{})
	go func() { c.Shutdown(); close(shut) }()
	for range 2 {
		select {
		case err := <-opened:
			if err == nil {
				t.Error("Open succeeded after shutdown")
			}
		case <-shut:
		case <-time.After(10 * time.Second):
			t.Fatal("shutdown did not stop the agent being opened")
		}
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("agent %d still exists after shutdown: %v", pid, err)
	}
	c.mu.Lock()
	n := len(c.sessions)
	c.mu.Unlock()
	if n != 0 {
		t.Errorf("%d conversation(s) registered after shutdown", n)
	}
	if _, err := c.Open(bg, root, "fake", ""); err == nil {
		t.Error("Open after shutdown succeeded")
	}
}

// A conversation is admitted as a terminal is: a folder that was not added
// is refused with files.not_added by Open and IDs, and so is every folder of
// Chats that have no Admit; nothing starts.
func TestChatsRefuseAFolderNotAdded(t *testing.T) {
	root, c := chatProject(t, ChatOptions{})
	other := chatTemp(t)

	if ids, err := c.IDs(bg, root); err != nil || len(ids) == 0 || ids[0] != "fake" {
		t.Errorf("IDs of an added folder = %v, %v; want the project's agent first", ids, err)
	}
	for name, call := range map[string]func(dir string) error{
		"Open": func(dir string) error { _, err := c.Open(bg, dir, "fake", ""); return err },
		"IDs":  func(dir string) error { _, err := c.IDs(bg, dir); return err },
	} {
		for _, dir := range []string{other, ""} {
			t.Run(name, func(t *testing.T) { wantCode(t, call(dir), "files.not_added") })
		}
	}

	bare := NewChats(ChatOptions{})
	t.Cleanup(bare.Shutdown)
	_, err := bare.Open(bg, root, "fake", "")
	wantCode(t, err, "files.not_added")
}

// A folder's own acp.agents command is asked about before it runs: the hook
// sees the agent and the exact argv the config gives, and its error refuses
// the start with nothing launched. An agent from orch's registry is not the
// folder's command and is not asked about. With no hook (a server) nothing
// is asked.
func TestChatsApproveTheFoldersOwnCommand(t *testing.T) {
	type ask struct {
		dir, agent string
		argv       []string
	}
	var asked []ask
	// The registry runs codex-acp with npx: here a fake one, this test binary
	// as the agent. The real one downloads the adapter and starts codex (#826).
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	touch(t, filepath.Join(bin, "npx"), fmt.Sprintf("#!/bin/sh\nexec %q\n", exe))
	t.Setenv("PATH", bin)
	refuse := workspace.NewCoded("agent.untrusted_command", "not allowed", "agent", "fake")
	allow := false
	root, c := chatProject(t, ChatOptions{Approve: func(_ context.Context, dir, agent string, argv []string) error {
		asked = append(asked, ask{dir, agent, append([]string(nil), argv...)})
		if allow {
			return nil
		}
		return refuse
	}})

	_, err = c.Open(bg, root, "fake", "")
	if code, _ := workspace.CodeOf(err); code != "agent.untrusted_command" {
		t.Fatalf("Open of an unapproved folder command = %v, want agent.untrusted_command", err)
	}
	if len(asked) != 1 || asked[0].dir != root || asked[0].agent != "fake" || len(asked[0].argv) != 1 || asked[0].argv[0] != exe {
		t.Errorf("asked %+v, want fake's configured argv [%s] in %s", asked, exe, root)
	}
	if n := len(c.sessions); n != 0 {
		t.Errorf("%d conversations after a refusal, want none", n)
	}

	allow = true
	o, err := c.Open(bg, root, "fake", "")
	if err != nil {
		t.Fatalf("Open once approved: %v", err)
	}
	_ = c.Close(bg, o.ID)

	// The registry's agents are not the folder's commands.
	asked = nil
	if o, err = c.Open(bg, root, "codex-acp", ""); err != nil {
		t.Fatalf("Open of a registry agent: %v", err)
	}
	_ = c.Close(bg, o.ID)
	if len(asked) != 0 {
		t.Errorf("a registry agent was asked about: %+v", asked)
	}
}

// Opened answers for a held conversation what opening it did, except that it
// is Resumed; Busy says whether a turn runs; both are ErrNoChat once closed.
func TestChatsOpenedAndBusy(t *testing.T) {
	t.Setenv("DESKTOP_FAKE_MODES", "1")
	root, c := chatProject(t, ChatOptions{})
	ev := make(chunks, 64)
	want, err := c.OpenAttached(bg, root, "fake/b", "", ev.sink)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Opened(want.ID)
	if err != nil {
		t.Fatal(err)
	}
	want.Resumed = true
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Opened = %+v, want %+v", got, want)
	}
	if busy, err := c.Busy(want.ID); err != nil || busy {
		t.Errorf("Busy before a turn = %v, %v", busy, err)
	}
	if err := c.Send(bg, want.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "permission")
	if busy, err := c.Busy(want.ID); err != nil || !busy {
		t.Errorf("Busy during a turn = %v, %v", busy, err)
	}
	if err := c.Close(bg, want.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Opened(want.ID); !errors.Is(err, ErrNoChat) {
		t.Errorf("Opened after Close: %v", err)
	}
	if _, err := c.Busy(want.ID); !errors.Is(err, ErrNoChat) {
		t.Errorf("Busy after Close: %v", err)
	}
}
