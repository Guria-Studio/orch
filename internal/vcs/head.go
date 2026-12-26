package vcs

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
