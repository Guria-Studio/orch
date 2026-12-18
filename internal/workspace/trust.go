package workspace

import (
	"context"
	"slices"
)

// A folder's own agent command (its config.yaml's acp.agents) runs only once
// the person allowed it, word for word (desktop/agenttrust.go). On a server
// the daemon cannot ask: the Mac sends, with agents.open, the command the
// person allowed for that agent in that folder, and the server starts the
// folder's command only when it is that one. A start carries it in its
// context, so it crosses Agents.Open unchanged on both sides of the wire.

type trustedKey struct{}

// WithTrustedCommand is ctx carrying argv as the command the person allowed
// for the agent the start names, in the folder it runs in; nil carries none.
func WithTrustedCommand(ctx context.Context, argv []string) context.Context {
	if len(argv) == 0 {
		return ctx
	}
	return context.WithValue(ctx, trustedKey{}, slices.Clone(argv))
}

// TrustedCommand is the command ctx carries (WithTrustedCommand), nil if none.
func TrustedCommand(ctx context.Context) []string {
	argv, _ := ctx.Value(trustedKey{}).([]string)
	return slices.Clone(argv)
}
