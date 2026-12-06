package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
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

	mu   sync.Mutex
	open map[string]struct{} // ids this window started and has not seen end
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
}

func init() { application.RegisterEvent[TerminalEvent]("terminal") }

// startPTY starts a terminal's command; tests wrap it to see which commands
// start and in which folder.
var startPTY = pty.StartWithSize

// newLocalHost is this machine's workspace host, for the desktop's terminals:
// every start goes through startPTY.
func newLocalHost() workspace.Host {
	home, _ := os.UserHomeDir()
	name, _ := os.Hostname()
	return local.NewWithStart(local.Options{Home: home, Hostname: name},
		func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) { return startPTY(cmd, ws) })
}

// term is the host's terminals.
func (t *Terminals) term() workspace.Terminals {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.host == nil {
		t.host = newLocalHost()
	}
	return t.host.Terminals()
}

// Open is bound: starts the shell (Prefs, $SHELL, zsh) as a login shell in dir, sized
// cols×rows, and returns its id. dir must be an added folder or one of its
// task worktrees (allowedDir).
func (t *Terminals) Open(dir string, cols, rows int) (string, error) {
	return t.start(dir, []string{t.shell(), "-l"}, cols, rows)
}

// OpenAgent is bound: like Open, but the terminal runs agent's CLI (an id the
// agent picker lists, e.g. "claude-acp", or a CLI id) instead of a shell: its
// binary by full path, no arguments, never through a shell. The tab ends when
// the CLI exits.
func (t *Terminals) OpenAgent(dir, agent string, cols, rows int) (string, error) {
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

// allowedDir admits dir only as Files.open does: an added folder, or a task
// worktree that passes every check of taskWorktree. Anything else gets
// Files.open's coded refusal (files.not_added, files.not_a_worktree,
// files.worktree_gone). The root it opens is only proof, closed at once.
func (t *Terminals) allowedDir(dir string) error {
	r, err := (&Files{projects: t.projects}).open(dir)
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
func (t *Terminals) chunk(id string, c workspace.TermChunk) {
	if len(c.Data) > 0 || c.Gap > 0 {
		t.send(TerminalEvent{ID: id, Data: base64.StdEncoding.EncodeToString(c.Data), Gap: c.Gap})
	}
	if c.Exit != nil {
		t.forget(id)
		t.send(TerminalEvent{ID: id, Exit: true})
	}
}

func (t *Terminals) send(e TerminalEvent) {
	if t.emit != nil {
		t.emit("terminal", e)
	}
}

// Write is bound: what was typed into terminal id.
func (t *Terminals) Write(id, data string) error {
	return t.term().Write(context.Background(), id, []byte(data))
}

// Resize is bound: the terminal's new size in cells.
func (t *Terminals) Resize(id string, cols, rows int) error {
	return t.term().Resize(context.Background(), id, workspace.Size{Cols: cols, Rows: rows})
}

// Close is bound: ends terminal id's shell (its tab closed).
func (t *Terminals) Close(id string) error {
	if err := t.term().Close(context.Background(), id); err != nil && !errors.Is(err, local.ErrNoTerminal) {
		return err
	}
	return nil // or already gone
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
