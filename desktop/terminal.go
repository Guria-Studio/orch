package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Terminals are the window's shells (bound as a service): a login shell on a
// pseudo-terminal in one of the added folders, one per terminal tab, ended
// with its tab or with the app.
type Terminals struct {
	projects *Projects
	emit     func(name string, data any)

	mu   sync.Mutex
	next int
	open map[string]*shell
}

type shell struct {
	cmd *exec.Cmd
	pty *os.File
}

// TerminalEvent is what a shell printed (Data, base64: a read can split a
// UTF-8 character, which JSON text would mangle) or that it ended (Exit).
type TerminalEvent struct {
	ID   string `json:"id"`
	Data string `json:"data,omitempty"`
	Exit bool   `json:"exit,omitempty"`
}

func init() { application.RegisterEvent[TerminalEvent]("terminal") }

// startPTY starts a terminal's command; tests wrap it to see which commands
// start and in which folder.
var startPTY = pty.StartWithSize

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

// start runs argv on a pty in dir, an added folder or a task worktree.
func (t *Terminals) start(dir string, argv []string, cols, rows int) (string, error) {
	if err := t.allowedDir(dir); err != nil {
		return "", err
	}
	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- the person's own shell, or a detected CLI by path
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := startPTY(cmd, size(cols, rows))
	if err != nil {
		return "", fmt.Errorf("starting %s: %w", argv[0], err)
	}

	t.mu.Lock()
	if t.open == nil {
		t.open = map[string]*shell{}
	}
	t.next++
	id := "t" + strconv.Itoa(t.next)
	t.open[id] = &shell{cmd: cmd, pty: f}
	t.mu.Unlock()

	go t.pump(id, f, cmd)
	return id, nil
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

// pump sends what the shell prints until it ends, then forgets it.
func (t *Terminals) pump(id string, f *os.File, cmd *exec.Cmd) {
	buf := make([]byte, 32<<10)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			t.send(TerminalEvent{ID: id, Data: base64.StdEncoding.EncodeToString(buf[:n])})
		}
		if err != nil {
			break // EOF, or EIO once the shell exits
		}
	}
	_ = cmd.Wait()
	_ = f.Close()
	t.mu.Lock()
	delete(t.open, id)
	t.mu.Unlock()
	t.send(TerminalEvent{ID: id, Exit: true})
}

func (t *Terminals) send(e TerminalEvent) {
	if t.emit != nil {
		t.emit("terminal", e)
	}
}

func (t *Terminals) get(id string) (*shell, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.open[id]
	if !ok {
		return nil, fmt.Errorf("no terminal %s", id)
	}
	return s, nil
}

// Write is bound: what was typed into terminal id.
func (t *Terminals) Write(id, data string) error {
	s, err := t.get(id)
	if err != nil {
		return err
	}
	_, err = s.pty.WriteString(data)
	return err
}

// Resize is bound: the terminal's new size in cells.
func (t *Terminals) Resize(id string, cols, rows int) error {
	s, err := t.get(id)
	if err != nil {
		return err
	}
	return pty.Setsize(s.pty, size(cols, rows))
}

// Close is bound: ends terminal id's shell (its tab closed).
func (t *Terminals) Close(id string) error {
	s, err := t.get(id)
	if err != nil {
		return nil // already gone
	}
	return hangUp(s)
}

// ServiceShutdown ends every shell the window started.
func (t *Terminals) ServiceShutdown() error {
	t.mu.Lock()
	all := make([]*shell, 0, len(t.open))
	for _, s := range t.open {
		all = append(all, s)
	}
	t.mu.Unlock()
	var errs []error
	for _, s := range all {
		errs = append(errs, hangUp(s))
	}
	return errors.Join(errs...)
}

// hangUp closes the pty, which hangs up the shell (SIGHUP) as closing a
// terminal window does; pump reaps it.
func hangUp(s *shell) error {
	if err := s.pty.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
	}
	return nil
}

func size(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(cols, 2)), Rows: uint16(max(rows, 2))} //nolint:gosec // cell counts from the window
}
