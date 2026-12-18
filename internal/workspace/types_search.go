package workspace

// The result types of the desktop's Search service, moved to the seam (arch
// 002, C1 and D3). The tags are the ones the page already reads.

// PathList is every file of a folder, for quick open.
type PathList struct {
	Paths     []string `json:"paths"`     // slash, relative to root, files only
	Truncated bool     `json:"truncated"` // stopped at maxPaths or pathsTimeout
	Source    string   `json:"source"`    // "git" | "walk"
}

// SearchMatch is one matching line of a file.
type SearchMatch struct {
	Line   int      `json:"line"`   // 1-based
	Column int      `json:"column"` // 1-based, UTF-16 units, first match
	Text   string   `json:"text"`   // snippet, <= maxSnippet chars
	Ranges [][2]int `json:"ranges"` // [start, end) in Text, UTF-16 units
}

// SearchFile is a file with its matches.
type SearchFile struct {
	Path    string        `json:"path"`
	Matches []SearchMatch `json:"matches"`
}

// SearchEvent is what the window receives, event "search".
type SearchEvent struct {
	ID        string            `json:"id"`
	Files     []SearchFile      `json:"files"` // this batch only
	Done      bool              `json:"done"`
	Truncated string            `json:"truncated"` // "" | "results" | "time" | "output"
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}
