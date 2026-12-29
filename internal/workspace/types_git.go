package workspace

import "time"

// The result types of the desktop's Git service and of the task worktree
// readers, moved to the seam (arch 002, C1 and D3). The tags are the ones the
// page already reads.

// GitChange is one changed path. A file with both staged and unstaged edits is
// listed once in Staged and once in Changes.
type GitChange struct {
	Path     string `json:"path"`
	OrigPath string `json:"origPath,omitempty"` // renames and copies: where it came from
	// added | modified | deleted | renamed | copied | typechange | untracked | conflicted
	Status string `json:"status"`
	Staged bool   `json:"staged"`
}

// GitStatus is the working tree's state. A folder that is not a repository has
// IsRepo false and no Error.
type GitStatus struct {
	IsRepo     bool        `json:"isRepo"`
	Branch     string      `json:"branch"`
	Detached   bool        `json:"detached"`
	Head       string      `json:"head"` // short hash of HEAD, "" before the first commit
	Ahead      int         `json:"ahead"`
	Behind     int         `json:"behind"`
	HasCommits bool        `json:"hasCommits"`
	Staged     []GitChange `json:"staged"`
	Changes    []GitChange `json:"changes"`
	Untracked  []GitChange `json:"untracked"`
	Conflicted []GitChange `json:"conflicted"`
	Truncated  bool        `json:"truncated"` // the untracked list was cut at 5000
	GitMissing bool        `json:"gitMissing"`
	Error      string      `json:"error"`
	// ErrorCode says Error for the page to translate (coded.go); "" when the
	// text is git's own or has no code.
	ErrorCode string `json:"errorCode,omitempty"`
}

// GitLine is one line of a hunk. OldNo / NewNo are 0 where the line has none.
type GitLine struct {
	Kind  string `json:"kind"` // context | add | del | meta
	OldNo int    `json:"oldNo"`
	NewNo int    `json:"newNo"`
	Text  string `json:"text"`
}

// GitHunk is one @@ block.
type GitHunk struct {
	Header   string    `json:"header"`
	OldStart int       `json:"oldStart"`
	OldLines int       `json:"oldLines"`
	NewStart int       `json:"newStart"`
	NewLines int       `json:"newLines"`
	Lines    []GitLine `json:"lines"`
	// Raw is the hunk exactly as git printed it, for rebuilding a patch. It
	// is never sent to the page: it was the unexported field raw until the
	// type moved out of the package that parses a diff.
	Raw string `json:"-"`
}

// GitDiff is one file's diff. DiffHash must be echoed by StageHunk /
// UnstageHunk: it changes when the file's diff does.
type GitDiff struct {
	Path        string    `json:"path"`
	OrigPath    string    `json:"origPath,omitempty"`
	Status      string    `json:"status"`
	Staged      bool      `json:"staged"`
	Binary      bool      `json:"binary"`
	TooLarge    bool      `json:"tooLarge"`
	Truncated   bool      `json:"truncated"`
	Hunks       []GitHunk `json:"hunks"`
	PatchHeader string    `json:"patchHeader"` // git's header lines before the first hunk (modes, renames...)
	DiffHash    string    `json:"diffHash"`
	Context     int       `json:"context"`
	Added       int       `json:"added"`
	Deleted     int       `json:"deleted"`
}

// GitCommitResult is what Commit reports; failures are values, not errors, so
// the panel can show the hook's output beside the reason.
type GitCommitResult struct {
	OK      bool   `json:"ok"`
	Hash    string `json:"hash"`
	Summary string `json:"summary"`
	Error   string `json:"error"`
	// ErrorCode and ErrorParams say Error for the page to translate
	// (coded.go); empty when Error has no code.
	ErrorCode   string            `json:"errorCode,omitempty"`
	ErrorParams map[string]string `json:"errorParams,omitempty"`
	HookOutput  string            `json:"hookOutput"`
}

// DiscardFacts is what the confirmation dialog shows, and the token that
// proves it was shown.
type DiscardFacts struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	// SummaryCode says Summary for the page to translate (coded.go); the
	// counts it embeds are Added and Deleted.
	SummaryCode string    `json:"summaryCode"`
	Added       int       `json:"added"`
	Deleted     int       `json:"deleted"`
	Token       string    `json:"token"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// TaskSource says where a task's changes are read from. Errors are
// value-style, like GitStatus: Error is the English sentence, ErrorCode the
// code the page translates and Params the values the sentence embeds.
type TaskSource struct {
	Kind         string `json:"kind"` // "worktree" | "branch" | "remote" | "none"
	Root         string `json:"root"` // worktree root when Kind == "worktree"
	Ref          string `json:"ref"`  // orch/<id> | origin/orch/<id>
	WorktreeGone bool   `json:"worktreeGone"`
	// LiveOff: the task has a folder whose live changes dispatch.sandbox keeps
	// orch from reading.
	LiveOff bool `json:"liveOff,omitempty"`
	// Commit is the full sha of a merged task's commit on the base: the task
	// has no branch left, so Ref is empty.
	Commit    string            `json:"commit,omitempty"`
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}

// TaskDiffEntry is one changed file.
type TaskDiffEntry struct {
	Status  string `json:"status"` // "A" | "M" | "D" | "R"
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

// TaskDiffList is a task's changed files.
type TaskDiffList struct {
	Source    TaskSource        `json:"source"`
	BaseRef   string            `json:"baseRef"`   // origin/main | main
	MergeBase string            `json:"mergeBase"` // full sha
	Head      string            `json:"head"`      // tip sha (branch) or "" (live)
	Files     []TaskDiffEntry   `json:"files"`
	Truncated bool              `json:"truncated"` // more than maxTaskDiffFiles
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}

// DiffSide is one side of a file's diff.
type DiffSide struct {
	Text     string `json:"text"`
	Missing  bool   `json:"missing"` // added (left) / deleted (right)
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"tooLarge"`
}

// TaskDiffSides is a file's two sides: the merge-base's and the task's.
type TaskDiffSides struct{ Base, Head DiffSide }

// TaskWorktree is one task's worktree: <project>.worktrees/<task id>, or the
// legacy <project>/.worktrees/<task id>.
type TaskWorktree struct {
	TaskID string `json:"taskId"`
	Root   string `json:"root"`   // absolute, verified
	Branch string `json:"branch"` // from its HEAD; "" when detached/unreadable
	Legacy bool   `json:"legacy"` // <project>/.worktrees/<id>
}

// WorktreeList is a project's task worktrees.
type WorktreeList struct {
	Worktrees []TaskWorktree `json:"worktrees"`
	Truncated bool           `json:"truncated"` // more than maxWorktrees
}
