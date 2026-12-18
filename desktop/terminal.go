package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// Terminals are the window's shells (bound as a service): a login shell on a
// pseudo-terminal in one of the added folders, one per terminal tab, ended
// with its tab or with the app. The shells run on the local workspace host
// (internal/workspace/local); this service admits the folder and turns the
// host's chunks into events.
type Terminals struct {
	projects *Projects
	emit     func(name string, data any)

	// host runs the shells: this machine's local host (main.go builds it;
	// term builds one on first use when a test did not).
	host workspace.Host

	// servers is where remote ids go (<server>:<id>); nil routes everything
	// to this Mac.
	servers *Servers

	mu       sync.Mutex
	open     map[string]struct{} // ids this window started and has not seen end
	attached map[string]func()   // remote ids with a live attachment, by detach

	// clock times the output batches (nil: the wall clock); tests inject one.
	clock stream.Clock
	// streams batches each terminal's output, by id (NFR-10).
	streams map[string]*termStream
	// acks tells the remote side of id how far the page was sent, by id.
	acks map[string]func(upTo int64)
}

// consumer is what a remote side's terminals add: telling the server how many
// bytes of a stream the page has been sent (wire Consumed), so it can trim and
// pace what it holds. The local side has nothing to acknowledge.
type consumer interface {
	Consumed(ctx context.Context, id string, upTo int64)
}

// termStream is one terminal's output batcher. Chunks are contiguous except
// where a Gap says bytes were skipped; next is the stream offset of the first
// byte of the next batch, gap what to report with it.
type termStream struct {
	b      *stream.Batcher
	mu     sync.Mutex
	inited bool
	next   int64
	gap    int64
}

// TerminalEvent is what a shell printed (Data, base64: a read can split a
// UTF-8 character, which JSON text would mangle) or that it ended (Exit).
type TerminalEvent struct {
	ID   string `json:"id"`
	Data string `json:"data,omitempty"`
	Exit bool   `json:"exit,omitempty"`
	// Gap is how many bytes of the stream the host could not deliver before
	// this event's Data (what it held while nobody listened passed its cap),
	// so the page knows the stream is incomplete; an event may carry only a
	// Gap.
	Gap int64 `json:"gap,omitempty"`
	// Offset is where Data starts in the session's stream, Code how it
	// ended (Exit) and Reason why: filled for remote terminals only.
	Offset int64  `json:"offset,omitempty"`
	Code   *int   `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func init() { application.RegisterEvent[TerminalEvent]("terminal") }

// startPTY starts a terminal's command; tests wrap it to see which commands
// start and in which folder.
var startPTY = pty.StartWithSize

// newLocalHost is this machine's workspace host, for the desktop's terminals
// and a local project's run panel: it admits what projects added
// (Projects.portfolioRoots; nil admits nothing), every start goes through
// startPTY, and a run.start runs this Mac's orch (orchBin: the bundled
// build, else PATH's) as `orch run --project-root <root>`, detached, its log
// under ~/.orch/workspace/runs (local/runs.go), as a server's daemon does.
// The orch is resolved at each run.start, as init.go and chat.go do, not
// here: main builds this host before the window, and the first resolve
// unpacks the bundled build.
func newLocalHost(projects *Projects) workspace.Host {
	home, _ := os.UserHomeDir()
	name, _ := os.Hostname()
	var roots local.Roots
	if projects != nil {
		roots = projects.roots
	}
	return local.NewWithStart(local.Options{Home: home, Hostname: name, Roots: roots, OrchBin: orchCommand, OrchBinFunc: orchBin},
		func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) { return startPTY(cmd, ws) })
}

// localHost is this Mac's host.
func (t *Terminals) localHost() workspace.Host {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.host == nil {
		t.host = newLocalHost(t.projects)
	}
	return t.host
}

// term is the host's terminals.
func (t *Terminals) term() workspace.Terminals { return t.localHost().Terminals() }

// route is the terminals that own id and the id on them; remote is true for
// a <server>:<id> id. With no servers every id is this Mac's.
func (t *Terminals) route(id string) (terms workspace.Terminals, plain string, remote bool, err error) {
	if t.servers == nil {
		if id == "" {
			return nil, "", false, badTarget(id)
		}
		return t.term(), id, false, nil
	}
	h, plain, err := newRouter(t.localHost(), t.servers).parseID(id)
	if err != nil {
		return nil, "", false, err
	}
	_, _, remote = splitID(id)
	return h.Terminals(), plain, remote, nil
}

// OpenHome is bound: a login shell in the home of server (a saved server id,
// connected), sized cols×rows. It returns the qualified id; Attach shows its
// output.
func (t *Terminals) OpenHome(server string, cols, rows int) (string, error) {
	if t.servers == nil {
		return "", badTarget(server)
	}
	h, err := newRouter(t.localHost(), t.servers).server(server, server)
	if err != nil {
		return "", err
	}
	// The server starts a terminal in home only when asked for home by name
	// (#815): this is the one place the Mac asks; a folder's terminal and an
	// agent's (openRemote) never do.
	ctx := workspace.WithHomeTerminal(context.Background())
	id, err := h.Terminals().Open(ctx, "", nil, workspace.Size{Cols: cols, Rows: rows})
	if err != nil {
		return "", err
	}
	t.rememberTab(server, id, "", "")
	return qualifyID(server, id), nil
}

// rememberTab records remote terminal session of server in desktop.json, to
// reopen on launch (D21); title "" keeps the one it has, or names the server.
// root is the server folder it runs in, "" for a home terminal or for one
// re-remembered on attach, which keeps the root it has.
// A failed write is logged: the terminal runs, only its reopening is lost.
func (t *Terminals) rememberTab(server, session, title, root string) {
	if tab, ok := t.tabOf(server, session); ok {
		if title == "" {
			title = tab.Title
		}
		if root == "" {
			root = tab.Root
		}
	}
	if title == "" {
		if srv, ok := t.projects.savedServer(server); ok {
			title = srv.Name
		}
	}
	if err := t.projects.addRemoteTab(RemoteTab{Server: server, Kind: "terminal", Session: session, Title: title, Root: root}); err != nil {
		log.Printf("orch-desktop: remembering the terminal %s:%s: %v", server, session, err)
	}
}

// forgetTab drops the remote tab of the qualified terminal id, if it is one.
func (t *Terminals) forgetTab(id string) {
	server, session, remote := splitID(id)
	if !remote {
		return
	}
	if err := t.projects.removeRemoteTab(server, session); err != nil {
		log.Printf("orch-desktop: forgetting the terminal %s: %v", id, err)
	}
}

// tabOf is the saved remote tab of session on server.
func (t *Terminals) tabOf(server, session string) (RemoteTab, bool) {
	for _, tab := range t.projects.remoteTabs() {
		if tab.Server == server && tab.Session == session {
			return tab, true
		}
	}
	return RemoteTab{}, false
}

// Attach is bound: sends terminal id's stream from offset from, the backlog
// then what it prints, as "terminal" events. Attaching again replaces the
// earlier attachment.
func (t *Terminals) Attach(id string, from int64) error {
	terms, plain, remote, err := t.route(id)
	if err != nil {
		return err
	}
	t.closeStream(id) // a new attachment replays from `from`: start its batches afresh
	if c, ok := terms.(consumer); ok && remote {
		t.mu.Lock()
		if t.acks == nil {
			t.acks = map[string]func(int64){}
		}
		t.acks[id] = func(upTo int64) { c.Consumed(context.Background(), plain, upTo) }
		t.mu.Unlock()
	}
	detach, err := terms.Attach(context.Background(), plain, from, func(c workspace.TermChunk) { t.chunkOf(id, remote, c) })
	if err != nil {
		return err
	}
	if remote {
		t.mu.Lock()
		if t.attached == nil {
			t.attached = map[string]func(){}
		}
		t.attached[id] = detach
		t.mu.Unlock()
		server, session, _ := splitID(id)
		t.rememberTab(server, session, "", "") // keeps the root it was remembered with
	}
	return nil
}

// Detach is bound: stops the events of terminal id without ending it (a tab
// unmounting).
func (t *Terminals) Detach(id string) error {
	if _, _, _, err := t.route(id); err != nil {
		return err
	}
	t.mu.Lock()
	detach := t.attached[id]
	delete(t.attached, id)
	t.mu.Unlock()
	if detach != nil {
		detach()
	}
	t.closeStream(id) // what was already read still reaches the page
	return nil
}

// Open is bound: starts the shell (Prefs, $SHELL, zsh) as a login shell in dir, sized
// cols×rows, and returns its id. dir must be an added folder or one of its
// task worktrees (allowedDir). A remote dir (a folder this Mac added on a
// server, or a task worktree under one) gets the server's login shell there,
// under the qualified id <server>:<id> the page attaches to; it is
// remembered like a home terminal and survives a drop.
func (t *Terminals) Open(dir string, cols, rows int) (string, error) {
	if h, path, remote, err := newRouter(t.localHost(), t.servers).folder(dir); remote {
		if err != nil {
			return "", err
		}
		return t.openRemote(h, dir, path, nil, cols, rows)
	}
	return t.start(dir, []string{t.shell(), "-l"}, cols, rows)
}

// OpenAgent is bound: like Open, but the terminal runs agent's CLI (an id the
// agent picker lists, e.g. "claude-acp", or a CLI id) instead of a shell: its
// binary by full path, no arguments, never through a shell. The tab ends when
// the CLI exits.
func (t *Terminals) OpenAgent(dir, agent string, cols, rows int) (string, error) {
	if h, path, remote, err := newRouter(t.localHost(), t.servers).folder(dir); remote {
		if err != nil {
			return "", err
		}
		return t.openRemoteAgent(h, dir, path, agent, cols, rows)
	}
	if err := t.allowedDir(dir); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	argv, err := agentTerminalArgv(home, agent)
	if err != nil {
		return "", err
	}
	return t.start(dir, argv, cols, rows)
}

// openRemoteAgent starts agent's CLI on the server that serves root, in path:
// the bare CLI name from the agent table, argv only, looked up on the
// server's PATH and admitted by the server. An unknown agent is refused here,
// before anything is sent. It behaves as Open of a home terminal: the tab is
// remembered and the terminal survives a drop.
func (t *Terminals) openRemoteAgent(h workspace.Host, root, path, agent string, cols, rows int) (string, error) {
	bin, ok := local.AgentCLIBin(agent)
	if !ok {
		return "", fmt.Errorf("orch does not know a terminal CLI for agent %q", agent)
	}
	return t.openRemote(h, root, path, []string{bin}, cols, rows)
}

// openRemote starts argv (nil: the server's login shell) on the server that
// serves root, in path, remembers the tab with root (closing it ends the
// shell, as a local one) and returns the qualified id.
func (t *Terminals) openRemote(h workspace.Host, root, path string, argv []string, cols, rows int) (string, error) {
	server, _, _, err := workspace.ParseRoot(root)
	if err != nil {
		return "", err
	}
	id, err := h.Terminals().Open(context.Background(), path, argv, workspace.Size{Cols: cols, Rows: rows})
	if err != nil {
		return "", err
	}
	t.rememberTab(server, id, "", root)
	return qualifyID(server, id), nil
}

// allowedDir admits dir only as Files.open does: an added folder, or a task
// worktree that passes every check of taskWorktree. The local host admits it
// (local.Admitter); a host that does not admit itself (a test's fake) gets
// Files.open, the same admission over the same roots. Anything else gets the
// coded refusal (files.not_added, files.not_a_worktree, files.worktree_gone).
// The root it opens is only proof, closed at once.
func (t *Terminals) allowedDir(dir string) error {
	var r *os.Root
	var err error
	if a, ok := t.localHost().(local.Admitter); ok {
		r, err = a.Admit(context.Background(), dir)
	} else {
		r, err = (&Files{projects: t.projects}).open(dir)
	}
	if err != nil {
		return err
	}
	return r.Close()
}

// start runs argv in dir, an added folder or a task worktree, and sends the
// page what it prints.
func (t *Terminals) start(dir string, argv []string, cols, rows int) (string, error) {
	if err := t.allowedDir(dir); err != nil {
		return "", err
	}
	terms := t.term()
	ctx := context.Background()
	id, err := terms.Open(ctx, dir, argv, workspace.Size{Cols: cols, Rows: rows})
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	if t.open == nil {
		t.open = map[string]struct{}{}
	}
	t.open[id] = struct{}{}
	t.mu.Unlock()

	if _, err := terms.Attach(ctx, id, 0, func(c workspace.TermChunk) { t.chunk(id, c) }); err != nil {
		err = fmt.Errorf("attaching terminal %s: %w", id, err)
		// Nobody would see what it prints: hang it up. If that fails too it
		// may still run, so the window keeps its id for ServiceShutdown.
		if cerr := terms.Close(ctx, id); cerr != nil && !errors.Is(cerr, local.ErrNoTerminal) {
			return "", errors.Join(err, fmt.Errorf("closing terminal %s: %w", id, cerr))
		}
		t.forget(id)
		return "", err
	}
	return id, nil
}

// forget drops id from the shells the window ends at shutdown.
func (t *Terminals) forget(id string) {
	t.mu.Lock()
	delete(t.open, id)
	t.mu.Unlock()
}

// shell is the Settings page's shell, else $SHELL, else zsh.
func (t *Terminals) shell() string {
	if sh := t.projects.Prefs().Shell; sh != "" {
		return sh
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	return "/bin/zsh"
}

// chunk sends the page what terminal id printed (base64, see TerminalEvent),
// or that it ended, after which the window forgets it.
func (t *Terminals) chunk(id string, c workspace.TermChunk) { t.chunkOf(id, false, c) }

// chunkOf is chunk for a local or, with remote, a remote terminal, whose
// events also say the stream offset and how it ended. Output goes through the
// terminal's batcher (16 ms / 32 KiB, NFR-10), so a burst of small reads is
// one event; a gap or the exit flushes what is pending first, which keeps the
// events in stream order and the exit after the last data.
func (t *Terminals) chunkOf(id string, remote bool, c workspace.TermChunk) {
	ts := t.streamOf(id, remote)
	if c.Gap > 0 {
		ts.b.Flush()
	}
	ts.mu.Lock()
	if !ts.inited || c.Gap > 0 {
		ts.inited = true
		ts.next = c.Offset
	}
	ts.gap += c.Gap
	onlyGap := len(c.Data) == 0 && ts.gap > 0
	ts.mu.Unlock()
	if len(c.Data) > 0 {
		_, _ = ts.b.Write(c.Data)
	} else if onlyGap {
		ts.b.Flush() // a gap alone is still reported
		ts.emitGap(t, id, remote)
	}
	if c.Exit != nil {
		t.closeStream(id)
		t.forget(id)
		t.mu.Lock()
		delete(t.acks, id)
		t.mu.Unlock()
		e := TerminalEvent{ID: id, Exit: true}
		if remote {
			code := c.Exit.Code
			e.Code, e.Reason = &code, c.Exit.Reason
			t.mu.Lock()
			delete(t.attached, id)
			t.mu.Unlock()
			t.forgetTab(id) // its session is over: nothing to reopen
		}
		t.send(e)
	}
}

// emitGap sends a gap that no data followed.
func (ts *termStream) emitGap(t *Terminals, id string, remote bool) {
	ts.mu.Lock()
	gap, off := ts.gap, ts.next
	ts.gap = 0
	ts.mu.Unlock()
	if gap == 0 {
		return
	}
	e := TerminalEvent{ID: id, Gap: gap}
	if remote {
		e.Offset = off
	}
	t.send(e)
}

// streamOf is terminal id's batcher, made on first use.
func (t *Terminals) streamOf(id string, remote bool) *termStream {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ts := t.streams[id]; ts != nil {
		return ts
	}
	if t.streams == nil {
		t.streams = map[string]*termStream{}
	}
	ts := &termStream{}
	ts.b = stream.NewBatcher(stream.TerminalBatch, t.clock, func(data []byte) {
		ts.mu.Lock()
		off, gap := ts.next, ts.gap
		ts.next += int64(len(data))
		ts.gap = 0
		ts.mu.Unlock()
		e := TerminalEvent{ID: id, Data: base64.StdEncoding.EncodeToString(data), Gap: gap}
		if remote {
			e.Offset = off
		}
		t.send(e)
		if remote {
			t.acknowledge(id, off+int64(len(data)))
		}
	})
	t.streams[id] = ts
	return ts
}

// closeStream flushes and drops terminal id's batcher.
func (t *Terminals) closeStream(id string) {
	t.mu.Lock()
	ts := t.streams[id]
	delete(t.streams, id)
	t.mu.Unlock()
	if ts != nil {
		_ = ts.b.Close()
	}
}

// acknowledge tells a remote side the page has been sent the stream of id up
// to upTo, after the event that carried those bytes was emitted.
func (t *Terminals) acknowledge(id string, upTo int64) {
	t.mu.Lock()
	ack := t.acks[id]
	t.mu.Unlock()
	if ack != nil {
		ack(upTo)
	}
}

func (t *Terminals) send(e TerminalEvent) {
	if t.emit != nil {
		t.emit("terminal", e)
	}
}

// Write is bound: what was typed into terminal id.
func (t *Terminals) Write(id, data string) error {
	terms, plain, _, err := t.route(id)
	if err != nil {
		return err
	}
	return terms.Write(context.Background(), plain, []byte(data))
}

// Resize is bound: the terminal's new size in cells.
func (t *Terminals) Resize(id string, cols, rows int) error {
	terms, plain, _, err := t.route(id)
	if err != nil {
		return err
	}
	return terms.Resize(context.Background(), plain, workspace.Size{Cols: cols, Rows: rows})
}

// Close is bound: ends terminal id's shell (its tab closed).
func (t *Terminals) Close(id string) error {
	terms, plain, remote, err := t.route(id)
	if err != nil {
		return err
	}
	err = terms.Close(context.Background(), plain)
	if err != nil && errors.Is(err, local.ErrNoTerminal) {
		err = nil // already gone
	}
	if remote {
		// Only a server out of reach keeps the tab: the shell may still run
		// there. Any other answer, "no such session" included, ends it.
		if code, _ := codeOf(err); code != "remote.offline" {
			t.forgetTab(id)
		}
	}
	return err
}

// ServiceShutdown ends every shell the window started.
func (t *Terminals) ServiceShutdown() error {
	t.mu.Lock()
	ids := make([]string, 0, len(t.open))
	for id := range t.open {
		ids = append(ids, id)
	}
	t.mu.Unlock()
	var errs []error
	for _, id := range ids {
		errs = append(errs, t.Close(id))
	}
	return errors.Join(errs...)
}
