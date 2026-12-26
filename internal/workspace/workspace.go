// Package workspace is the seam between the desktop's bound methods and the
// machine that serves a folder: a local side (this machine) and a remote side
// (a server over SSH). It imports no Wails and no cgo, so the server binary
// can link it (arch_test.go).
package workspace

import (
	"context"

	"github.com/Guria-Studio/orch/internal/chat"
)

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

// RecipeOptions is a recipe of `orch init` and its choices; an empty one is
// left to the recipe.
type RecipeOptions struct {
	Recipe      string `json:"recipe"`
	Exec        string `json:"exec"`
	Review      string `json:"review"`
	OCRProvider string `json:"ocrProvider"`
	WorkBranch  string `json:"workBranch"`
}

// RunOptions is what a run is started with besides its project: `orch run`'s
// --small and --stop-after (F31.2). The zero value is a plain run.
type RunOptions struct {
	Small bool `json:"small"`
	// StopAfterS is the seconds after which the run starts nothing more; 0
	// is no limit.
	StopAfterS int `json:"stop_after_s"`
}

// PiModel is one of pi's models.
type PiModel struct {
	ID      string `json:"id"`
	Context string `json:"context"`
}

// RecipeModels is `orch recipe models --json`: a CLI that is missing or gives
// no list is absent, with its line in Errors.
type RecipeModels struct {
	Opencode []string  `json:"opencode,omitempty"`
	Pi       []PiModel `json:"pi,omitempty"`
	Errors   []string  `json:"errors"`
}

// Orch is a host's orch: its projects' dashboard (served in process, with
// orch.db opened on the host that holds it, NFR-6), `orch init`, and the runs
// (C10). Init and the runs answer remote.protocol until F7.2 and F7.3.
type Orch interface {
	HTTP(ctx context.Context, r HTTPRequest) (HTTPResponse, error)
	Init(ctx context.Context, root string) (string, error)
	// RecipeModels and InitWithRecipe are `orch recipe models` and `orch init
	// --recipe` (F31.1). A server or an orch from before them answers
	// init.recipe_unsupported.
	RecipeModels(ctx context.Context) (RecipeModels, error)
	InitWithRecipe(ctx context.Context, root string, opts RecipeOptions) (string, error)
	RunStart(ctx context.Context, root string) (RunState, error)
	// RunStartWith is RunStart with options. A server or an orch from before
	// them answers run.options_unsupported and starts nothing.
	RunStartWith(ctx context.Context, root string, opts RunOptions) (RunState, error)
	RunStop(ctx context.Context, root string, now bool) (RunState, error)
	RunAttach(ctx context.Context, root string, from int64, sink func(OutChunk)) (func(), error)
}

// Agents runs agent conversations on a host (C11): an internal/chat session
// per conversation, in a folder Open admits (D20). Ids are the host's own; on
// a server they are the daemon's session ids (IDs and List answer agent ids,
// what Open's spec names, not session ids).
type Agents interface {
	IDs(ctx context.Context, dir string) ([]string, error)     // ChatService.Agents
	List(ctx context.Context, dir string) ([]AgentInfo, error) // ConnectedAgents
	Open(ctx context.Context, dir, spec, resume string) (Opened, error)
	// Attach hands sink the session's events from sequence from, then live;
	// detach stops it.
	Attach(ctx context.Context, id string, from int64, sink func(ChatChunk)) (func(), error)
	Ack(ctx context.Context, id string, upTo int64) error
	Send(ctx context.Context, id, text string) error
	SendBlocks(ctx context.Context, id string, blocks []PromptBlock) error
	Answer(ctx context.Context, id, permission, option string) error
	SetOption(ctx context.Context, id, category, value string) error
	SetMode(ctx context.Context, id, mode string) error
	Cancel(ctx context.Context, id string) error
	Close(ctx context.Context, id string) error
	State(ctx context.Context, id string) (chat.State, error)
}

// Repos makes a new project folder on a host, for the "Add project" menu: a
// `git clone` of a URL, or an empty folder with `git init`. Both act outside
// any admitted folder (the new one is not admitted yet), so they are not part
// of Files or Git: parent is an absolute directory the person picked (the
// native dialog on the Mac, fs.browse on a server) and name one path element
// in it. They return the new folder's host path, which the caller then admits
// the way adding a folder does (the Mac's Projects.Add, a server's
// folders.sync). Not part of Host: the local side is local.NewRepos, the
// remote side (*remote.Client).Repos.
type Repos interface {
	// Clone runs `git clone` of url into parent/name and returns that path.
	// name "" is derived from url. parent/name may be an empty directory;
	// anything else there is refused. On a server, the server's own git
	// credentials are used.
	Clone(ctx context.Context, parent, name, url string) (string, error)
	// Create makes parent/name (refused when it exists), runs `git init` in
	// it and returns its path.
	Create(ctx context.Context, parent, name string) (string, error)
}

// ChatChunk is one event of a conversation: Seq numbers the session's
// events from 1, and Gap counts the events skipped before it (past the log).
type ChatChunk struct {
	Seq   int64      `json:"seq"`
	Event chat.Event `json:"event"`
	Gap   int64      `json:"gap,omitempty"`
}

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
	// Overview is one FolderOverview per root, in the order asked: checkout,
	// task worktrees and open PRs (docs/arch/005, C1).
	Overview(ctx context.Context, roots []string) ([]FolderOverview, error)
	List(ctx context.Context, root, rel string) ([]Entry, error)
	Find(ctx context.Context, root, query string) ([]Entry, error)
	Read(ctx context.Context, root, rel string) (FileContent, error)
	// Fresh says which of the files and folders of req changed since the stamps
	// req carries; the answer holds only those. One call looks at 32 files and
	// 256 folders at most, and starts on none after 5 seconds; a read already
	// started then is not interrupted. Truncated says that some were not looked
	// at, FilesSeen and DirsSeen where the call stopped. A bad item never fails
	// it: a missing one is Gone, and one that leaves root or cannot be read is
	// left out.
	Fresh(ctx context.Context, root string, req FreshRequest) (FreshResult, error)
	Image(ctx context.Context, root, rel string) (string, error)
	Write(ctx context.Context, root, rel, text, expected string) (WriteResult, error)
	Capabilities(ctx context.Context) (Caps, error)
	Create(ctx context.Context, root, rel, name string, isDir bool) (string, error)
	Rename(ctx context.Context, root, rel, newName string) (string, error)
	Duplicate(ctx context.Context, root, rel string) (CopyResult, error)
	Paste(ctx context.Context, root, srcRel, dirRel string) (CopyResult, error)
	// Transfer moves (or, with Copy, copies) req.Items into req.Dir of root in
	// one batch (C8, D7); an unresolved name clash does nothing and is returned.
	Transfer(ctx context.Context, root string, req TransferRequest) (TransferResult, error)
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
