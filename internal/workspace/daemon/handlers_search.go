package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// search.<method> (F6.5, arch 002 C2/C6): 1:1 with workspace.Search over the
// local host's SearchService, which admits every root through the daemon's
// folder registry (local.Admit) and owns the caps and the batching (200 lines
// or 100 ms, 2000 lines, 20 s). search.paths answers the PathList as one
// message: wire sends it deflated from wire.DeflateFrom and in the bulk queue
// from wire.InteractiveBelow. search.start answers at once and the batches
// leave as search.batch notifications, each in the queue its size picks.

type searchRootParams struct {
	Root string `json:"root"`
}

type searchStartParams struct {
	ID        string `json:"id"`
	Root      string `json:"root"`
	Query     string `json:"query"`
	MatchCase bool   `json:"matchCase"`
}

type searchCancelParams struct {
	ID string `json:"id"`
}

// SearchBatch is the params of a search.batch notification. Seq counts from 0
// within one search: a small final event can overtake a large batch (the two
// take different queues), so the client delivers in Seq order.
type SearchBatch struct {
	ID    string                `json:"id"`
	Seq   int                   `json:"seq"`
	Event workspace.SearchEvent `json:"event"`
}

func (c *conn) searchHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodSearchPaths: func(ctx context.Context, params json.RawMessage) (any, error) {
			var p searchRootParams
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			return c.d.host.Search().Paths(ctx, p.Root)
		},
		wire.MethodSearchStart: c.searchStart,
		wire.MethodSearchCancel: func(ctx context.Context, params json.RawMessage) (any, error) {
			var p searchCancelParams
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			c.d.host.Search().Cancel(ctx, p.ID)
			return struct{}{}, nil
		},
	}
}

// searchStart starts the search on the local side, which supersedes a running
// one (single-flight per daemon). Its events go out through Notify, one at a
// time: the writer taking them is the backpressure. emit runs under the
// search service's lock, so a failed send cancels from another goroutine.
func (c *conn) searchStart(ctx context.Context, params json.RawMessage) (any, error) {
	var p searchStartParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	search := c.d.host.Search()
	seq := 0
	emit := func(ev workspace.SearchEvent) {
		b := SearchBatch{ID: p.ID, Seq: seq, Event: ev}
		seq++
		if err := c.w.Notify(wire.MethodSearchBatch, b); err != nil && !ev.Done {
			// The connection is gone (or the batch cannot be sent): stop.
			go search.Cancel(context.Background(), p.ID)
		}
	}
	if err := search.Start(ctx, p.ID, p.Root, p.Query, p.MatchCase, emit); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}
