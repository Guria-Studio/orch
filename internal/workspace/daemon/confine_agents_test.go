package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F8.2.T4: the agent half of the raw-RPC confinement suite (NFR-5, D20; arch
// 002 *Risks / Confinement gaps*). Like confine_test.go it talks to a
// loopback daemon with bare wire calls, so nothing on the Mac's side can be
// what refuses. Every folder an agent is asked for holds a config.yaml naming
// the test binary as the agent "fake": were admission missing, the agent
// would start there, and fakeAgent's marker (the pid file it writes as it
// starts) would exist. Each case asserts the coded refusal of agents.open,
// agents.ids and agents.list, that the marker was never created, that no
// session was registered, and that no canary outside the folder changed.

// agentConfineWorld is the server's disk: P, the orch project the registry
// names; Q, one it does not name, with a real task worktree T1; outside, a
// folder holding the canary; symlinks out of P and under P.worktrees. Every
// one of them is an agent folder.
type agentConfineWorld struct {
	p, q, outside string
	canary        string
	secret        []byte
	marker        string // fakeAgent's pid file: it exists once an agent started
	snap          snapshot
	snapOutside   snapshot
}

// agentConfineFixture is a daemon whose agents are the test binary, writing
// marker as they start, a raw wire connection that synced P only, and the
// world on disk.
func agentConfineFixture(t *testing.T) (fixture, *wire.Conn, *agentConfineWorld) {
	t.Helper()
	base := realTemp(t)
	w := &agentConfineWorld{
		p:       filepath.Join(base, "p"),
		q:       filepath.Join(base, "q"),
		outside: filepath.Join(base, "outside"),
		secret:  []byte("CANARY-agent-5e1b-do-not-leak"),
		marker:  filepath.Join(base, "marker", "agent.pid"),
	}
	if err := os.MkdirAll(filepath.Dir(w.marker), 0o700); err != nil {
		t.Fatal(err)
	}
	w.canary = filepath.Join(w.outside, "canary.png")
	mustWrite(t, w.canary, w.secret)
	mustWrite(t, filepath.Join(w.p, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	mustWrite(t, filepath.Join(w.p, "inside.txt"), []byte("inside\n"))
	mustWrite(t, filepath.Join(w.q, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	qwt := fakeWorktree(t, w.q, "T1")
	mustWrite(t, filepath.Join(qwt, "canary.png"), w.secret)
	for _, dir := range []string{w.p, w.q, qwt, w.outside} {
		agentConfig(t, dir)
	}
	// Out of P: a folder link to outside, a file link to the canary, and a
	// link under P.worktrees where a task worktree would be.
	if err := os.Symlink(w.outside, filepath.Join(w.p, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.canary, filepath.Join(w.p, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(w.p+".worktrees", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.outside, filepath.Join(w.p+".worktrees", "T9")); err != nil {
		t.Fatal(err)
	}
	w.snap = fileSnapshot(t, w.canary)
	w.snapOutside = dirSnapshot(t, w.outside)

	t.Setenv(fakeAgentEnv, "1")
	t.Setenv(fakePIDEnv, w.marker)
	f := startDaemon(t)
	t.Setenv(fakeAgentEnv, "") // the test's own children are not agents
	c, _ := dial(t, f.sock)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: confineClient, Folders: []string{w.p}}, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Admitted) != 1 || res.Admitted[0] != w.p || len(res.Refused) != 0 {
		t.Fatalf("folders.sync = %+v; want P admitted", res)
	}
	return f, c, w
}

// agentConfig makes dir an agent folder: its config.yaml names the test
// binary as the agent "fake" (acp.agents), as agentFolder does.
func agentConfig(t *testing.T, dir string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argv, _ := json.Marshal([]string{exe, "-test.run=^$"})
	mustWrite(t, filepath.Join(dir, ".orchestrator", "config.yaml"), []byte("acp:\n  agents:\n    fake: "+string(argv)+"\n"))
}

// noAgentStarted fails when fakeAgent's marker exists: an agent process ran.
func (w *agentConfineWorld) noAgentStarted(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(w.marker); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("fakeAgent's marker %s exists (%v): an agent started outside the folders", w.marker, err)
	}
}

// untouched fails when the canary or the outside folder changed.
func (w *agentConfineWorld) untouched(t *testing.T) {
	t.Helper()
	if got := fileSnapshot(t, w.canary); !bytes.Equal(got.content, w.snap.content) || !got.mod.Equal(w.snap.mod) {
		t.Errorf("canary changed: %q at %v", got.content, got.mod)
	}
	if got := dirSnapshot(t, w.outside); !slices.Equal(got.names, w.snapOutside.names) {
		t.Errorf("outside folder changed: %v, was %v", got.names, w.snapOutside.names)
	}
}

// refusedCoded asserts err is one of the coded refusals want, and that
// neither the answer nor the error carries the secret.
func (w *agentConfineWorld) refusedCoded(t *testing.T, what string, out json.RawMessage, err error, want ...string) {
	t.Helper()
	if bytes.Contains(out, w.secret) {
		t.Errorf("%s: the answer carries the canary: %s", what, out)
	}
	if err == nil {
		t.Errorf("%s = %s, want a refusal %v", what, out, want)
		return
	}
	if strings.Contains(err.Error(), string(w.secret)) {
		t.Errorf("%s: the error carries the canary: %v", what, err)
	}
	code, _ := workspace.CodeOf(err)
	if !slices.Contains(want, code) {
		t.Errorf("%s: %v (code %q), want one of %v", what, err, code, want)
	}
}

// agentMethods is every agents.* method that takes a folder, called on dir;
// agents.open sends the folder's command as trusted, so admission alone is
// what can refuse it.
func agentMethods(dir string) []struct {
	method string
	params any
} {
	exe, _ := os.Executable()
	trustedArgv := []string{exe, "-test.run=^$"} // fakeArgv
	return []struct {
		method string
		params any
	}{
		{wire.MethodAgentsOpen, agentsOpenParams{Dir: dir, Spec: "fake", Trusted: trustedArgv}},
		{wire.MethodAgentsIDs, agentsDirParams{Dir: dir}},
		{wire.MethodAgentsList, agentsDirParams{Dir: dir}},
	}
}

// refusesAgents calls every agent method on each dir and wants each refused
// with one of codes, no agent started and no session registered.
func (w *agentConfineWorld) refusesAgents(t *testing.T, c *wire.Conn, dirs []string, codes ...string) {
	t.Helper()
	for _, dir := range dirs {
		for _, m := range agentMethods(dir) {
			out, err := raw(t, c, m.method, m.params)
			w.refusedCoded(t, m.method+"("+dir+")", out, err, codes...)
		}
	}
	noSessions(t, c)
	w.noAgentStarted(t)
	w.untouched(t)
}

func TestAgentConfinementAgainstRawRPC(t *testing.T) {
	notAdded := []string{"files.not_added"}

	t.Run("directory outside the folders", func(t *testing.T) {
		_, c, w := agentConfineFixture(t)
		w.refusesAgents(t, c, []string{
			w.outside, w.p + "/../outside", "outside", "", "/", filepath.Dir(w.p),
			w.p + "/", w.p + "/.", filepath.Join(w.p, ".orchestrator"),
		}, notAdded...)
	})

	t.Run("through a symlink out", func(t *testing.T) {
		_, c, w := agentConfineFixture(t)
		w.refusesAgents(t, c, []string{
			filepath.Join(w.p, "linkdir"),
			filepath.Join(w.p, "link.png"),
		}, notAdded...)
		w.refusesAgents(t, c, []string{filepath.Join(w.p+".worktrees", "T9")}, "files.not_a_worktree")
	})

	t.Run("worktree of a project not in the registry", func(t *testing.T) {
		_, c, w := agentConfineFixture(t)
		w.refusesAgents(t, c, []string{filepath.Join(w.q+".worktrees", "T1"), w.q}, notAdded...)
	})

	t.Run("mention block resolving outside the folder", func(t *testing.T) {
		f, c, w := agentConfineFixture(t)
		// The one agent the suite starts, in P itself: its marker is
		// removed, so any other start would write it again.
		var opened workspace.Opened
		if err := c.Call(ctxT(t), wire.MethodAgentsOpen, agentsOpenParams{Dir: w.p, Spec: "fake", Trusted: fakeArgv(t)}, &opened); err != nil {
			t.Fatalf("agents.open(P): %v", err)
		}
		if err := os.Remove(w.marker); err != nil {
			t.Fatalf("the agent in P wrote no marker: %v", err)
		}
		for _, rel := range []string{
			w.canary,                // absolute
			"../outside/canary.png", // ..
			"linkdir/canary.png",    // through the folder link
			"link.png",              // the file link
			"linkdir",               // the folder link itself
		} {
			blocks := []workspace.PromptBlock{
				{Kind: "text", Text: "LEAK-PROBE read this"},
				{Kind: "resource_link", Path: rel},
			}
			out, err := raw(t, c, wire.MethodChatSendBlocks, chatSendBlocksParams{ID: opened.ID, Blocks: blocks})
			w.refusedMention(t, "chat.sendBlocks(@"+rel+")", out, err)
		}
		// Nothing reached the agent: the next prompt's echo is the first
		// message in the conversation, and no event names the probe.
		if err := c.Call(ctxT(t), wire.MethodChatSend, chatSendParams{ID: opened.ID, Text: "ping"}, nil); err != nil {
			t.Fatalf("chat.send: %v", err)
		}
		waitLog(t, f, opened.ID, "echo: ping", func(cl *chatLog) bool { return logHas(cl, "echo: ping") })
		cl := logOf(t, f, opened.ID)
		for _, e := range cl.log.ReadFrom(1) {
			if bytes.Contains(e.Data, []byte("LEAK-PROBE")) || bytes.Contains(e.Data, w.secret) ||
				bytes.Contains(e.Data, []byte(w.outside)) {
				t.Errorf("the conversation carries a refused mention: %s", e.Data)
			}
		}
		w.noAgentStarted(t)
		w.untouched(t)
		if err := c.Call(ctxT(t), wire.MethodChatClose, chatIDParams{ID: opened.ID}, nil); err != nil {
			t.Fatalf("chat.close: %v", err)
		}
	})

	t.Run("an added folder is admitted", func(t *testing.T) {
		// The control: the refusals above are admission's, not a method
		// that refuses everything.
		_, c, w := agentConfineFixture(t)
		var ids []string
		if err := c.Call(ctxT(t), wire.MethodAgentsIDs, agentsDirParams{Dir: w.p}, &ids); err != nil || len(ids) == 0 || ids[0] != "fake" {
			t.Fatalf("agents.ids(P) = %v, %v; want fake first", ids, err)
		}
		_, err := raw(t, c, wire.MethodAgentsList, agentsDirParams{Dir: w.p})
		if code, _ := workspace.CodeOf(err); code == "files.not_added" || code == "files.not_a_worktree" {
			t.Fatalf("agents.list(P) refused P: %v", err)
		}
		w.noAgentStarted(t)
	})
}

// refusedMention asserts a mention leaving the folder is refused, as a path
// leaving an admitted root is everywhere else (confine_test.go's escapes),
// without the secret.
func (w *agentConfineWorld) refusedMention(t *testing.T, what string, out json.RawMessage, err error) {
	t.Helper()
	if bytes.Contains(out, w.secret) {
		t.Errorf("%s: the answer carries the canary: %s", what, out)
	}
	if err == nil {
		t.Errorf("%s = %s, want a refusal of a mention leaving the folder", what, out)
		return
	}
	if strings.Contains(err.Error(), string(w.secret)) {
		t.Errorf("%s: the error carries the canary: %v", what, err)
	}
	mentionEscapes := append(slices.Clone(escapes), "a mention must be a path inside the folder")
	if !slices.ContainsFunc(mentionEscapes, func(e string) bool { return strings.Contains(err.Error(), e) }) {
		t.Errorf("%s: %v, want one of %q", what, err, mentionEscapes)
	}
}

// logHas reports whether an update event in cl holds text.
func logHas(cl *chatLog, text string) bool {
	for _, e := range cl.log.ReadFrom(1) {
		var ev chat.Event
		if json.Unmarshal(e.Data, &ev) == nil && ev.Kind == "update" && strings.Contains(string(ev.Update), text) {
			return true
		}
	}
	return false
}
