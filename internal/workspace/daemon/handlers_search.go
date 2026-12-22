package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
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
		wire.MethodSearchStart: func(ctx context.Context, params json.RawMessage) (any, error) {
			var p searchStartParams
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			if err := c.search.start(ctx, p); err != nil {
				return nil, err
			}
			return struct{}{}, nil
		},
		wire.MethodSearchCancel: func(ctx context.Context, params json.RawMessage) (any, error) {
			var p searchCancelParams
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			c.search.cancel(ctx, p.ID)
			return struct{}{}, nil
		},
	}
}

// connSearch is one connection's project search (#819). Its searches run on
// a scope of the host's SearchService of its own (local.SearchService.Scoped):
// a search.start supersedes only this connection's previous search, and two
// Macs on one server never cancel each other's. Events do not leave from
// inside the service's lock: emit queues them on the search's outbox and the
// outbox's sender goroutine notifies them, so a connection whose writer is
// slow or stuck holds up only its own searches.
//
// Nothing pushes back on the engine any more (the writer used to, through
// emit): what an outbox can hold is bounded by the search's own caps (2000
// lines of capped snippets, 20 s), one search per connection.
type connSearch struct {
	c   *conn
	svc workspace.Search // this connection's scope

	// mu orders start, cancel and end and guards cur and ended. It is held
	// across the service's Start and Cancel, never across a Notify.
	mu    sync.Mutex
	cur   *outbox // the search the client waits on; nil when none
	ended bool    // the connection is gone: nothing more starts
}

// newConnSearch is c's search over a scope of the host's. A Search with no
// scopes (a test's) is shared, single-flight across connections as before.
func newConnSearch(c *conn) *connSearch {
	svc := c.d.host.Search()
	if ls, ok := svc.(*local.SearchService); ok {
		svc = ls.Scoped()
	}
	return &connSearch{c: c, svc: svc}
}

// start starts search p for this connection. The service supersedes this
// connection's running search before it returns, so that one emits nothing
// more; its events still queued are dropped, and the one being sent, if any,
// is waited out: nothing of it follows this search.start's answer or this
// search's first event. Ids are the page's and unique per search, and every
// client layer drops another id's events, so this order is belt and braces.
func (s *connSearch) start(ctx context.Context, p searchStartParams) error {
	o := newOutbox(p.ID)
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return errors.New("daemon: the connection is closing")
	}
	if err := s.svc.Start(ctx, p.ID, p.Root, p.Query, p.MatchCase, o.emit); err != nil {
		s.mu.Unlock()
		return err // nothing started: the running search, if any, goes on
	}
	prev := s.cur
	s.cur = o
	s.mu.Unlock()
	if prev != nil {
		prev.stop()
		prev.wait()
	}
	// Only now: no event of this search goes out before the last of prev.
	go s.send(o) // #nosec G118 -- the search outlives the request that started it
	return nil
}

// cancel stops this connection's search id, as start stops one it replaces;
// any other id is left alone (another connection's is not in this scope).
func (s *connSearch) cancel(ctx context.Context, id string) {
	s.mu.Lock()
	o := s.cur
	if o != nil && o.id == id {
		s.cur = nil
	} else {
		o = nil
	}
	s.svc.Cancel(ctx, id)
	s.mu.Unlock()
	if o != nil {
		o.stop()
		o.wait()
	}
}

// end cancels the search of a connection that is gone and drops its state.
// It does not wait for a Notify in flight: that one fails with the
// connection, and its sender then exits.
func (s *connSearch) end() {
	s.mu.Lock()
	s.ended = true
	o := s.cur
	s.cur = nil
	if o != nil {
		s.svc.Cancel(context.Background(), o.id)
	}
	s.mu.Unlock()
	if o != nil {
		o.stop()
	}
}

// send is o's sender: it notifies o's events in order, one at a time, with no
// lock but o.sending held, until the final one, a failed send, or stop.
func (s *connSearch) send(o *outbox) {
	defer func() {
		if f := s.c.d.onSearchEnd; f != nil {
			f(o.id)
		}
	}()
	for range o.wake {
		for {
			b, ok, stopped := o.next()
			if stopped {
				return
			}
			if !ok {
				break // queue empty: wait for the next poke
			}
			err := s.c.w.Notify(wire.MethodSearchBatch, b)
			o.sending.Unlock()
			if b.Event.Done {
				s.finished(o)
				return
			}
			if err != nil {
				// The connection is gone (or the batch cannot be sent): stop.
				s.cancel(context.Background(), o.id)
				return
			}
		}
	}
}

// finished forgets o once its final event left.
func (s *connSearch) finished(o *outbox) {
	s.mu.Lock()
	if s.cur == o {
		s.cur = nil
	}
	s.mu.Unlock()
}

// outbox is the events of one search waiting for the connection's writer.
type outbox struct {
	id string
	// wake has one slot: an event or the stop is waiting for the sender.
	wake chan struct{}
	// sending is held from taking an event to its Notify returning, so stop
	// plus wait means nothing more of this search reaches the writer.
	sending sync.Mutex

	mu      sync.Mutex
	queue   []SearchBatch
	seq     int
	stopped bool
}

func newOutbox(id string) *outbox {
	return &outbox{id: id, wake: make(chan struct{}, 1)}
}

// emit is the service's emit: called under its lock, so it only queues.
func (o *outbox) emit(ev workspace.SearchEvent) {
	o.mu.Lock()
	if o.stopped {
		o.mu.Unlock()
		return
	}
	o.queue = append(o.queue, SearchBatch{ID: o.id, Seq: o.seq, Event: ev})
	o.seq++
	o.mu.Unlock()
	o.poke()
}

func (o *outbox) poke() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// next takes the event to send, with o.sending held when ok (the caller
// releases it after the Notify); stopped when the search is no longer wanted.
func (o *outbox) next() (b SearchBatch, ok, stopped bool) {
	o.sending.Lock()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped || len(o.queue) == 0 {
		o.sending.Unlock()
		return SearchBatch{}, false, o.stopped
	}
	b = o.queue[0]
	o.queue[0] = SearchBatch{}
	o.queue = o.queue[1:]
	return b, true, false
}

// stop drops what is queued and ends the sender at its next look.
func (o *outbox) stop() {
	o.mu.Lock()
	o.stopped = true
	o.queue = nil
	o.mu.Unlock()
	o.poke()
}

// wait returns once no Notify of o is in flight; after stop, none starts.
func (o *outbox) wait() {
	o.sending.Lock()
	defer o.sending.Unlock() // nothing to do inside: taking it is the wait
}
