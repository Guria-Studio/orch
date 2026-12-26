package remote

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Runs over the wire (arch 002, C6 and C10; FR-36..FR-38): run.start and
// run.stop are plain calls whose answer is the run's RunState, and run.attach
// answers a DATA channel that carries the newest run log down, each frame at
// its offset in the log. Coded errors (run.already_running, run.not_running,
// files.not_added, ...) come back from the daemon as they are and pass through
// untouched: the page translates them by code.
//
// The state these calls answer is the state of the moment of the call. What
// the page shows as "running" comes from the dashboard (project.ReadRun), never
// from here.

// runDeadline bounds run.start and run.stop: run.start waits for the new run
// to take the project's lock, so it is longer than a plain call, but a
// stalled server must not hold the page for ever.
const runDeadline = 30 * time.Second

type runCallParams struct {
	Root string `json:"root"`
	Now  bool   `json:"now,omitempty"`
	// Trusted is run.start's hash of the commands the person allowed
	// (workspace.WithTrustedRun on ctx).
	Trusted string `json:"trusted,omitempty"`
}

type runAttachParams struct {
	Root string `json:"root"`
	From int64  `json:"from"`
}

type runAttachAnswer struct {
	Channel uint32 `json:"channel"`
	Start   int64  `json:"start"`
	Gap     int64  `json:"gap"`
}

// RunStart is run.start {root, trusted}.
func (o orch) RunStart(ctx context.Context, root string) (workspace.RunState, error) {
	var st workspace.RunState
	if err := o.c.callWithin(ctx, runDeadline, wire.MethodRunStart, runCallParams{Root: root, Trusted: workspace.TrustedRun(ctx)}, &st); err != nil {
		return workspace.RunState{}, err
	}
	return st, nil
}

// RunStartWith is run.start_with {root, trusted, small, stop_after_s}. With
// no option it is run.start; with one, a server without the method starts
// nothing.
func (o orch) RunStartWith(ctx context.Context, root string, opts workspace.RunOptions) (workspace.RunState, error) {
	if opts == (workspace.RunOptions{}) {
		return o.RunStart(ctx, root)
	}
	params := struct {
		runCallParams
		workspace.RunOptions
	}{runCallParams{Root: root, Trusted: workspace.TrustedRun(ctx)}, opts}
	var st workspace.RunState
	if err := o.c.callWithin(ctx, runDeadline, wire.MethodRunStartWith, params, &st); err != nil {
		var rerr *wire.Error
		if errors.As(err, &rerr) && rerr.Code == wire.CodeMethodNotFound {
			return workspace.RunState{}, workspace.NewCoded("run.options_unsupported",
				"nothing was started: the orch of this server is too old to start a run with options: upgrade it")
		}
		return workspace.RunState{}, err
	}
	return st, nil
}

// RunStop is run.stop {root, now}.
func (o orch) RunStop(ctx context.Context, root string, now bool) (workspace.RunState, error) {
	var st workspace.RunState
	if err := o.c.callWithin(ctx, runDeadline, wire.MethodRunStop, runCallParams{Root: root, Now: now}, &st); err != nil {
		return workspace.RunState{}, err
	}
	return st, nil
}

// RunAttach hands sink the newest run log of root from offset from (the
// server serves at most 1 MiB back from the log's end: a jump past from is
// the chunk's Gap), then every append. sink is called from the attachment's
// own goroutine, one chunk at a time, with no lock held. The returned detach
// closes the channel, which is all the server needs to stop tailing; the run
// and its log are untouched. The attachment also ends, quietly, with the
// connection: the page attaches again from the last offset it got.
func (o orch) RunAttach(ctx context.Context, root string, from int64, sink func(workspace.OutChunk)) (func(), error) {
	var r runAttachAnswer
	if err := o.c.callWithin(ctx, runDeadline, wire.MethodRunAttach, runAttachParams{Root: root, From: from}, &r); err != nil {
		return nil, err
	}
	st, err := o.c.conn.AcceptStream(r.Channel)
	if err != nil {
		if cause := o.c.conn.Err(); cause != nil {
			return nil, cause
		}
		perr := errProtocol(fmt.Sprintf("a run.attach answer with a channel it cannot be read on (%d)", r.Channel))
		o.c.fail(fmt.Errorf("%w: %w", perr, err))
		return nil, perr
	}
	stopCtx, stop := context.WithCancel(context.Background())
	o.c.terms.wg.Add(1)
	go o.c.pumpRun(stopCtx, st, root, r.Start-r.Gap, sink)
	return func() {
		stop()
		_ = st.Close() // Stream.Close never fails; the server sees the channel close and detaches
	}, nil
}

// pumpRun hands the channel's frames to sink until detach (ctx) or the
// channel ends. next is where the caller asked to start: a frame whose offset
// jumps past what was handed so far reports the skipped bytes as its Gap.
func (c *Client) pumpRun(ctx context.Context, st *wire.Stream, root string, next int64, sink func(workspace.OutChunk)) {
	defer c.terms.wg.Done()
	defer func() { _ = st.Close() }() // Stream.Close never fails
	for {
		ch, err := st.Recv(ctx)
		if err != nil {
			// Detached (ctx) or closed by us: nothing to report. The
			// connection ending is reported by its own Err. Anything else
			// is the channel failing under a live connection (an overflow
			// past the credit window): close it, so the loss is reported.
			if ctx.Err() == nil && c.conn.Err() == nil && !errors.Is(err, wire.ErrStreamClosed) {
				c.fail(fmt.Errorf("remote: run %s: output: %w", root, err))
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		off := int64(ch.Offset) // #nosec G115 -- the daemon's offsets come from an int64 file position
		sink(workspace.OutChunk{Offset: off, Data: ch.Data, Gap: max(off-next, 0)})
		_ = st.Consumed(len(ch.Data)) // Recv's own count: it never fails
		next = max(next, off+int64(len(ch.Data)))
	}
}

func errorsIsStreamClosed(err error) bool { return errors.Is(err, wire.ErrStreamClosed) }

// The Link's Orch goes to the connection of the moment (remote.offline while
// there is none). An attachment does not survive the connection: the page
// attaches again from the offset of its last event.

func (o linkOrch) RunStartWith(ctx context.Context, root string, opts workspace.RunOptions) (workspace.RunState, error) {
	cl, err := o.l.client()
	if err != nil {
		return workspace.RunState{}, err
	}
	return newOrch(cl).RunStartWith(ctx, root, opts)
}

func (o linkOrch) RunStart(ctx context.Context, root string) (workspace.RunState, error) {
	cl, err := o.l.client()
	if err != nil {
		return workspace.RunState{}, err
	}
	return newOrch(cl).RunStart(ctx, root)
}

func (o linkOrch) RunStop(ctx context.Context, root string, now bool) (workspace.RunState, error) {
	cl, err := o.l.client()
	if err != nil {
		return workspace.RunState{}, err
	}
	return newOrch(cl).RunStop(ctx, root, now)
}

func (o linkOrch) RunAttach(ctx context.Context, root string, from int64, sink func(workspace.OutChunk)) (func(), error) {
	cl, err := o.l.client()
	if err != nil {
		return nil, err
	}
	return newOrch(cl).RunAttach(ctx, root, from, sink)
}
