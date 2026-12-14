// Package workspace is the seam between the desktop's bound methods and the
// machine that serves a folder: a local side (this machine) and a remote side
// (a server over SSH). It imports no Wails and no cgo, so the server binary
// can link it (arch_test.go).
package workspace

import "context"

// Host is one machine's workspace.
type Host interface {
	Info(ctx context.Context) (HostInfo, error) // os, arch, home, hostname, version, notices
	Files() Files
	Git() Git
	Search() Search
	Terminals() Terminals
	Orch() Orch
	Agents() Agents
}

// HostInfo describes the machine behind a Host.
type HostInfo struct {
	OS       string   `json:"os"`
	Arch     string   `json:"arch"`
	Home     string   `json:"home"`
	Hostname string   `json:"hostname"`
	Version  string   `json:"version"`
	Notices  []Notice `json:"notices,omitempty"`
}

// Notice is a coded remark about a host (remote.linger_needed, remote.foreign_orch).
type Notice struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Orch is a host's orch: its projects' dashboard (served in process, with
// orch.db opened on the host that holds it, NFR-6), `orch init`, and the runs
// (C10). Init and the runs answer remote.protocol until F7.2 and F7.3.
type Orch interface {
	HTTP(ctx context.Context, r HTTPRequest) (HTTPResponse, error)
	Init(ctx context.Context, root string) (string, error)
	RunStart(ctx context.Context, root string) (RunState, error)
	RunStop(ctx context.Context, root string, now bool) (RunState, error)
	RunAttach(ctx context.Context, root string, from int64, sink func(OutChunk)) (func(), error)
}

// Agents is filled by F8.1, in its own skeleton.
type Agents interface{}

// Files, Git and Search are the bound methods of the desktop's Files, Git and
// Search services with ctx first and root a host path: the same results and
// errors (arch 002, C1). What stays on the Mac (Reveal, OpenWith, Machine,
// FindMentions, and Import, which Upload replaces for a remote root) is not
// here.

// Files browses and edits the folders a host serves.
type Files interface {
	Branch(ctx context.Context, root string) (string, error)
	Checkout(ctx context.Context, root string) (Checkout, error)
	Worktrees(ctx context.Context, projectRoot string) (WorktreeList, error)
	List(ctx context.Context, root, rel string) ([]Entry, error)
	Find(ctx context.Context, root, query string) ([]Entry, error)
	Read(ctx context.Context, root, rel string) (FileContent, error)
	Image(ctx context.Context, root, rel string) (string, error)
	Write(ctx context.Context, root, rel, text, expected string) (WriteResult, error)
	Capabilities(ctx context.Context) (Caps, error)
	Create(ctx context.Context, root, rel, name string, isDir bool) (string, error)
	Rename(ctx context.Context, root, rel, newName string) (string, error)
	Duplicate(ctx context.Context, root, rel string) (CopyResult, error)
	Paste(ctx context.Context, root, srcRel, dirRel string) (CopyResult, error)
	// Trash keeps its signature; TrashDir and PerVolumeTrash are Options (D18).
	Trash(ctx context.Context, root, rel string) error
	// Trashed lists the trash index (index.jsonl) across volumes.
	Trashed(ctx context.Context) ([]TrashItem, error)
	// Upload begins an upload of size bytes to rel of root (FR-28).
	Upload(ctx context.Context, root, rel string, size int64) (Upload, error)
	// Browse lists the directories of path, outside the confinement, for the
	// folder picker (FR-22).
	Browse(ctx context.Context, path string) (DirList, error)
}

// Git reads and changes the working tree of a folder, and reads a task's
// changes.
type Git interface {
	Status(ctx context.Context, root string) GitStatus
	Diff(ctx context.Context, root, rel string, staged bool, lines int) (GitDiff, error)
	Stage(ctx context.Context, root string, paths []string) error
	Unstage(ctx context.Context, root string, paths []string) error
	StageAll(ctx context.Context, root string) error
	UnstageAll(ctx context.Context, root string) error
	StageHunk(ctx context.Context, root, rel string, hunkIndex int, diffHash string, lines int) error
	UnstageHunk(ctx context.Context, root, rel string, hunkIndex int, diffHash string, lines int) error
	PrepareDiscard(ctx context.Context, root, rel string) (DiscardFacts, error)
	Discard(ctx context.Context, root, rel, token string) error
	Commit(ctx context.Context, root, message string) GitCommitResult
	TaskSource(ctx context.Context, projectRoot, taskID string) TaskSource
	TaskDiff(ctx context.Context, projectRoot, taskID string) TaskDiffList
	TaskDiffFile(ctx context.Context, projectRoot, taskID string, e TaskDiffEntry, mergeBase, head string) (TaskDiffSides, error)
}

// Search finds files and text in a folder.
type Search interface {
	Paths(ctx context.Context, root string) (PathList, error)
	// Start searches root for query and calls emit with each batch, the last
	// with Done set; a new Start supersedes the running one.
	Start(ctx context.Context, id, root, query string, matchCase bool, emit func(SearchEvent)) error
	Cancel(ctx context.Context, id string)
}

// Terminals runs shells on a host. Paths are the host's own.
type Terminals interface {
	// Open starts a session; dir "" is home, argv nil is the login shell.
	Open(ctx context.Context, dir string, argv []string, size Size) (string, error)
	Write(ctx context.Context, id string, data []byte) error
	Resize(ctx context.Context, id string, size Size) error
	// Close hangs up the session (FR-19).
	Close(ctx context.Context, id string) error
	// Attach replays the stream from offset from, then goes live.
	Attach(ctx context.Context, id string, from int64, sink func(TermChunk)) (detach func(), err error)
}
