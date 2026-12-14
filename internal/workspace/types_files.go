package workspace

// The result types of the desktop's Files service, moved to the seam so a
// remote host answers with the same JSON (arch 002, C1 and D3). The tags are
// the ones the page already reads.

// Entry is one file or folder in a listing.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the folder, slash-separated
	Dir  bool   `json:"dir"`
}

// FileContent is a file as the window shows it.
type FileContent struct {
	Text      string `json:"text"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Size      int64  `json:"size"`
	// Version is what the file was when read (a hash of its bytes), for
	// Write to tell whether it changed on disk since; "" when truncated.
	Version string `json:"version"`
}

// WriteResult is what a save did.
type WriteResult struct {
	// Version is the file's version now: the one written, or on a conflict
	// the one on disk ("" when the file is gone).
	Version string `json:"version"`
	// Conflict: the file changed on disk since it was read, so nothing was
	// written.
	Conflict bool `json:"conflict"`
}

// ImportItem is what became of one dropped file or folder.
type ImportItem struct {
	Source  string   `json:"source"`
	Dest    string   `json:"dest"`              // where it landed, relative to the folder; "" on error
	Renamed bool     `json:"renamed"`           // the name was taken, so the copy got another
	Skipped []string `json:"skipped,omitempty"` // symlinks inside a copied folder, left out
	Error   string   `json:"error,omitempty"`
}

// ImportResult has one item per source, in order, so a partial failure shows.
type ImportResult struct {
	Items []ImportItem `json:"items"`
}

// CopyResult is where a duplicate or a paste landed.
type CopyResult struct {
	Path    string   `json:"path"`              // relative to the folder
	Skipped []string `json:"skipped,omitempty"` // symlinks inside a copied folder, left out
}

// OpenApp is an app the tree's "Open in..." menu offers.
type OpenApp struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Caps is what this OS can do for the tree's menu.
type Caps struct {
	Reveal bool      `json:"reveal"` // show in the Finder
	Trash  bool      `json:"trash"`  // move to the Trash
	Apps   []OpenApp `json:"apps"`   // only the ones installed
}

// Checkout is what a conversation's footer says of its folder: the branch
// (as Branch), whether the folder is a git checkout at all, and whether it is
// a linked worktree rather than the repository's main checkout.
type Checkout struct {
	Branch   string `json:"branch"`
	Repo     bool   `json:"repo"`
	Worktree bool   `json:"worktree"`
}

// DirList is a host directory's subdirectories, for the folder picker (FR-22).
type DirList struct {
	Path      string   `json:"path"`
	Dirs      []string `json:"dirs"`
	Truncated bool     `json:"truncated,omitempty"`
}

// TrashItem is one entry of a host's trash index (index.jsonl), for listing
// across volumes.
type TrashItem struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Volume string `json:"volume"`
	At     string `json:"at"`
}

// Upload is an upload begun on a host (FR-28): its id and the channel its
// bytes arrive on.
type Upload struct {
	ID      string `json:"id"`
	Channel uint32 `json:"channel"`
}
