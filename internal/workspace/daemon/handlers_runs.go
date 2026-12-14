package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// run.start, run.stop and run.attach (arch 002, C10). run.start starts the
// project's `orch run` detached through the local host's Orch (local/runs.go,
// D15): the run is not the daemon's child in any way that ends it. run.stop
// signals whichever run holds the project's lock (local/runstop.go), started
// here or not. run.attach answers remote.protocol {detail: "not
// implemented"} until F7.2.T3.

type runParams struct {
	Root string `json:"root"`
	Now  bool   `json:"now,omitempty"`  // run.stop
	From int64  `json:"from,omitempty"` // run.attach
}

func (c *conn) runHandlers() map[string]wire.Handler {
	stub := func(_ context.Context, params json.RawMessage) (any, error) {
		var p runParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return nil, local.ErrNotImplemented()
	}
	return map[string]wire.Handler{
		wire.MethodRunStart:  c.runStart,
		wire.MethodRunStop:   c.runStop,
		wire.MethodRunAttach: stub,
	}
}

// runStart is run.start {root}: admitted through the folder registry,
// refused with run.already_running when the project's lock is held.
func (c *conn) runStart(ctx context.Context, params json.RawMessage) (any, error) {
	var p runParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Orch().RunStart(ctx, p.Root)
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
// across an upgrade. A daemon that does not know its install key (build "",
// until the CLI passes it) runs its own executable, which is that same file
// when it was installed by the IDE.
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
