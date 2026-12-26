package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// TestMain lets the test binary play an ACP agent (DESKTOP_FAKE_AGENT set):
// a model option a/b, and each prompt streams "echo: <text>", asks to edit a
// file and ends the turn by the answer. Otherwise it runs the tests in a home
// of their own (runHermetic, hermetic_test.go).
func TestMain(m *testing.M) {
	if os.Getenv("DESKTOP_FAKE_AGENT") != "" {
		fakeAgent()
		return
	}
	// The orch of an in-process test server is this binary. Without this,
	// `init` would run the whole suite again, in the folder being set up.
	if len(os.Args) > 1 && os.Args[1] == "init" {
		fmt.Println("fake orch: init")
		return
	}
	os.Exit(runHermetic(m))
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
			if starts := os.Getenv("DESKTOP_FAKE_STARTS"); starts != "" {
				// One line per agent process, for a test to count them.
				if f, err := os.OpenFile(starts, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil { // #nosec G304 G703 -- the test's own file
					_, _ = fmt.Fprintln(f, os.Getpid())
					_ = f.Close()
				}
			}
			if gate := os.Getenv("DESKTOP_FAKE_GATE"); gate != "" {
				// A slow start: say through one FIFO we are here, and answer
				// once the test closes the other.
				if f, err := os.OpenFile(gate+".here", os.O_WRONLY, 0); err == nil { // #nosec G304 G703 -- the FIFOs the test made
					_ = f.Close()
				}
				_, _ = os.ReadFile(gate + ".go") // #nosec G304 G703
			}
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
			if os.Getenv("DESKTOP_FAKE_LOAD") != "" {
				hello["agentCapabilities"] = map[string]any{"loadSession": true}
			}
			reply(hello)
		case "session/load":
			if os.Getenv("DESKTOP_FAKE_LOAD") == "" {
				os.Exit(3) // the protocol forbids the call: fail whoever made it
			}
			// The history comes back first; only session s1 is known.
			send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1",
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "earlier answer"}}}})
			var p struct {
				Params struct {
					SessionID string `json:"sessionId"`
				} `json:"params"`
			}
			_ = json.Unmarshal(in.Bytes(), &p)
			if p.Params.SessionID != "s1" || os.Getenv("DESKTOP_FAKE_REFUSE_LOAD") != "" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32002, "message": "no session " + p.Params.SessionID}})
				continue
			}
			reply(nil)
		case "session/new":
			res := map[string]any{"sessionId": cmp.Or(os.Getenv("DESKTOP_FAKE_NEW_SESSION"), "s1"), "configOptions": []any{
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
				os.Exit(3) // an agent that ends on its own, mid-turn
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

// copyProject copies the shipped test project (testdata/project) to dst.
func copyProject(t *testing.T, dst string) {
	t.Helper()
	err := fs.WalkDir(os.DirFS("testdata/project"), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dst, path)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		b, err := os.ReadFile(filepath.Join("testdata/project", path)) // #nosec G304 -- the package's own fixture
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600) // #nosec G703 -- paths from the package's own fixture, under a temp dir
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fakeOnPath puts the test binary on PATH as desktop-fake-agent, the
// command the fixture's acp.agents.fake names, and makes it play the agent.
func fakeOnPath(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(exe, filepath.Join(bin, "desktop-fake-agent")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DESKTOP_FAKE_AGENT", "1")
}

type events chan ChatEvent

func (ev events) next(t *testing.T, kind string) ChatEvent {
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

// The window's conversation: open an agent from the project's acp.agents
// with a model, a turn with a permission card, a second conversation kept
// apart from the first, cancel, and close; an unknown conversation is an
// error that says what to do.
func TestChatService(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)
	ev := make(events, 64)
	c.emit = func(name string, data any) {
		if name == "chat" {
			ev <- data.(ChatEvent)
		}
	}
	t.Cleanup(func() { _ = c.ServiceShutdown() })

	if _, err := c.Open(root, "fake/z"); err == nil || !strings.Contains(err.Error(), "offers a, b") {
		t.Errorf("Open with a model the agent lacks: %v", err)
	}
	if _, err := c.Open(root, "no-such-agent"); err == nil || !strings.Contains(err.Error(), "acp.agents") {
		t.Errorf("Open with an unknown agent: %v", err)
	}
	o, err := c.Open(root, "fake/b")
	if err != nil {
		t.Fatal(err)
	}
	if o.Agent != "fake" || len(o.Options) != 1 {
		t.Errorf("opened = %+v", o)
	}

	if err := c.Send(o.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	if u := ev.next(t, "update"); u.Session != o.ID || !strings.Contains(string(u.Event.Update), "echo: hi") {
		t.Errorf("update = %+v", u)
	}
	p := ev.next(t, "permission")
	if err := c.Answer(o.ID, p.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if e := ev.next(t, "turn_end"); e.Event.StopReason != "end_turn" {
		t.Errorf("turn end = %+v", e.Event)
	}
	if err := c.SetOption(o.ID, "model", "a"); err != nil {
		t.Errorf("SetOption: %v", err)
	}

	o2, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if o2.ID == o.ID {
		t.Fatalf("two conversations share the id %q", o.ID)
	}
	if err := c.Send(o2.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if p := ev.next(t, "permission"); p.Session != o2.ID {
		t.Errorf("permission came from %q, want %q", p.Session, o2.ID)
	}
	if err := c.Cancel(o2.ID); err != nil {
		t.Fatal(err)
	}
	if e := ev.next(t, "turn_end"); e.Session != o2.ID || e.Event.StopReason != "cancelled" {
		t.Errorf("cancelled turn = %+v", e)
	}

	if err := c.Close(o.ID); err != nil {
		t.Errorf("Close: %v", err)
	}
	for name, call := range map[string]func() error{
		"Send":      func() error { return c.Send(o.ID, "x") },
		"Answer":    func() error { return c.Answer(o.ID, "1", "yes") },
		"SetOption": func() error { return c.SetOption(o.ID, "model", "a") },
		"Cancel":    func() error { return c.Cancel(o.ID) },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "open one first") {
			t.Errorf("%s on a closed conversation: %v", name, err)
		}
	}
	if err := c.Close(o.ID); err != nil {
		t.Errorf("Close twice: %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		"~":           home,
		"~/code/*":    filepath.Join(home, "code/*"),
		"/abs/*":      "/abs/*",
		"rel/~/x":     "rel/~/x",
		"~other/code": "~other/code",
	} {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// useLoginShellPath puts the login shell's PATH first; a shell that fails
// leaves PATH as it was.
func TestUseLoginShellPath(t *testing.T) {
	dir := t.TempDir()
	shell := filepath.Join(dir, "fake-shell")
	script := "#!/bin/sh\nprintf 'Welcome!\\n" + pathMarker + "/login/bin:/usr/bin'\n"
	if err := os.WriteFile(shell, []byte(script), 0o700); err != nil { // #nosec G306 -- a test shell that must run
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", "/usr/bin:/bin")
	useLoginShellPath()
	if got := os.Getenv("PATH"); got != "/login/bin:/usr/bin:/bin" {
		t.Errorf("PATH = %q, want the login shell's first", got)
	}

	t.Setenv("SHELL", filepath.Join(dir, "missing-shell"))
	t.Setenv("PATH", "/usr/bin:/bin")
	useLoginShellPath()
	if got := os.Getenv("PATH"); got != "/usr/bin:/bin" {
		t.Errorf("PATH after a failing shell = %q, want it unchanged", got)
	}
}

// zsh reads .zshrc only when interactive, and that is where nvm, pnpm or
// ~/.local/bin usually join PATH: the login shell is asked with -i too, as
// editors do. The fake shell adds /rc/bin only when given -i.
func TestLoginShellPathReadsRC(t *testing.T) {
	dir := t.TempDir()
	shell := filepath.Join(dir, "fake-shell")
	script := "#!/bin/sh\n" +
		"case \" $* \" in *\" -i \"*) PATH=/rc/bin:$PATH; export PATH;; esac\n" +
		"for a; do cmd=$a; done\n" +
		"exec /bin/sh -c \"$cmd\"\n"
	if err := os.WriteFile(shell, []byte(script), 0o700); err != nil { // #nosec G306 -- a test shell that must run
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if got := loginShellPath(shell); !strings.HasPrefix(got, "/rc/bin:") {
		t.Errorf("loginShellPath = %q, want .zshrc's /rc/bin first", got)
	}
}

// Review of #644: an agent that never answers a model change does not hang
// the window's call forever.
func TestSetOptionTimesOut(t *testing.T) {
	defer func(d time.Duration) { optionTimeout = d }(optionTimeout)
	optionTimeout = 200 * time.Millisecond
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKTOP_FAKE_HANG_OPTION", "1") // read by the agent only on its next start: restart it hung
	_ = c.Close(o.ID)
	if o, err = c.Open(root, "fake"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.SetOption(o.ID, "model", "b") }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("SetOption on a hung agent succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SetOption on a hung agent did not return")
	}
}

// The composer's model pill, mode shield and context ring read the
// conversation's state: Opened carries the modes and the _meta model, State
// the options as the agent last answered, and SetMode switches a mode the
// agent advertised.
func TestChatServiceStateAndMode(t *testing.T) {
	fakeOnPath(t)
	t.Setenv("DESKTOP_FAKE_MODES", "1")
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	o, err := c.Open(root, "fake/b")
	if err != nil {
		t.Fatal(err)
	}
	if o.Modes == nil || o.Modes.CurrentModeID != "default" || o.Model != "Model A" {
		t.Errorf("opened modes %+v, model %q", o.Modes, o.Model)
	}
	if len(o.Options) != 1 || o.Options[0].CurrentValue != "b" {
		t.Errorf("opened options = %+v, want the model the agent answered (b)", o.Options)
	}
	if err := c.SetMode(o.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetMode(o.ID, "nope"); err == nil {
		t.Error("SetMode with a mode the agent does not offer succeeded")
	}
	if err := c.SetOption(o.ID, "model", "a"); err != nil {
		t.Fatal(err)
	}
	st, err := c.State(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Modes == nil || st.Modes.CurrentModeID != "plan" || len(st.Options) != 1 || st.Options[0].CurrentValue != "a" || st.Model != "Model A" {
		t.Errorf("state = %+v (modes %+v)", st, st.Modes)
	}
	_ = c.Close(o.ID)
	for name, call := range map[string]func() error{
		"SetMode": func() error { return c.SetMode(o.ID, "plan") },
		"State":   func() error { _, err := c.State(o.ID); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "open one first") {
			t.Errorf("%s on a closed conversation: %v", name, err)
		}
	}
}

func TestTrayIcon(t *testing.T) {
	b, err := trayIcon()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 36 {
		t.Errorf("tray icon: %v, %v", img, err)
	}
}

// Review of #644: an agent that hangs while starting is stopped after
// openTimeout, with an error that names it.
func TestOpenTimesOut(t *testing.T) {
	defer func(d time.Duration) { openTimeout = d }(openTimeout)
	openTimeout = 200 * time.Millisecond
	fakeOnPath(t)
	t.Setenv("DESKTOP_FAKE_HANG_INIT", "1")
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	if _, err := c.Open(root, "fake"); err == nil || !strings.Contains(err.Error(), "did not start within") {
		t.Errorf("Open on a hung agent: %v", err)
	}
}

// Review of #644: closing the app while an agent is still starting stops
// that agent and the open fails; no conversation is registered after.
func TestShutdownDuringOpen(t *testing.T) {
	fakeOnPath(t)
	fifo := filepath.Join(t.TempDir(), "started")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKTOP_FAKE_HANG_INIT", fifo)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)

	opened := make(chan error, 1)
	go func() {
		_, err := c.Open(root, "fake")
		opened <- err
	}()
	f, err := os.Open(fifo) // #nosec G304 -- the test's FIFO; blocks until the agent is in initialize
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	_, _ = fmt.Fscan(f, &pid)
	_ = f.Close()

	shut := make(chan error, 1)
	go func() { shut <- c.ServiceShutdown() }()
	for _, ch := range []chan error{opened, shut} {
		select {
		case err := <-ch:
			if ch == opened && err == nil {
				t.Error("Open succeeded after shutdown")
			}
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
	if _, err := c.Open(root, "fake"); err == nil {
		t.Error("Open after shutdown succeeded")
	}
}

// admitChat makes c admit dirs as the folders the person added, on a temp
// HOME (so desktop.json and the saved conversations are the test's own).
func admitChat(t *testing.T, c *ChatService, dirs ...string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	for _, d := range dirs {
		if err := p.Add(d); err != nil {
			t.Fatal(err)
		}
	}
	c.projects = p
	c.dir = filepath.Join(home, "conversations")
	// The fixture's own agent, fake, as if the person had allowed it in each
	// folder (agenttrust_test.go covers the asking).
	for _, d := range dirs {
		if err := p.trustAgent(d, "fake", []string{"desktop-fake-agent"}); err != nil {
			t.Fatal(err)
		}
	}
}

// A local conversation is admitted as a terminal is: a folder that was not
// added is refused with files.not_added by Open, Agents and ConnectedAgents,
// and so is every folder of a service that has no projects.
func TestChatRefusesAFolderNotAdded(t *testing.T) {
	fakeOnPath(t)
	added := filepath.Join(t.TempDir(), "p")
	copyProject(t, added)
	other := filepath.Join(t.TempDir(), "q")
	copyProject(t, other)
	c := newChatService()
	admitChat(t, c, added)
	t.Cleanup(func() { _ = c.ServiceShutdown() })

	if _, err := c.Agents(added); err != nil {
		t.Errorf("Agents of an added folder: %v", err)
	}
	if _, err := c.ConnectedAgents(added); err != nil {
		t.Errorf("ConnectedAgents of an added folder: %v", err)
	}
	for _, call := range map[string]func(dir string) error{
		"Open":            func(dir string) error { _, err := c.Open(dir, "fake"); return err },
		"Agents":          func(dir string) error { _, err := c.Agents(dir); return err },
		"ConnectedAgents": func(dir string) error { _, err := c.ConnectedAgents(dir); return err },
	} {
		wantRunCode(t, call(other), "files.not_added")
		wantRunCode(t, call(""), "files.not_added")
	}

	bare := newChatService()
	t.Cleanup(func() { _ = bare.ServiceShutdown() })
	_, err := bare.Open(added, "fake")
	wantRunCode(t, err, "files.not_added")
}

// A qualified folder goes to its server's daemon: the agent runs there (the
// test binary playing it on the daemon's PATH), the id is <server>:<session>,
// Attach brings its events as "chat" events and Send a turn, the chat is a
// remote tab and a saved conversation until Close. A folder that server does
// not hold is refused here, and by the server if asked directly.
func TestChatRunsOnAServer(t *testing.T) {
	fakeOnPath(t)
	p, s, _, id := searchServers(t)
	dir := filepath.Join(t.TempDir(), "p")
	copyProject(t, dir)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := newChatService()
	c.dir = filepath.Join(t.TempDir(), "conversations")
	c.projects, c.servers = p, s
	ev := make(events, 64)
	c.emit = func(name string, data any) {
		if name == "chat" {
			ev <- data.(ChatEvent)
		}
	}
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	// The fixture's own agent, as if the person had allowed it for this
	// folder (TestChatOnAServerAsksBeforeTheFoldersOwnCommand covers asking).
	if err := p.trustAgent(root, "fake", []string{"desktop-fake-agent"}); err != nil {
		t.Fatal(err)
	}

	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	server, session, remote := splitID(o.ID)
	if !remote || server != id || session == "" || o.Agent != "fake" {
		t.Fatalf("opened = %+v; want an id of the form %s:<session>", o, id)
	}
	if tabs := p.remoteTabs(); len(tabs) != 1 || tabs[0] != (RemoteTab{Server: id, Kind: "chat", Session: session, Title: "fake"}) {
		t.Errorf("remoteTabs = %+v", tabs)
	}

	if err := c.Attach(o.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(o.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	u := ev.next(t, "update")
	if u.Session != o.ID || u.Seq < 1 || !strings.Contains(string(u.Event.Update), "echo: hi") {
		t.Errorf("update = %+v", u)
	}
	// The rest of the conversation goes to the server too (F8.2): it
	// answered remote.protocol {part: agents}, or "no conversation" for
	// SendBlocks, before.
	if ids, err := c.Agents(root); err != nil || len(ids) == 0 || ids[0] != "fake" {
		t.Errorf("Agents(%s) = %q, %v; want the server's fake first", root, ids, err)
	}
	if err := c.Cancel(o.ID); err != nil { // the turn waits on its permission card
		t.Fatalf("Cancel: %v", err)
	}
	if end := ev.next(t, "turn_end"); end.Event.StopReason != "cancelled" {
		t.Errorf("turn end after Cancel = %+v", end)
	}
	if err := c.SetOption(o.ID, "model", "b"); err != nil {
		t.Fatalf("SetOption: %v", err)
	}
	if st, err := c.State(o.ID); err != nil || len(st.Options) != 1 || st.Options[0].CurrentValue != "b" {
		t.Errorf("State after SetOption = %+v, %v; want model b", st, err)
	}
	if err := c.SendBlocks(o.ID, []PromptBlock{{Kind: "text", Text: "with blocks"}}); err != nil {
		t.Fatalf("SendBlocks: %v", err)
	}
	for u := ev.next(t, "update"); !strings.Contains(string(u.Event.Update), "echo: with blocks"); u = ev.next(t, "update") {
	}

	items := json.RawMessage(`[{"kind":"user","text":"hi"}]`)
	if err := c.Save(o.ID, "hi", items); err != nil {
		t.Fatal(err)
	}
	saved, err := c.Saved()
	if err != nil || len(saved) != 1 {
		t.Fatalf("Saved = %+v, %v", saved, err)
	}
	if sv := saved[0]; sv.ID != o.ID || sv.Server != id || sv.Session != session || sv.Folder != root || sv.Agent != "fake" {
		t.Errorf("saved = %+v", sv)
	}

	// Outside the folders this server holds: refused here before anything is
	// sent, and by the server when asked directly.
	_, err = c.Open(workspace.QualifyRoot(id, "/srv/other"), "fake")
	wantRunCode(t, err, "files.not_added")
	_, err = c.Agents(workspace.QualifyRoot(id, "/srv/other"))
	wantRunCode(t, err, "files.not_added")
	_, err = c.Open(workspace.QualifyRoot("0badc0de", "/srv/other"), "fake")
	wantRunCode(t, err, "files.not_added") // a server nobody saved holds no folder either
	cl, _, _, err := newRouter(nil, s).folder(root)
	if err != nil {
		t.Fatal(err)
	}
	_, err = cl.Agents().Open(callCtx(), t.TempDir(), "fake", "")
	wantRunCode(t, err, "files.not_added")

	if err := c.Detach(o.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(o.ID); err != nil {
		t.Fatal(err)
	}
	if tabs := p.remoteTabs(); len(tabs) != 0 {
		t.Errorf("remoteTabs after Close = %+v", tabs)
	}
	if saved, _ := c.Saved(); len(saved) != 0 {
		t.Errorf("Saved after Close = %+v", saved)
	}
	if err := c.Send(o.ID, "x"); err == nil {
		t.Error("Send to a closed remote conversation was taken")
	}
}

// A folder on a server asks as a local one does before its own acp.agents
// command runs there: Open is refused with agent.untrusted_command whose
// folder is the qualified root and whose command is what the server's copy
// of the config names, nothing starts, and only TrustAgentCommand with that
// exact command lets the next Open start it. A command that changed on the
// server since it was allowed is asked about again.
func TestChatOnAServerAsksBeforeTheFoldersOwnCommand(t *testing.T) {
	fakeOnPath(t)
	p, s, _, id := searchServers(t)
	dir := filepath.Join(t.TempDir(), "p")
	copyProject(t, dir)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := newChatService()
	c.dir = filepath.Join(t.TempDir(), "conversations")
	c.projects, c.servers = p, s
	t.Cleanup(func() { _ = c.ServiceShutdown() })

	_, err = c.Open(root, "fake")
	wantRunCode(t, err, "agent.untrusted_command")
	_, params := codeOf(err)
	if params["folder"] != root || params["agent"] != "fake" || params["command"] != "desktop-fake-agent" {
		t.Fatalf("params = %v; want folder %s, agent fake, command desktop-fake-agent", params, root)
	}
	if tabs := p.remoteTabs(); len(tabs) != 0 {
		t.Fatalf("remoteTabs after a refused Open = %+v; nothing should have started", tabs)
	}
	if err := c.TrustAgentCommand(root, "fake", "desktop-fake-agent --other"); err == nil {
		t.Fatal("TrustAgentCommand allowed a command that was not shown")
	}
	if err := c.TrustAgentCommand(root, "fake", "desktop-fake-agent"); err != nil {
		t.Fatalf("TrustAgentCommand: %v", err)
	}
	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatalf("Open after allowing: %v", err)
	}
	if err := c.Close(o.ID); err != nil {
		t.Fatal(err)
	}

	// The server's copy of the config changes (a git pull there).
	cfg := "acp:\n  agents:\n    fake: [desktop-fake-agent, --changed]\n"
	if err := os.WriteFile(filepath.Join(dir, ".orchestrator", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = c.Open(root, "fake")
	wantRunCode(t, err, "agent.untrusted_command")
	if _, params := codeOf(err); params["command"] != "desktop-fake-agent --changed" {
		t.Errorf("command = %q; want the changed one", params["command"])
	}
}

// Live lists the conversations still running, ordered by id, and whether a
// turn runs in each; runningTurns, for the quit question, agrees with it.
func TestLive(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c, ev := storeService(t, t.TempDir(), root)
	if got, err := c.Live(); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Live with none = %#v, %v", got, err)
	}
	a, err := c.Open(root, "fake/b")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{a.ID, b.ID}
	slices.Sort(ids)
	running := func() map[string]bool {
		t.Helper()
		got, err := c.Live()
		if err != nil || len(got) != 2 || got[0].Chat.ID != ids[0] || got[1].Chat.ID != ids[1] {
			t.Fatalf("Live = %+v, %v, want %v in that order", got, err, ids)
		}
		out := map[string]bool{}
		for _, l := range got {
			if l.Folder != root || l.AgentID != "fake" || l.Chat.Agent != "fake" || !l.Chat.Resumed || len(l.Chat.Options) != 1 {
				t.Errorf("live = %+v", l)
			}
			out[l.Chat.ID] = l.Running
		}
		return out
	}
	if r := running(); r[a.ID] || r[b.ID] || len(c.runningTurns()) != 0 {
		t.Errorf("idle: running %v, turns %+v", r, c.runningTurns())
	}
	if err := c.Send(a.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	p := ev.next(t, "permission")
	if r := running(); !r[a.ID] || r[b.ID] {
		t.Errorf("while the card waits: running %v", r)
	}
	if got := c.runningTurns(); len(got) != 1 || got[0] != (QuitChat{Agent: "fake", Folder: root}) {
		t.Errorf("runningTurns = %+v", got)
	}
	if err := c.Answer(a.ID, p.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "turn_end")
	if r := running(); r[a.ID] || r[b.ID] || len(c.runningTurns()) != 0 {
		t.Errorf("after the turn: running %v, turns %+v", r, c.runningTurns())
	}
	if err := c.Close(a.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Live(); len(got) != 1 || got[0].Chat.ID != b.ID {
		t.Errorf("Live after closing one = %+v", got)
	}
}

// A conversation on a server is live while this process is attached to it: a
// page that was loaded again finds it by Live, with whether a turn runs, and
// attaching again brings back the permission request it waits on although the
// first attachment had it (and acked it). In a new process nothing is attached,
// so Live names none and asks no server; one woken from its file is live again.
func TestLiveOnAServer(t *testing.T) {
	fakeOnPath(t)
	p, s, _, id := searchServers(t)
	dir := filepath.Join(t.TempDir(), "p")
	copyProject(t, dir)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.trustAgent(root, "fake", []string{"desktop-fake-agent"}); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(t.TempDir(), "conversations")
	process := func() (*ChatService, events) {
		c, ev := newChatService(), make(events, 64)
		c.dir, c.projects, c.servers = saved, p, s
		c.emit = func(name string, data any) {
			if name == "chat" {
				ev <- data.(ChatEvent)
			}
		}
		t.Cleanup(func() { _ = c.ServiceShutdown() })
		return c, ev
	}
	live := func(c *ChatService, want, running bool) {
		t.Helper()
		got, err := c.Live()
		if err != nil || got == nil || len(got) != map[bool]int{true: 1}[want] {
			t.Fatalf("Live = %+v, %v; want one: %v", got, err, want)
		}
		if want && got[0].Running != running {
			t.Errorf("running = %v, want %v", got[0].Running, running)
		}
	}

	c, ev := process()
	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Attach(o.ID, 0); err != nil {
		t.Fatal(err)
	}
	live(c, true, false)
	if got, _ := c.Live(); got[0].Chat.ID != o.ID || got[0].Folder != root || got[0].AgentID != "fake" || got[0].Chat.Agent != "fake" || len(got[0].Chat.Options) != 1 || !got[0].Chat.Resumed {
		t.Errorf("live = %+v", got[0])
	}
	if err := c.Send(o.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "permission")
	live(c, true, true)
	if err := c.Send(o.ID, "too soon"); err == nil {
		t.Error("a second message was taken in the middle of a turn")
	}
	live(c, true, true) // the refused message ended no turn

	// The page is loaded again.
	if err := c.Attach(o.ID, 0); err != nil {
		t.Fatal(err)
	}
	card := ev.next(t, "permission")
	if err := c.Answer(o.ID, card.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "turn_end")
	live(c, true, false)
	if err := c.Save(o.ID, "hi", json.RawMessage(`[{"kind":"user","text":"hi"}]`)); err != nil {
		t.Fatal(err)
	}

	// The app starts again.
	if err := c.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	live(c, false, false)
	c, ev = process()
	live(c, false, false)
	if err := c.Attach(o.ID, 0); err != nil {
		t.Fatal(err)
	}
	live(c, true, false)
	if got, _ := c.Live(); got[0].Folder != root || got[0].AgentID != "fake" || got[0].Chat.Agent != "fake" {
		t.Errorf("live, from its file = %+v", got[0])
	}
	if err := c.SendBlocks(o.ID, []PromptBlock{{Kind: "text", Text: "die"}}); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "ended")
	live(c, false, false) // its agent ended on its own
}

// sameIDHost is a server whose agents.open always answers session s-1.
type sameIDHost struct{ workspace.Host }

type sameIDAgents struct{ workspace.Agents }

func (sameIDHost) Agents() workspace.Agents { return sameIDAgents{} }

func (sameIDAgents) Open(context.Context, string, string, string) (Opened, error) {
	return Opened{ID: "s-1", Agent: "fake"}, nil
}

// What opening answers replaces what was known under that id: a session opened
// again after its agent ended is live. (orch's daemon never repeats an id.)
func TestOpenOnAServerReplacesAnEndedConversation(t *testing.T) {
	c := newChatService()
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	const id = "0badc0de:s-1"
	c.remote = map[string]*remoteChat{id: {ended: true}}
	c.attached = map[string]func(){id: func() {}}
	root := workspace.QualifyRoot("0badc0de", "/srv/app")
	if o, err := c.openRemote(sameIDHost{}, root, "/srv/app", "fake", ""); err != nil || o.ID != id {
		t.Fatalf("openRemote = %+v, %v", o, err)
	}
	if got, err := c.Live(); err != nil || len(got) != 1 || got[0].Chat.ID != id || got[0].Folder != root {
		t.Errorf("Live = %+v, %v; want %s", got, err, id)
	}
}
