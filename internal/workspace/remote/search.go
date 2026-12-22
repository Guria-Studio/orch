package remote

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// maxPendingBatches bounds the out-of-order batches held for one search; the
// server's line cap keeps a conforming daemon far below it.
const maxPendingBatches = 4096

// searchPart is the Search of a remote server (C6): search.paths, search.start
// and search.cancel. The server's batches arrive as search.batch
// notifications, which Client.searches hands to the emit of the Start they
// belong to, in order.
type searchPart struct {
	unfilled
	c *Client
}

var _ workspace.Search = searchPart{}

func newSearch(c *Client) searchPart { return searchPart{unfilled: unfilled{"search"}, c: c} }

// Paths is the server's search.paths: one bulk message.
func (s searchPart) Paths(ctx context.Context, root string) (workspace.PathList, error) {
	var out workspace.PathList
	if err := s.c.fileCall(ctx, wire.MethodSearchPaths, struct {
		Root string `json:"root"`
	}{root}, &out); err != nil {
		return workspace.PathList{}, err
	}
	return out, nil
}

type searchStartParams struct {
	ID        string `json:"id"`
	Root      string `json:"root"`
	Query     string `json:"query"`
	MatchCase bool   `json:"matchCase"`
}

// Start is the server's search.start: it returns once the server accepted the
// search, and emit then gets each batch in order, the last with Done. A
// connection that ends first gets one final event carrying its code. A
// search this connection already runs on the server is superseded there;
// another connection's is not (#819).
func (s searchPart) Start(ctx context.Context, id, root, query string, matchCase bool, emit func(workspace.SearchEvent)) error {
	sk := s.c.searches.add(id, emit)
	if err := s.c.fileCall(ctx, wire.MethodSearchStart, searchStartParams{id, root, query, matchCase}, nil); err != nil {
		s.c.searches.drop(id)
		return err
	}
	go func() {
		select {
		case <-s.c.Done():
			s.c.searches.fail(sk, s.c.Err())
		case <-sk.done:
		}
	}()
	return nil
}

// Cancel stops search id: nothing more is emitted for it, and the server is
// told. A server that cannot be reached has nothing left to stop.
func (s searchPart) Cancel(ctx context.Context, id string) {
	if !s.c.searches.drop(id) {
		return
	}
	_ = s.c.fileCall(ctx, wire.MethodSearchCancel, struct {
		ID string `json:"id"`
	}{id}, nil)
}

// searchSink is one search in flight on this connection.
type searchSink struct {
	id      string
	emit    func(workspace.SearchEvent)
	next    int                           // seq to deliver next
	pending map[int]workspace.SearchEvent // arrived early
	done    chan struct{}                 // closed when the search is over
}

// searchSinks are the searches in flight, by id.
type searchSinks struct {
	mu sync.Mutex
	m  map[string]*searchSink
}

func (r *searchSinks) add(id string, emit func(workspace.SearchEvent)) *searchSink {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[string]*searchSink{}
	}
	if old := r.m[id]; old != nil {
		close(old.done)
	}
	sk := &searchSink{id: id, emit: emit, pending: map[int]workspace.SearchEvent{}, done: make(chan struct{})}
	r.m[id] = sk
	return sk
}

// drop forgets search id; false when it was not in flight.
func (r *searchSinks) drop(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	sk := r.m[id]
	if sk == nil {
		return false
	}
	delete(r.m, id)
	close(sk.done)
	return true
}

// onBatch takes one search.batch notification (on the connection's reader
// goroutine) and delivers every batch that is now next in line. emit is
// called under the lock, one event at a time, so it must not call back into
// Start or Cancel.
func (r *searchSinks) onBatch(params json.RawMessage) {
	var b struct {
		ID    string                `json:"id"`
		Seq   int                   `json:"seq"`
		Event workspace.SearchEvent `json:"event"`
	}
	if json.Unmarshal(params, &b) != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sk := r.m[b.ID]
	if sk == nil || b.Seq < sk.next || len(sk.pending) >= maxPendingBatches {
		return // cancelled, finished, a duplicate, or a daemon out of bounds
	}
	sk.pending[b.Seq] = b.Event
	for {
		ev, ok := sk.pending[sk.next]
		if !ok {
			return
		}
		delete(sk.pending, sk.next)
		sk.next++
		sk.emit(ev)
		if ev.Done {
			delete(r.m, sk.id)
			close(sk.done)
			return
		}
	}
}

// fail ends sk with a final event for the error that closed the connection,
// unless it is over already.
func (r *searchSinks) fail(sk *searchSink, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m[sk.id] != sk {
		return
	}
	delete(r.m, sk.id)
	close(sk.done)
	ev := workspace.SearchEvent{ID: sk.id, Done: true, Files: []workspace.SearchFile{}}
	if err != nil {
		ev.Error = err.Error()
		ev.ErrorCode, ev.Params = workspace.CodeOf(err)
	}
	sk.emit(ev)
}
