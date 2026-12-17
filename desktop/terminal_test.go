package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// A terminal is a login shell in one of the added folders: what it prints
// comes back as events, what is typed goes in; any other folder is refused.
func TestTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	t.Setenv("SHELL", "/bin/sh")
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

	if _, err := terms.Open(t.TempDir(), 80, 24); err == nil {
		t.Error("Open in a folder that was not added was accepted")
	}

	id, err := terms.Open(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := terms.Resize(id, 100, 30); err != nil {
		t.Errorf("Resize: %v", err)
	}
	if err := terms.Write(id, "echo in-$(basename \"$PWD\")-$((40+2))\n"); err != nil {
		t.Fatal(err)
	}
	want := "in-" + filepath.Base(dir) + "-42"
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		got := out.String()
		mu.Unlock()
		if strings.Contains(got, want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("output never had %q; got %q", want, got)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := terms.Write(id, "exit\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("no exit event after exit")
	}
	if err := terms.Write(id, "x"); err == nil {
		t.Error("Write to a closed terminal was accepted")
	}
}

// recordStarts wraps startPTY for the test and returns the folder of every
// command a terminal started, in order.
func recordStarts(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var dirs []string
	old := startPTY
	startPTY = func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) {
		mu.Lock()
		dirs = append(dirs, cmd.Dir)
		mu.Unlock()
		return old(cmd, ws)
	}
	t.Cleanup(func() { startPTY = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(dirs)
	}
}

// FR-29: a terminal opens in a task worktree that passes every C1 check, and
// in an added folder as before; the shell starts in that folder.
func TestTerminalOpensInTaskWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	t.Setenv("SHELL", "/bin/sh")
	starts := recordStarts(t)
	terms := &Terminals{projects: p}
	defer func() { _ = terms.ServiceShutdown() }()

	if _, err := terms.Open(wt, 80, 24); err != nil {
		t.Fatalf("Open(worktree) = %v", err)
	}
	if _, err := terms.Open(proj, 80, 24); err != nil {
		t.Fatalf("Open(added folder) = %v", err)
	}
	if got, want := starts(), []string{wt, proj}; !reflect.DeepEqual(got, want) {
		t.Errorf("started in %v; want %v", got, want)
	}
}

// FR-4 / NFR-1: Open and OpenAgent refuse every folder Files.open refuses,
// with its coded error, start nothing, and leave the folder list alone.
func TestTerminalRefusesWhatFilesRefuses(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		name  string
		setup func(t *testing.T, proj, wt string) string
	}{
		{"a worktree of a project that is not added", func(t *testing.T, proj, _ string) string {
			other := filepath.Join(filepath.Dir(proj), "other")
			otherRepo(t, other)
			root := filepath.Join(filepath.Dir(proj), "other.worktrees", "T1")
			gitIn(t, other, "worktree", "add", "-q", root, "-b", "orch/T1")
			return root
		}},
		{"a symlinked task id", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T9")
			if err := os.Symlink(wt, root); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"the .worktrees folder itself", func(_ *testing.T, _, wt string) string {
			return filepath.Dir(wt)
		}},
		{"a path with ..", func(_ *testing.T, _, wt string) string {
			return wt + sep + ".." + sep + "T1"
		}},
		{"a plain folder under .worktrees", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T5")
			if err := os.Mkdir(root, 0o750); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"a plain folder that was not added", func(t *testing.T, _, _ string) string {
			return t.TempDir()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, proj, wt := worktreeFixture(t)
			t.Setenv("SHELL", "/bin/sh")
			root := tc.setup(t, proj, wt)
			before := p.Status().Paths
			starts := recordStarts(t)
			terms := &Terminals{projects: p}
			defer func() { _ = terms.ServiceShutdown() }()

			coded := func(what string, err error) {
				t.Helper()
				code, _ := codeOf(err)
				if code != "files.not_added" && code != "files.not_a_worktree" && code != "files.worktree_gone" {
					t.Errorf("%s(%s) = %v (code %q); want a coded refusal", what, root, err, code)
				}
			}
			id, err := terms.Open(root, 80, 24)
			if id != "" {
				t.Errorf("Open(%s) returned terminal %q", root, id)
			}
			coded("Open", err)
			id, err = terms.OpenAgent(root, "claude", 80, 24)
			if id != "" {
				t.Errorf("OpenAgent(%s) returned terminal %q", root, id)
			}
			coded("OpenAgent", err)

			if got := starts(); len(got) != 0 {
				t.Errorf("refused folders started processes in %v", got)
			}
			if after := p.Status().Paths; !reflect.DeepEqual(before, after) {
				t.Errorf("folder list changed: %v -> %v", before, after)
			}
		})
	}
}

// batchClock is a manual clock: timers fire only when the test advances it.
type batchClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*batchTimer
}

type batchTimer struct {
	at      time.Duration
	f       func()
	stopped bool
}

func (t *batchTimer) Stop() bool { t.stopped = true; return true }

func (c *batchClock) AfterFunc(d time.Duration, f func()) stream.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &batchTimer{at: c.now + d, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (c *batchClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now += d
	var due []*batchTimer
	for _, t := range c.timers {
		if !t.stopped && t.at <= c.now {
			t.stopped = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.f()
	}
}

func batchedTerminals() (*Terminals, *batchClock, *[]TerminalEvent) {
	clk := &batchClock{}
	var events []TerminalEvent
	var mu sync.Mutex
	terms := &Terminals{clock: clk, emit: func(_ string, data any) {
		mu.Lock()
		events = append(events, data.(TerminalEvent))
		mu.Unlock()
	}}
	return terms, clk, &events
}

// NFR-10: a burst of small reads is a few events with the same bytes in order,
// and the exit event follows the last data.
func TestTerminalEventsAreBatched(t *testing.T) {
	terms, clk, events := batchedTerminals()
	var want strings.Builder
	for i := 0; i < 100; i++ {
		s := fmt.Sprintf("line %d\n", i)
		want.WriteString(s)
		terms.chunk("t1", workspace.TermChunk{Data: []byte(s)})
	}
	if len(*events) != 0 {
		t.Fatalf("%d events before the deadline", len(*events))
	}
	clk.Advance(stream.TerminalBatchDelay)
	terms.chunk("t1", workspace.TermChunk{Exit: &workspace.TermExit{Reason: "exited"}})

	var got strings.Builder
	for _, e := range (*events)[:len(*events)-1] {
		b, _ := base64.StdEncoding.DecodeString(e.Data)
		got.Write(b)
	}
	if got.String() != want.String() {
		t.Errorf("bytes = %q; want %q", got.String(), want.String())
	}
	if n := len(*events) - 1; n >= 10 {
		t.Errorf("%d data events for 100 writes", n)
	}
	if last := (*events)[len(*events)-1]; !last.Exit {
		t.Errorf("last event = %+v; want the exit", last)
	}
}

// An exit flushes what is pending before it, without waiting for the deadline.
func TestTerminalExitFlushesPendingData(t *testing.T) {
	terms, _, events := batchedTerminals()
	terms.chunk("t1", workspace.TermChunk{Data: []byte("bye")})
	terms.chunk("t1", workspace.TermChunk{Exit: &workspace.TermExit{}})
	if len(*events) != 2 || (*events)[0].Data != base64.StdEncoding.EncodeToString([]byte("bye")) || !(*events)[1].Exit {
		t.Errorf("events = %+v; want the data, then the exit", *events)
	}
}

// A remote batch carries the offset of its first byte and a gap before it,
// and is acknowledged (wire Consumed) after its event is emitted.
func TestRemoteTerminalBatchAcknowledged(t *testing.T) {
	terms, clk, events := batchedTerminals()
	var acks []int64
	terms.acks = map[string]func(int64){"s:1": func(u int64) {
		if len(*events) == 0 {
			t.Error("acknowledged before the event was emitted")
		}
		acks = append(acks, u)
	}}
	terms.chunkOf("s:1", true, workspace.TermChunk{Offset: 100, Data: []byte("ab")})
	terms.chunkOf("s:1", true, workspace.TermChunk{Offset: 102, Data: []byte("cd")})
	clk.Advance(stream.TerminalBatchDelay)
	terms.chunkOf("s:1", true, workspace.TermChunk{Offset: 500, Gap: 394, Data: []byte("e")})
	clk.Advance(stream.TerminalBatchDelay)

	if len(*events) != 2 {
		t.Fatalf("events = %+v; want 2", *events)
	}
	if e := (*events)[0]; e.Offset != 100 || e.Gap != 0 || e.Data != base64.StdEncoding.EncodeToString([]byte("abcd")) {
		t.Errorf("first = %+v", e)
	}
	if e := (*events)[1]; e.Offset != 500 || e.Gap != 394 {
		t.Errorf("second = %+v", e)
	}
	if !reflect.DeepEqual(acks, []int64{104, 501}) {
		t.Errorf("acks = %v; want [104 501]", acks)
	}
}

// fakeAgentCLI puts a script named bin on PATH (before the in-process daemon
// is built, which captures its env) that prints where it runs, then echoes
// what it is typed.
func fakeAgentCLI(t *testing.T, bin string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho AGENT:$(pwd)\nexec cat\n"
	if err := os.WriteFile(filepath.Join(dir, bin), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// FR-49: OpenAgent on a remote folder starts the agent's CLI on the server,
// in that folder, found on the server's PATH; an unknown agent and a folder
// the server does not hold are refused; the tab is remembered like any
// remote terminal.
func TestOpenAgentOnARemoteFolder(t *testing.T) {
	fakeAgentCLI(t, "claude")
	p, s, _, id := searchServers(t)
	dir := t.TempDir()
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	tev := newTermEvents()
	terms := &Terminals{projects: p, servers: s, emit: tev.emit}
	t.Cleanup(func() { _ = terms.ServiceShutdown() })

	tid, err := terms.OpenAgent(root, "claude-acp", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tid, id+":") {
		t.Fatalf("OpenAgent id = %q, want %s:<id>", tid, id)
	}
	if err := terms.Attach(tid, 0); err != nil {
		t.Fatal(err)
	}
	want := dir
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		want = real
	}
	tev.until(t, tid, "agent cwd", func(out string) bool { return strings.Contains(out, "AGENT:"+want) })
	if err := terms.Write(tid, "hello\n"); err != nil {
		t.Fatal(err)
	}
	tev.until(t, tid, "echo", func(out string) bool { return strings.Contains(out, "hello") })
	var found bool
	for _, tab := range p.remoteTabs() {
		found = found || tid == qualifyID(id, tab.Session)
	}
	if !found {
		t.Errorf("remote tabs = %+v; want the agent terminal remembered", p.remoteTabs())
	}

	if _, err := terms.OpenAgent(root, "no-such-agent", 80, 24); err == nil {
		t.Error("an unknown agent was accepted")
	}
	if _, err := terms.OpenAgent(workspace.QualifyRoot(id, t.TempDir()), "claude", 80, 24); err == nil {
		t.Error("a folder outside the server's registry was accepted")
	}
}

// A terminal opened in a server's folder (⌘T, the sidebar, a worktree's
// "terminal") is a login shell on that server, in that folder, under the id
// the page attaches to (<server>:<id>), remembered with its folder, so the
// tab reopened on launch is that folder's (closing it ends the shell). A
// folder the Mac did not add on that server is refused before anything is
// sent; a local folder behaves as before (TestTerminalRefusesWhatFilesRefuses).
func TestOpenOnARemoteFolder(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	p, _ := serversEnv(t)
	wire := &wireRecorder{d: pipeDialer(t)}
	s, ev := startServers(t, p, wire, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	id := info.ID
	if err := s.Connect(id); err != nil {
		t.Fatal(err)
	}
	ev.until(t, id, "connected", stateIs("connected"))
	dir := t.TempDir()
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	tev := newTermEvents()
	terms := &Terminals{projects: p, servers: s, emit: tev.emit}
	t.Cleanup(func() { _ = terms.ServiceShutdown() })

	tid, err := terms.Open(root, 80, 24)
	if err != nil {
		t.Fatalf("Open(%s) = %v; want a shell on the server", root, err)
	}
	if !strings.HasPrefix(tid, id+":") {
		t.Fatalf("Open id = %q, want %s:<id>", tid, id)
	}
	if n := wire.count(`"term.open"`); n != 1 {
		t.Fatalf("term.open sent %d times for one Open; the recorder does not see the wire", n)
	}
	if err := terms.Attach(tid, 0); err != nil {
		t.Fatal(err)
	}
	want := dir
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		want = real
	}
	if err := terms.Write(tid, "echo CWD:$(pwd -P)\n"); err != nil {
		t.Fatal(err)
	}
	tev.until(t, tid, "shell cwd", func(out string) bool { return strings.Contains(out, "CWD:"+want) })
	wantTab := RemoteTab{Server: id, Kind: "terminal", Session: strings.TrimPrefix(tid, id+":"), Title: "Dev", Root: root}
	if tabs := p.remoteTabs(); !slices.Contains(tabs, wantTab) {
		t.Errorf("remote tabs = %+v; want %+v, the folder's terminal remembered with its folder", tabs, wantTab)
	}
	if err := terms.Close(tid); err != nil {
		t.Errorf("Close(%s) = %v", tid, err)
	}

	other := workspace.QualifyRoot(id, t.TempDir())
	if got, err := terms.Open(other, 80, 24); err == nil || got != "" {
		t.Errorf("Open(%s) = %q, %v; want the folder refused", other, got, err)
	} else if code, _ := codeOf(err); code != "files.not_added" {
		t.Errorf("Open(%s) refused with %v (code %q); want files.not_added", other, err, code)
	}
	if n := wire.count(`"term.open"`); n != 1 {
		t.Errorf("term.open sent %d times; want none for the folder this Mac did not add", n-1)
	}
}

// wireRecorder is a dialer that keeps what the client writes to the daemon,
// so a test can tell whether a request was sent at all.
type wireRecorder struct {
	d   sshx.Dialer
	mu  sync.Mutex
	out bytes.Buffer
}

func (w *wireRecorder) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	c, err := w.d.Dial(ctx, target)
	if err != nil {
		return nil, err
	}
	return recordedConn{c, w}, nil
}

// count is how many times s was written so far.
func (w *wireRecorder) count(s string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Count(w.out.String(), s)
}

type recordedConn struct {
	io.ReadWriteCloser
	w *wireRecorder
}

func (c recordedConn) Write(b []byte) (int, error) {
	c.w.mu.Lock()
	c.w.out.Write(b)
	c.w.mu.Unlock()
	return c.ReadWriteCloser.Write(b)
}
