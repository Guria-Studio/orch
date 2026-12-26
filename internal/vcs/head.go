package vcs

import "errors"

// PRHead is what the forge says a PR/MR holds right now: whether it is still
// open, and the commit its head is at ("" when the forge did not say).
type PRHead struct {
	State PRState
	SHA   string
}

// HeadReader reads a PR/MR's head from the forge. Both providers do; it is
// apart from Provider because only Accept asks (#454).
type HeadReader interface {
	PRHead(prURL string) (PRHead, error)
}

// HeadMerger squash-merges a PR/MR now, and only while its head is still sha:
// what was pushed after the head was read is not merged unread. Accept's
// merge; the run's auto-merge is MergePR, which names no head.
//
// A gh or glab too old for the flag refuses it as unknown and merges nothing.
type HeadMerger interface {
	MergeHead(prURL, sha string) error
}

var errNoHead = errors.New("vcs: the forge did not say which commit the PR's head is")
