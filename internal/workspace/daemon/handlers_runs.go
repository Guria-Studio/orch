package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// run.start, run.stop and run.attach (arch 002, C10). run.start starts the
// project's `orch run` detached through the local host's Orch (local/runs.go,
// D15): the run is not the daemon's child in any way that ends it. run.stop
// signals whichever run holds the project's lock (local/runstop.go), started
// here or not. run.attach tails the newest run log down a Bulk channel
// (local/runs.go Attach, C5 FileTail).

type runParams struct {
	Root string `json:"root"`
	Now  bool   `json:"now,omitempty"`  // run.stop
	From int64  `json:"from,omitempty"` // run.attach
	// Trusted is run.start's hash of the commands the person allowed on the
	// Mac (workspace.RunCommandsHash).
	Trusted string `json:"trusted,omitempty"`
}

func (c *conn) runHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodRunStart:     c.runStart,
		wire.MethodRunStartWith: c.runStartWith,
		wire.MethodRunStop:      c.runStop,
		wire.MethodRunAttach:    c.runAttach,
	}
}

type runAttachResult struct {
	Channel uint32 `json:"channel"`
	Start   int64  `json:"start"`
	Gap     int64  `json:"gap"`
}

// runAttach is run.attach {root, from}: the newest log of the project's runs
// goes down a Bulk DATA channel from from (at most 1 MiB before its end),
// each frame at its offset in the log, a jump in offsets being the gap, and
// every append after it. The client ends it by closing the channel (or its
// connection); the log and the run are untouched by that.
func (c *conn) runAttach(ctx context.Context, params json.RawMessage) (any, error) {
	var p runParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	st, err := c.w.OpenStream()
	if err != nil {
		return nil, err
	}
	st.SetPriority(wire.Bulk)
	detach, err := c.d.host.Orch().RunAttach(ctx, p.Root, p.From, func(o workspace.OutChunk) {
		_ = st.Send(uint64(max(o.Offset, 0)), o.Data) // #nosec G115 -- clamped; a closed stream ends the tail below
	})
	if err != nil {
		_ = st.Close() // Stream.Close never fails
		return nil, err
	}
	go func() { // #nosec G118 -- the stream outlives the request that opened it
		for { // the client sends nothing on it: Recv only fails when it is closed or the connection is gone
			if _, err := st.Recv(context.Background()); err != nil {
				break
			}
		}
		_ = st.Close() // first, so a Send blocked on credit lets detach finish
		detach()
	}()
	return runAttachResult{Channel: st.ID(), Start: max(p.From, 0)}, nil
}

// runStart is run.start {root, trusted}: admitted through the folder registry,
// refused with run.already_running when the project's lock is held and with
// run.untrusted_commands when trusted is not the hash of the commands the
// server's copy of the project names. A client of another build never gets
// here (control.go), so none that leaves trusted out starts a run unasked.
func (c *conn) runStart(ctx context.Context, params json.RawMessage) (any, error) {
	var p runParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Orch().RunStart(workspace.WithTrustedRun(ctx, p.Trusted), p.Root)
}

// runStartWith is run.start_with {root, trusted, small, stop_after_s}:
// run.start with options, refused as it is.
func (c *conn) runStartWith(ctx context.Context, params json.RawMessage) (any, error) {
	var p struct {
		runParams
		workspace.RunOptions
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Orch().RunStartWith(workspace.WithTrustedRun(ctx, p.Trusted), p.Root, p.RunOptions)
}

// runStop is run.stop {root, now}: SIGTERM to the run holding the
// project's lock, again with now; run.not_running when none holds it.
func (c *conn) runStop(ctx context.Context, params json.RawMessage) (any, error) {
	var p runParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Orch().RunStop(ctx, p.Root, p.Now)
}

// runBinary is the orch a run starts with (D9 (1)): the daemon's own
// versioned binary, ~/.orch/bin/<build>/orch, so the run keeps its version
// across an upgrade. A daemon that does not know its install key (build "":
// `orch workspace serve` run from outside ~/.orch/bin/<key>/, see
// sshx.InstalledKey) runs its own executable.
func runBinary(home, build string) string {
	if build != "" {
		return filepath.Join(home, ".orch", "bin", build, "orch")
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe
}
