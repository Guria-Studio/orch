// Package local is the workspace seam's local side: this machine's terminals
// (and, as their phases land, files, git, search, orch state and agents),
// served from inside the process that links it.
package local

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Options are the machine facts a local host is built with; the desktop and
// the daemon each fill what they know (arch 002, C2).
type Options struct {
	// Roots is what Admit admits: every folder from the page (a file read, a
	// terminal's dir) goes through it; nil admits nothing but Home's "".
	Roots          Roots
	Home           string
	TrashDir       string
	OrchBin        string
	Hostname       string
	PerVolumeTrash bool     // daemon only: <volume root>/.orch-trash/<uid> off the home filesystem
	Env            []string // nil inherits
	Clock          func() time.Time
	// OnExit, when set, is called once for every terminal whose command ended,
	// whether or not a sink is attached, after the exit was queued or
	// delivered; it runs on the session's pump with no lock held.
	OnExit func(id string, exit workspace.TermExit)
}

// StartFunc starts cmd on a pseudo-terminal of the given size; pty.StartWithSize
// is the real one, and the desktop's tests wrap it to see what starts and where.
type StartFunc func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error)

// New is the local host for opts. Parts whose phase has not landed return nil.
func New(opts Options) workspace.Host { return NewWithStart(opts, pty.StartWithSize) }

// NewWithStart is New with the function that starts a terminal's command.
func NewWithStart(opts Options, start StartFunc) workspace.Host {
	return &host{opts: opts, terms: newTerminals(opts, start)}
}

type host struct {
	opts  Options
	terms *terminals
}

func (h *host) Info(context.Context) (workspace.HostInfo, error) {
	return workspace.HostInfo{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Home:     h.opts.Home,
		Hostname: h.opts.Hostname,
	}, nil
}

func (h *host) Files() workspace.Files         { return nil }
func (h *host) Git() workspace.Git             { return nil }
func (h *host) Search() workspace.Search       { return nil }
func (h *host) Terminals() workspace.Terminals { return h.terms }
func (h *host) Orch() workspace.Orch           { return nil }
func (h *host) Agents() workspace.Agents       { return nil }
