package local

import "time"

// headActivity is when the git dir's HEAD last moved; zero when unknown.
// Skeleton: F13.5.T1 fills it.
func headActivity(gitDir string) time.Time { return time.Time{} }

// folderHeadAt is the RFC 3339 UTC time of the HEAD activity of the checkout
// or linked worktree at root; "" when unknown. Skeleton: F13.5.T1 fills it,
// so overview.go never changes for it.
func folderHeadAt(root string) string {
	t := headActivity("")
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
