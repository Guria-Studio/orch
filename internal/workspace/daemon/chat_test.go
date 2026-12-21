package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// F8.1.T1: agent conversations held by a loopback daemon (arch 002, C11),
// with the test binary playing an ACP agent (fakeAgent, as in
// internal/chat/chat_test.go).

// fakeAgentEnv makes the test binary an ACP agent; fakePIDEnv names the file
// it writes its pid to as it starts. Both reach it through the daemon's
// environment, which the daemon takes from the test's when it is built.
const (
	fakeAgentEnv = "ORCH_DAEMON_FAKE_AGENT"
	fakePIDEnv   = "ORCH_DAEMON_FAKE_AGENT_PID"
	// fakeExitEnv makes the agent exit with status 5 right after it
	// answered session/new: it dies as its session is being registered.
	fakeExitEnv = "ORCH_DAEMON_FAKE_AGENT_EXIT"
)

// init, not TestMain (attach_test.go has it): it runs first either way.
func init() {
	if os.Getenv(fakeAgentEnv) == "1" {
		fakeAgent()
		os.Exit(0)
	}
}

// fakeAgent answers initialize and session/new (modes "ask" and "code", and a
// model option "small" or "large"), session/set_mode and
// session/set_config_option, and each prompt with one agent_message_chunk
// "echo: <text>" and end_turn. It ends with its stdin, or on SIGTERM.
func fakeAgent() {
	if p := os.Getenv(fakePIDEnv); p != "" {
		_ = os.WriteFile(p, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; _ = out.Encode(m) }
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil || m.ID == nil {
			continue
		}
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake", "version": "1.0"}, "agentCapabilities": map[string]any{}})
		case "session/new":
			reply(map[string]any{"sessionId": "s1",
				"modes": map[string]any{"currentModeId": "ask", "availableModes": []any{
					map[string]string{"id": "ask", "name": "Ask"}, map[string]string{"id": "code", "name": "Code"},
				}},
				"configOptions": []any{map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select",
					"currentValue": "small", "options": []any{
						map[string]string{"value": "small", "name": "Small"}, map[string]string{"value": "large", "name": "Large"},
					}}},
			})
			if os.Getenv(fakeExitEnv) != "" {
				os.Exit(5)
			}
		case "session/set_mode", "session/set_config_option":
			reply(map[string]any{})
		case "session/prompt":
			text := ""
			if len(m.Params.Prompt) > 0 {
				text = m.Params.Prompt[0].Text
			}
			send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1",
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "echo: " + text}}}})
			reply(map[string]any{"stopReason": "end_turn"})
		default:
			send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
		}
	}
}

// agentFixture is a loopback daemon whose environment makes the test binary
// the "fake" agent, the client on it, and pidFile, which the agent writes
// when it starts. Each setup runs on the daemon before it serves.
func agentFixture(t *testing.T, setup ...func(*Daemon)) (f fixture, c *remote.Client, pidFile string) {
	t.Helper()
	pidFile = filepath.Join(t.TempDir(), "agent.pid")
	t.Setenv(fakeAgentEnv, "1")
	t.Setenv(fakePIDEnv, pidFile)
	f = startDaemon(t, setup...)
	// The daemon took its environment; the test's own children must not be
	// agents.
	t.Setenv(fakeAgentEnv, "")
	c, _ = client(t, f)
	return f, c, pidFile
}

// fakeArgv is the command an agent folder's config.yaml names as the agent
// "fake": the test binary, running no test.
func fakeArgv(t *testing.T) []string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{exe, "-test.run=^$"}
}

// trusted is a test context carrying fakeArgv as the command the person
// allowed (workspace.WithTrustedCommand): what the Mac sends once asked.
func trusted(t *testing.T) context.Context {
	t.Helper()
	return workspace.WithTrustedCommand(ctxT(t), fakeArgv(t))
}

// agentFolder is a folder whose config.yaml names the test binary as the
// agent "fake" (acp.agents).
func agentFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	argv, _ := json.Marshal(fakeArgv(t))
	if err := os.MkdirAll(filepath.Join(dir, ".orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "acp:\n  agents:\n    fake: " + string(argv) + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".orchestrator", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// agentPID is the pid the agent wrote.
func agentPID(t *testing.T, pidFile string) int {
	t.Helper()
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the agent wrote no pid: %v", err)
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// chatRec records what a chat sink is handed.
type chatRec struct {
	chunks chan workspace.ChatChunk
}

func newChatRec() *chatRec { return &chatRec{chunks: make(chan workspace.ChatChunk, 64)} }

func (r *chatRec) sink(c workspace.ChatChunk) { r.chunks <- c }

// waitText waits for an update event whose raw update holds text.
func (r *chatRec) waitText(t *testing.T, text string) workspace.ChatChunk {
	t.Helper()
	for {
		c := wait(t, r.chunks, "an event with "+strconv.Quote(text))
		if c.Event.Kind == "update" && strings.Contains(string(c.Event.Update), text) {
			return c
		}
	}
}

func TestAgentsOpenStartsTheAgentAndChatSendRepliesThroughAttach(t *testing.T) {
	_, c, pidFile := agentFixture(t)
	dir := agentFolder(t)
	if admitted, refused, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil || len(admitted) != 1 || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
	agents := c.Agents()

	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if opened.Agent != "fake" || opened.Version != "1.0" || len(opened.ID) != 12 {
		t.Errorf("Opened = %+v; want the fake agent under a 12-hex session id", opened)
	}
	agentPID(t, pidFile)

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	if err := agents.Send(ctxT(t), opened.ID, "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := rec.waitText(t, "echo: hello")
	if got.Seq < 1 {
		t.Errorf("chunk = %+v; want a sequence from 1", got)
	}
	for {
		c := wait(t, rec.chunks, "the turn's end")
		if c.Event.Kind == "turn_end" {
			if c.Event.StopReason != "end_turn" || c.Seq <= got.Seq {
				t.Errorf("turn end = %+v; want end_turn after the reply", c)
			}
			break
		}
	}
	if err := agents.Close(ctxT(t), opened.ID); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestAChatIsListedAsASessionOfKindChat(t *testing.T) {
	f, c, _ := agentFixture(t)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	opened, err := c.Agents().Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	list, err := c.Sessions(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != opened.ID || list[0].Kind != "chat" || list[0].Dir != dir || list[0].Title != "fake" || list[0].Started == "" {
		t.Fatalf("sessions.list = %+v; want the chat %s in %s", list, opened.ID, dir)
	}
	// Close ends it too: the daemon ends what it holds.
	if err := f.d.Close(); err != nil {
		t.Errorf("Daemon.Close: %v", err)
	}
	if list, err := c.Sessions(ctxT(t)); err != nil || len(list) != 0 {
		t.Errorf("sessions.list after Close = %+v, %v; want none", list, err)
	}
}

func TestChatCloseEndsTheAgent(t *testing.T) {
	f, c, pidFile := agentFixture(t)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	pid := agentPID(t, pidFile)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the agent (pid %d) is not running after Open: %v", pid, err)
	}

	if err := agents.Close(ctxT(t), opened.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// chat.close answers once the agent was reaped.
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the agent (pid %d) after chat.close: kill 0 = %v, want ESRCH", pid, err)
	}
	f.waitForgotten(t, opened.ID)
	if list, err := c.Sessions(ctxT(t)); err != nil || len(list) != 0 {
		t.Errorf("sessions.list after chat.close = %+v, %v; want none", list, err)
	}
	if err := agents.Send(ctxT(t), opened.ID, "anyone?"); err == nil {
		t.Error("chat.send after chat.close succeeded; want no chat session")
	}
}

func TestAgentsOpenOutsideTheFoldersIsRefusedAndStartsNothing(t *testing.T) {
	_, c, pidFile := agentFixture(t)
	synced := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{synced}); err != nil {
		t.Fatal(err)
	}
	outside := agentFolder(t) // a valid agent folder, but not synced

	_, err := c.Agents().Open(trusted(t), outside, "fake", "")
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Fatalf("Open outside the folders = %v (code %q); want files.not_added", err, code)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the agent started for a refused folder (pid file: %v)", err)
	}
	if list, err := c.Sessions(ctxT(t)); err != nil || len(list) != 0 {
		t.Errorf("sessions.list after a refused open = %+v, %v; want none", list, err)
	}
}

// A folder's own acp.agents command starts on the server only when the
// client sends that exact command as trusted (the person allowed it on the
// Mac, desktop/agenttrust.go): a cloned repository's config.yaml can name any
// program for "Claude". Without it, or with another command, agents.open is
// refused with agent.untrusted_command {agent, folder, argv, files} and
// nothing runs.
func TestAgentsOpenRunsAFoldersOwnCommandOnlyWhenTrusted(t *testing.T) {
	_, c, pidFile := agentFixture(t)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	argv := fakeArgv(t)
	for name, ctx := range map[string]context.Context{
		"nothing trusted":   ctxT(t),
		"another command":   workspace.WithTrustedCommand(ctxT(t), []string{"/bin/sh", "-c", "true"}),
		"only its program":  workspace.WithTrustedCommand(ctxT(t), argv[:1]),
		"one word too many": workspace.WithTrustedCommand(ctxT(t), append(slices.Clone(argv), "-x")),
	} {
		_, err := c.Agents().Open(ctx, dir, "fake", "")
		code, params := workspace.CodeOf(err)
		if code != "agent.untrusted_command" || params["agent"] != "fake" || params["folder"] != dir {
			t.Errorf("%s: Open = %v (code %q, params %v); want agent.untrusted_command for fake in %s", name, err, code, params, dir)
			continue
		}
		var got []string
		if err := json.Unmarshal([]byte(params["argv"]), &got); err != nil || !slices.Equal(got, argv) {
			t.Errorf("%s: argv = %q (%v); want %q", name, params["argv"], err, argv)
		}
		if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: the folder's command ran although it was not trusted (pid file: %v)", name, err)
		}
	}
	opened, err := c.Agents().Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open with the command trusted: %v", err)
	}
	agentPID(t, pidFile)
	if err := c.Agents().Close(ctxT(t), opened.ID); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// F8.2: the rest of a conversation on a server, through the client the
// desktop uses for a remote root (it answered remote.protocol {part: agents}
// before): the picker's agent ids and list, which are agent ids, not
// session ids, and the settings, mentions turn, cancel and state of the
// conversation agents.open answered, under its session id.
func TestAgentsListAndAConversationsSettingsGoThroughTheServer(t *testing.T) {
	_, c, _ := agentFixture(t)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	agents := c.Agents()

	ids, err := agents.IDs(ctxT(t), dir)
	if err != nil || len(ids) == 0 || ids[0] != "fake" {
		t.Fatalf("IDs = %q, %v; want the folder's own agent fake first", ids, err)
	}
	list, err := agents.List(ctxT(t), dir)
	if err != nil || !slices.ContainsFunc(list, func(a workspace.AgentInfo) bool { return a.ID == "fake" }) {
		t.Fatalf("List = %+v, %v; want the agent fake", list, err)
	}

	opened, err := agents.Open(trusted(t), dir, ids[0], "")
	if err != nil {
		t.Fatalf("Open(%s): %v", ids[0], err)
	}
	defer func() {
		if err := agents.Close(ctxT(t), opened.ID); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	model := func(st chat.State) any {
		for _, o := range st.Options {
			if o.Category == "model" {
				return o.CurrentValue
			}
		}
		return nil
	}
	st, err := agents.State(ctxT(t), opened.ID)
	if err != nil || st.Modes == nil || st.Modes.CurrentModeID != "ask" || model(st) != "small" {
		t.Fatalf("State = %+v, %v; want mode ask and model small", st, err)
	}

	if err := agents.SetMode(ctxT(t), opened.ID, "code"); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if err := agents.SetOption(ctxT(t), opened.ID, "model", "large"); err != nil {
		t.Fatalf("SetOption: %v", err)
	}
	if st, err = agents.State(ctxT(t), opened.ID); err != nil || st.Modes == nil || st.Modes.CurrentModeID != "code" || model(st) != "large" {
		t.Errorf("State after SetMode and SetOption = %+v, %v; want mode code and model large", st, err)
	}
	// The agent's refusal comes back as it was said, not as remote.protocol.
	err = agents.SetOption(ctxT(t), opened.ID, "model", "huge")
	if code, _ := workspace.CodeOf(err); err == nil || code != "" || !strings.Contains(err.Error(), "huge") {
		t.Errorf("SetOption(model, huge) = %v (code %q); want the agent's refusal", err, code)
	}

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	if err := agents.SendBlocks(ctxT(t), opened.ID, []workspace.PromptBlock{{Kind: "text", Text: "with blocks"}}); err != nil {
		t.Fatalf("SendBlocks: %v", err)
	}
	rec.waitText(t, "echo: with blocks")
	if err := agents.Cancel(ctxT(t), opened.ID); err != nil {
		t.Errorf("Cancel: %v", err)
	}

	// A session id the server does not hold is refused for each.
	const unknown = "000000000000"
	for name, err := range map[string]error{
		"SetOption": agents.SetOption(ctxT(t), unknown, "model", "large"),
		"SetMode":   agents.SetMode(ctxT(t), unknown, "code"),
		"Cancel":    agents.Cancel(ctxT(t), unknown),
		"State":     func() error { _, err := agents.State(ctxT(t), unknown); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), "no chat session "+unknown) {
			t.Errorf("%s of an unknown session = %v; want no chat session", name, err)
		}
	}
}

// #819: an agent that dies on its own ends its chat as a terminal whose
// command exited ends its session: the session leaves sessions.list and the
// idle count (so the daemon can idle out), an attached client gets the
// "ended" event after the last one the agent sent, chat.send is refused, and
// chat.close still lets the ended session go.
func TestAChatWhoseAgentDiesEndsAndNoLongerKeepsTheDaemonAlive(t *testing.T) {
	f, c, pidFile := agentFixture(t)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	if err := agents.Send(ctxT(t), opened.ID, "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	rec.waitText(t, "echo: hello")

	// The agent dies while idle: nobody closed it.
	pid := agentPID(t, pidFile)
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the agent: %v", err)
	}
	waitEnded(t, f, opened.ID)

	if list, err := c.Sessions(ctxT(t)); err != nil || len(list) != 0 {
		t.Errorf("sessions.list after the agent died = %+v, %v; want none", list, err)
	}
	f.d.idle.mu.Lock()
	live := f.d.idle.sessions
	f.d.idle.mu.Unlock()
	if live != 0 {
		t.Errorf("the idle watch counts %d live sessions after the agent died; want 0", live)
	}
	for {
		ch := wait(t, rec.chunks, "the ended event")
		if ch.Event.Kind == "ended" {
			if !strings.Contains(ch.Event.Error, "killed") {
				t.Errorf("ended = %+v; want the agent's exit (killed) in its error", ch.Event)
			}
			break
		}
	}
	if err := agents.Send(ctxT(t), opened.ID, "anyone?"); err == nil {
		t.Error("chat.send to a chat whose agent died succeeded; want no chat session")
	}
	if err := agents.Close(ctxT(t), opened.ID); err != nil {
		t.Errorf("chat.close of an ended chat: %v", err)
	}
	f.waitForgotten(t, opened.ID)
}

// An agent that dies as agents.open registers its session still ends it,
// whether its end is heard after the registration or before it (the open
// held until then), and a client that attaches only afterwards gets the log
// up to "ended" with the exit.
func TestAChatWhoseAgentDiesAtOnceEndsAndALateAttachGetsTheEnd(t *testing.T) {
	t.Run("registered first", func(t *testing.T) { agentDiesAtOnce(t) })
	t.Run("ended first", func(t *testing.T) {
		agentDiesAtOnce(t, func(d *Daemon) {
			d.beforeChatRegister = func(lid string) {
				ctx := ctxT(t)
				for {
					d.mu.Lock()
					_, early := d.endedEarly[lid]
					d.mu.Unlock()
					if early {
						return
					}
					select {
					case <-ctx.Done():
						t.Error("the agent's end was not heard before its registration")
						return
					case <-time.After(5 * time.Millisecond):
					}
				}
			}
		})
	})
}

func agentDiesAtOnce(t *testing.T, setup ...func(*Daemon)) {
	t.Setenv(fakeExitEnv, "1")
	f, c, _ := agentFixture(t, setup...)
	dir := agentFolder(t)
	if _, _, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil {
		t.Fatal(err)
	}
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	waitEnded(t, f, opened.ID)
	if list, err := c.Sessions(ctxT(t)); err != nil || len(list) != 0 {
		t.Errorf("sessions.list after the agent died = %+v, %v; want none", list, err)
	}

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach to the ended chat: %v", err)
	}
	defer detach()
	for {
		ch := wait(t, rec.chunks, "the ended event")
		if ch.Event.Kind == "ended" {
			if ch.Seq < 1 || !strings.Contains(ch.Event.Error, "exit status 5") {
				t.Errorf("ended = %+v; want a logged event with the agent's exit status", ch)
			}
			break
		}
	}
	if err := agents.Close(ctxT(t), opened.ID); err != nil {
		t.Errorf("chat.close of an ended chat: %v", err)
	}
	f.waitForgotten(t, opened.ID)
	f.d.mu.Lock()
	early := len(f.d.endedEarly)
	f.d.mu.Unlock()
	if early != 0 {
		t.Errorf("%d early ends kept after the open registered; want none", early)
	}
}
