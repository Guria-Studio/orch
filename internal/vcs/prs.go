package vcs

import (
	"context"
	"time"
)

// MaxOpenPRs caps one listing of open pull requests (docs/arch/005, C2).
const MaxOpenPRs = 100

// prListTimeout bounds one forge listing.
const prListTimeout = 20 * time.Second

// OpenPR is one open pull request or merge request.
type OpenPR struct {
	Number int
	URL    string
	Title  string
	Branch string
}

// PRList is the open pull requests of one repository.
type PRList struct {
	PRs       []OpenPR
	Truncated bool // MaxOpenPRs reached
}

// ListOpenPRs lists the open pull requests of the repository in dir with the
// CLI cfg names. It returns a *CLIError for a missing binary or failed auth;
// other errors are the CLI's. Skeleton: F13.5.T2 fills it.
func ListOpenPRs(ctx context.Context, dir string, cfg Config, env []string) (PRList, error) {
	return PRList{}, nil
}
