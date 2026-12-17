package workspace

import "context"

// A server's terminal starts in the SSH user's home only when the request
// asks for home by name (#815): the daemon refuses term.open with no folder
// otherwise. The Mac asks for it for a server's "Open terminal" alone
// (desktop Terminals.OpenHome); a folder's terminal and an agent's never do.
// Like the trusted command, the request carries it in its context, so it
// crosses Terminals.Open unchanged.

type homeKey struct{}

// WithHomeTerminal is ctx asking Terminals.Open for a terminal in home (dir "").
func WithHomeTerminal(ctx context.Context) context.Context {
	return context.WithValue(ctx, homeKey{}, true)
}

// HomeTerminal is whether ctx asks for a terminal in home (WithHomeTerminal).
func HomeTerminal(ctx context.Context) bool {
	home, _ := ctx.Value(homeKey{}).(bool)
	return home
}
