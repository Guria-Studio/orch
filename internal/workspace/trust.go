package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// A run executes the commands a project's own files name (F27.3): the desktop
// shows them and starts the run only with the hash of the list the person
// allowed. That hash travels as the agent command does, in the context, and
// over the wire with run.start.

// RunCommand is one command a run of a project would execute: Key is its
// config key (`verify.commands[1]`), Command what runs.
type RunCommand struct {
	Key     string `json:"key"`
	Command string `json:"command"`
}

// RunCommandsHash is the hex sha256 of the JSON of the ordered list, "" for an
// empty one.
func RunCommandsHash(commands []RunCommand) string {
	if len(commands) == 0 {
		return ""
	}
	b, err := json.Marshal(commands)
	if err != nil {
		panic(err) // a list of string pairs always marshals
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type trustedRunKey struct{}

// WithTrustedRun is ctx carrying hash as the list of commands the person
// allowed for the run being started; "" carries none.
func WithTrustedRun(ctx context.Context, hash string) context.Context {
	if hash == "" {
		return ctx
	}
	return context.WithValue(ctx, trustedRunKey{}, hash)
}

// TrustedRun is the hash ctx carries (WithTrustedRun), "" if none.
func TrustedRun(ctx context.Context) string {
	hash, _ := ctx.Value(trustedRunKey{}).(string)
	return hash
}
