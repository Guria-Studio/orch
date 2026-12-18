package workspace

// FolderOverview is what the sidebar shows of one added folder: its
// checkout, its task worktrees and its open pull requests (docs/arch/005,
// C1). A problem with this folder alone is ErrorCode, not an error of the
// call.
type FolderOverview struct {
	Root      string             `json:"root"`      // as asked; qualified (remote://<sid>/…) by the remote client
	Checkout  Checkout           `json:"checkout"`  // Branch "" detached-unreadable or not a repo; Repo false for no git
	HeadAt    string             `json:"headAt"`    // RFC 3339 UTC, mtime of logs/HEAD else HEAD; "" unknown (F13)
	Orch      bool               `json:"orch"`      // an orch project: Worktrees were read
	Worktrees []WorktreeOverview `json:"worktrees"` // [] for a plain folder
	Truncated bool               `json:"truncated"` // more than MaxWorktrees
	PRs       PRSummary          `json:"prs"`       // State "off" until F13
	ErrorCode string             `json:"errorCode,omitempty"`
	Params    map[string]string  `json:"params,omitempty"`
}

// WorktreeOverview is one task worktree of an orch project.
type WorktreeOverview struct {
	TaskID string `json:"taskId"`
	Root   string `json:"root"` // absolute, verified; qualified for a remote one
	Branch string `json:"branch"`
	Legacy bool   `json:"legacy"`
	HeadAt string `json:"headAt"` // as FolderOverview.HeadAt, the worktree's own git dir
}

// PRSummary is the open pull requests (merge requests) of a folder's forge.
type PRSummary struct {
	// "ok" | "pending" (never listed yet) | "off" (no forge: vcs.provider
	// local, no origin) | "no_cli" | "no_auth" | "unsupported" (origin
	// neither GitHub nor GitLab) | "error"
	State     string   `json:"state"`
	Provider  string   `json:"provider,omitempty"` // "github" | "gitlab"
	ReadAt    string   `json:"readAt,omitempty"`   // RFC 3339 UTC of the listing shown
	Open      []OpenPR `json:"open"`               // same-repository open PRs/MRs, any head
	Truncated bool     `json:"truncated,omitempty"`
	Detail    string   `json:"detail,omitempty"` // last stderr line on "error"/"no_auth", ≤ 200 chars
}

// OpenPR is one open pull request or merge request.
type OpenPR struct {
	Number int    `json:"number"` // PR number / MR iid
	URL    string `json:"url"`
	Title  string `json:"title"`
	Branch string `json:"branch"` // head / source branch
}
