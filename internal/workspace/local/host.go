// Package local is the workspace seam's local side: this machine's terminals
// (and, as their phases land, files, git, search, orch state and agents),
// served from inside the process that links it.
package local

import (
	"context"
	"net/http"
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
	Roots Roots
	Home  string
	// TrashDir is where Files.Trash moves what it trashes (the Mac passes
	// ~/.Trash); "" means this host cannot trash.
	TrashDir string
	// OrchBin is the orch a run.start runs (runs.go): on a server the
	// daemon's own ~/.orch/bin/<key>/orch; "" starts no run.
	OrchBin string
	// OrchBinFunc, when set, names the orch at each use instead (run.start,
	// Init), OrchBin answering when it returns "": the Mac's orch is
	// resolved (the bundled build unpacked and checked, else PATH's) when a
	// run starts, not when the host is built.
	OrchBinFunc    func() string
	Hostname       string
	PerVolumeTrash bool     // daemon only: <volume root>/.orch-trash/<uid> off the home filesystem
	Env            []string // nil inherits
	Clock          func() time.Time
	// OnExit, when set, is called once for every terminal whose command ended,
	// whether or not a sink is attached, after the exit was queued or
	// delivered; it runs on the session's pump with no lock held.
	OnExit func(id string, exit workspace.TermExit)
	// OnForget, when set, is called once for every terminal the host no
	// longer holds: its exit was handed to a sink (unless KeepHanded), it
	// was closed after it ended, or it was the oldest of more than maxEnded
	// ended sessions nobody attached to. Until then an ended session can still be attached, for
	// its output and its exit. It runs with no lock of the host held.
	OnForget func(id string)
	// OnChatEnd, when set, is called once for every conversation of Agents
	// whose agent's process ended on its own (ChatOptions.OnEnd), with the
	// Agents id, no lock of the host held.
	OnChatEnd func(id string)
	// KeepHanded keeps a terminal whose exit was handed to a sink among the
	// ended sessions (bounded by maxEnded), still attachable, instead of
	// forgetting it at once: the daemon hands exits to connections that may
	// already be dead, and lets the session go with Close once the exit was
	// sent (#814).
	KeepHanded bool
	// Portfolio is the dashboard Orch.HTTP serves (orch.go): the daemon's
	// is cli.PortfolioHandler over its folder registry, reopened when the
	// registry changes, so it is asked for on every request. nil, or a nil
	// handler, serves no project (503); the error says why none opened.
	Portfolio func() (http.Handler, error)
	// Logf hears what the host cannot answer with (a trash move done but not
	// marked so in its index); nil is log.Printf. The daemon passes its log.
	Logf func(format string, args ...any)
	// PRs lists open pull requests for Files.Overview; F13 wires it. nil:
	// every PRSummary is {State: "off"}.
	PRs *PRLister
}

// StartFunc starts cmd on a pseudo-terminal of the given size; pty.StartWithSize
// is the real one, and the desktop's tests wrap it to see what starts and where.
type StartFunc func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error)

// New is the local host for opts. Parts whose phase has not landed return nil.
func New(opts Options) workspace.Host { return NewWithStart(opts, pty.StartWithSize) }

// NewWithStart is New with the function that starts a terminal's command.
func NewWithStart(opts Options, start StartFunc) workspace.Host {
	h := &host{opts: opts, terms: newTerminals(opts, start), orch: NewOrch(opts.Portfolio)}
	if opts.OrchBin != "" || opts.OrchBinFunc != nil { // the daemon's own binary, or the Mac's orch for a local run panel
		h.orch.runs = NewRuns(opts)
	}
	h.orch.init = initAdmit{admit: h.Admit}
	h.orch.bin, h.orch.binFunc, h.orch.env = opts.OrchBin, opts.OrchBinFunc, opts.Env
	gopts := GitOptions{Admit: h.Admit, Roots: opts.Roots, Now: opts.Clock}
	if opts.TrashDir != "" { // Discard of an untracked file is Files.Trash
		gopts.Trash = func(root, rel string) error { return NewFiles(opts).Trash(context.Background(), root, rel) }
		gopts.TrashReady = func() error { return ensureHomeTrash(opts.TrashDir) }
	}
	h.git = NewGit(gopts)
	h.search = NewSearch(SearchOptions{Admit: h.Admit, Git: h.git})
	// A folder's own agent command runs only as the Mac allowed it (the
	// daemon has no one to ask): RequireTrusted.
	h.chats = NewChats(ChatOptions{Admit: h.Admit, Env: opts.Env, Home: opts.Home, Approve: RequireTrusted, OnEnd: opts.OnChatEnd})
	return h
}

type host struct {
	opts  Options
	terms *terminals
	git   *GitService
	// search is the local Search over Admit and git.
	search *SearchService
	orch   *Orch
	// chats is the local Agents over Admit (chat.go).
	chats *Chats
}

func (h *host) Info(context.Context) (workspace.HostInfo, error) {
	return workspace.HostInfo{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Home:     h.opts.Home,
		Hostname: h.opts.Hostname,
	}, nil
}

func (h *host) Files() workspace.Files         { return NewFiles(h.opts) }
func (h *host) Git() workspace.Git             { return h.git }
func (h *host) Search() workspace.Search       { return h.search }
func (h *host) Terminals() workspace.Terminals { return h.terms }
func (h *host) Orch() workspace.Orch           { return h.orch }
func (h *host) Agents() workspace.Agents       { return h.chats }

// ErrNotImplemented is remote.protocol {detail: "not implemented"}: the
// method is in the contract and no phase has filled it yet.
func ErrNotImplemented() error {
	return workspace.NewCoded("remote.protocol", "not implemented", "detail", "not implemented")
}

// The Files methods of the seam that no phase has filled yet answer
// remote.protocol "not implemented"; the rest are in files.go, files_ops.go
// and trash.go.
func (Files) Worktrees(context.Context, string) (workspace.WorktreeList, error) {
	return workspace.WorktreeList{}, ErrNotImplemented()
}
func (Files) Capabilities(context.Context) (workspace.Caps, error) {
	return workspace.Caps{}, ErrNotImplemented()
}
func (Files) Upload(context.Context, string, string, int64) (workspace.Upload, error) {
	return workspace.Upload{}, ErrNotImplemented()
}
func (Files) Browse(context.Context, string) (workspace.DirList, error) {
	return workspace.DirList{}, ErrNotImplemented()
}

// orchBin is the orch a run.start runs: OrchBinFunc's answer when it gives
// one, else OrchBin.
func (o Options) orchBin() string { return pickBin(o.OrchBinFunc, o.OrchBin) }

// pickBin is f's answer when f is set and answers, else bin.
func pickBin(f func() string, bin string) string {
	if f != nil {
		if b := f(); b != "" {
			return b
		}
	}
	return bin
}
