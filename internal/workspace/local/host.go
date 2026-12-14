// Package local is the workspace seam's local side: this machine's terminals
// (and, as their phases land, files, git, search, orch state and agents),
// served from inside the process that links it.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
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
	h := &host{opts: opts, terms: newTerminals(opts, start)}
	h.git = NewGit(GitOptions{Admit: h.Admit, Now: opts.Clock})
	return h
}

type host struct {
	opts  Options
	terms *terminals
	git   *GitService
}

func (h *host) Info(context.Context) (workspace.HostInfo, error) {
	return workspace.HostInfo{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Home:     h.opts.Home,
		Hostname: h.opts.Hostname,
	}, nil
}

func (h *host) Files() workspace.Files         { return files{h} }
func (h *host) Git() workspace.Git             { return h.git }
func (h *host) Search() workspace.Search       { return nil }
func (h *host) Terminals() workspace.Terminals { return h.terms }
func (h *host) Orch() workspace.Orch           { return nil }
func (h *host) Agents() workspace.Agents       { return nil }

// maxRead is how much of a file a read returns.
const maxRead = 1 << 20

// files is the local host's Files: List and Read are real (F6.1), each behind
// Admit; every other method answers remote.protocol "not implemented" until
// F6.2–F6.5 fill it.
type files struct{ h *host }

var _ workspace.Files = files{}

// ErrNotImplemented is remote.protocol {detail: "not implemented"}: the
// method is in the contract and no phase has filled it yet.
func ErrNotImplemented() error {
	return workspace.NewCoded("remote.protocol", "not implemented", "detail", "not implemented")
}

// List is the entries of rel ("" is the folder itself) in root, folders
// first; .git is left out.
func (f files) List(ctx context.Context, root, rel string) ([]workspace.Entry, error) {
	r, err := f.h.Admit(ctx, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	dir, err := r.Open(cleanRel(rel))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	items, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]workspace.Entry, 0, len(items))
	for _, it := range items {
		if it.Name() == ".git" {
			continue
		}
		out = append(out, workspace.Entry{Name: it.Name(), Path: path.Join(rel, it.Name()), Dir: it.IsDir()})
	}
	slices.SortFunc(out, func(a, b workspace.Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, ctx.Err()
}

// Read is rel in root, its first megabyte; a file with a NUL byte in its
// first 8 KiB is binary and sent without its text.
func (f files) Read(ctx context.Context, root, rel string) (workspace.FileContent, error) {
	r, err := f.h.Admit(ctx, root)
	if err != nil {
		return workspace.FileContent{}, err
	}
	defer func() { _ = r.Close() }()
	file, err := r.Open(cleanRel(rel))
	if err != nil {
		return workspace.FileContent{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return workspace.FileContent{}, err
	}
	if info.IsDir() {
		return workspace.FileContent{}, fmt.Errorf("%s is a folder", rel)
	}
	b, err := io.ReadAll(io.LimitReader(file, maxRead))
	if err != nil {
		return workspace.FileContent{}, err
	}
	c := workspace.FileContent{Size: info.Size(), Truncated: info.Size() > maxRead}
	if !c.Truncated {
		sum := sha256.Sum256(b)
		c.Version = hex.EncodeToString(sum[:])
	}
	if slices.Contains(b[:min(len(b), 8<<10)], 0) {
		c.Binary = true
		return c, ctx.Err()
	}
	c.Text = string(b)
	return c, ctx.Err()
}

func cleanRel(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

func (files) Branch(context.Context, string) (string, error) { return "", ErrNotImplemented() }
func (files) Checkout(context.Context, string) (workspace.Checkout, error) {
	return workspace.Checkout{}, ErrNotImplemented()
}
func (files) Worktrees(context.Context, string) (workspace.WorktreeList, error) {
	return workspace.WorktreeList{}, ErrNotImplemented()
}
func (files) Find(context.Context, string, string) ([]workspace.Entry, error) {
	return nil, ErrNotImplemented()
}
func (files) Image(context.Context, string, string) (string, error) { return "", ErrNotImplemented() }
func (files) Write(context.Context, string, string, string, string) (workspace.WriteResult, error) {
	return workspace.WriteResult{}, ErrNotImplemented()
}
func (files) Capabilities(context.Context) (workspace.Caps, error) {
	return workspace.Caps{}, ErrNotImplemented()
}
func (files) Create(context.Context, string, string, string, bool) (string, error) {
	return "", ErrNotImplemented()
}
func (files) Rename(context.Context, string, string, string) (string, error) {
	return "", ErrNotImplemented()
}
func (files) Duplicate(context.Context, string, string) (workspace.CopyResult, error) {
	return workspace.CopyResult{}, ErrNotImplemented()
}
func (files) Paste(context.Context, string, string, string) (workspace.CopyResult, error) {
	return workspace.CopyResult{}, ErrNotImplemented()
}
func (files) Trash(context.Context, string, string) error { return ErrNotImplemented() }
func (files) Trashed(context.Context) ([]workspace.TrashItem, error) {
	return nil, ErrNotImplemented()
}
func (files) Upload(context.Context, string, string, int64) (workspace.Upload, error) {
	return workspace.Upload{}, ErrNotImplemented()
}
func (files) Browse(context.Context, string) (workspace.DirList, error) {
	return workspace.DirList{}, ErrNotImplemented()
}
