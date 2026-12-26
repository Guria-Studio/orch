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

// FreshRequest is what the window shows of a folder and what it knows of each
// item, for Files.Fresh to say which of them changed.
type FreshRequest struct {
	Files []FreshFile `json:"files"` // at most local.MaxFreshFiles are looked at
	Dirs  []FreshDir  `json:"dirs"`  // at most local.MaxFreshDirs are looked at
}

// FreshFile is a file that is shown. The caller keeps the Stamp an answer gave
// and sends it back without reading it, except for a trailing "~" (see
// FreshFileChange). "" is no stamp yet: the file is answered when the call
// looks at it, unless it is left out (it leaves the folder or cannot be read).
type FreshFile struct {
	Path string `json:"path"` // relative to the folder
	// Version is the version the caller shows. It does not change the answer,
	// which goes by Stamp alone.
	Version string `json:"version"`
	Stamp   string `json:"stamp"`
}

// FreshDir is a folder whose listing is shown; its Stamp is as FreshFile's.
type FreshDir struct {
	Path  string `json:"path"` // relative to the folder; "" is the folder itself
	Stamp string `json:"stamp"`
}

// FreshResult holds only the items whose stamp differs from the one sent. Both
// lists are never null.
type FreshResult struct {
	Files []FreshFileChange `json:"files"`
	Dirs  []FreshDirChange  `json:"dirs"`
	// FilesSeen and DirsSeen are how many items of each list of the request the
	// call looked at, from the first one on: changed, unchanged, gone or left
	// out. They tell an unchanged item from one the call never reached.
	FilesSeen int `json:"filesSeen"`
	DirsSeen  int `json:"dirsSeen"`
	// Truncated: some items were not looked at, being past a cap or past the
	// call's time. They are not in the answer, changed or not.
	Truncated bool `json:"truncated"`
}

// FreshFileChange is a file whose stamp is not the one sent.
type FreshFileChange struct {
	Path string `json:"path"` // as it was sent
	// Stamp is the file's modification time and size. It ends in "~" while the
	// file was modified too recently for them to tell two edits apart; the
	// settled stamp differs from it, so the file is answered once more.
	Stamp string `json:"stamp"`
	// Version is the one Read gives; "" when the file is larger than a read
	// returns. A file that was only touched keeps its version.
	Version string `json:"version"`
	// Gone: there is no such file now (or it is a folder). Stamp and Version
	// are then "", so it is answered at every call until it is back.
	Gone bool `json:"gone"`
}

// FreshDirChange is a folder whose stamp is not the one sent.
type FreshDirChange struct {
	Path string `json:"path"` // as it was sent
	// Stamp is a hash of the listing List gives: the names, and which are
	// folders. A folder too large to list at every call has its modification
	// time instead, with the "~" of FreshFileChange.
	Stamp string `json:"stamp"`
	Gone  bool   `json:"gone"` // there is no such folder now (or it is a file); Stamp is ""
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

// Resolution is what to do with a dropped item whose name is taken in the
// destination folder: "keep_both", "replace" or "skip".
type Resolution string

// TransferRequest is a batch move (or, with Copy, copy) of Items into Dir.
type TransferRequest struct {
	Items   []string              `json:"items"` // rel paths, at least one
	Dir     string                `json:"dir"`   // destination folder, "" = the root
	Copy    bool                  `json:"copy"`
	Resolve map[string]Resolution `json:"resolve,omitempty"` // by item rel path
}

// TransferResult is what a Transfer did.
type TransferResult struct {
	// Conflicts non-empty means nothing was done: ask, then call again with Resolve.
	Conflicts []TransferConflict `json:"conflicts,omitempty"`
	Items     []TransferItem     `json:"items,omitempty"` // one per normalised item, in order
}

// TransferConflict is a dropped item whose name exists in the destination.
type TransferConflict struct {
	Item        string `json:"item"`     // the dropped item's rel path
	Existing    string `json:"existing"` // the destination entry's rel path
	ItemDir     bool   `json:"itemDir"`
	ExistingDir bool   `json:"existingDir"`
}

// TransferItem is the outcome of one item of a batch.
type TransferItem struct {
	From     string            `json:"from"`
	To       string            `json:"to,omitempty"`       // set when moved or copied
	Status   string            `json:"status"`             // "moved" | "copied" | "skipped" | "failed"
	Replaced bool              `json:"replaced,omitempty"` // an existing entry went to the Trash
	Skipped  []string          `json:"skipped,omitempty"`  // symlinks left out of a copied folder
	Code     string            `json:"code,omitempty"`     // failed: CodeOf the cause
	Params   map[string]string `json:"params,omitempty"`
	Error    string            `json:"error,omitempty"` // failed: the English sentence
}

// Upload is an upload begun on a host (FR-28): its id and the channel its
// bytes arrive on.
type Upload struct {
	ID      string `json:"id"`
	Channel uint32 `json:"channel"`
}
