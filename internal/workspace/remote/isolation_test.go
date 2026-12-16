package remote

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// heldCtx is a call deadline the test fires itself: until fire, it is its
// parent; after, it is done with context.DeadlineExceeded, as a deadline that
// passed would be. No wall clock decides when a stalled call ends.
type heldCtx struct {
	context.Context
	once  sync.Once
	fired chan struct{}
	done  chan struct{}
}

func newHeldCtx(parent context.Context) *heldCtx {
	h := &heldCtx{Context: parent, fired: make(chan struct{}), done: make(chan struct{})}
	go func() {
		select {
		case <-h.fired:
		case <-parent.Done():
		}
		close(h.done)
	}()
	return h
}

func (h *heldCtx) Done() <-chan struct{} { return h.done }

func (h *heldCtx) Err() error {
	select {
	case <-h.fired:
		return context.DeadlineExceeded
	default:
	}
	select {
	case <-h.done:
		return h.Context.Err()
	default:
		return nil
	}
}

func (h *heldCtx) fire() { h.once.Do(func() { close(h.fired) }) }

// stalledServer is a client over a pipe whose far end takes the frames and
// keeps them: it never answers and never closes, as a server that stopped
// responding on a live SSH session would. got is closed once the first byte
// of a request arrived, so the call is known to be on the wire.
func stalledServer(t *testing.T) (c *Client, got <-chan struct{}) {
	t.Helper()
	a, b := net.Pipe()
	arrived := make(chan struct{})
	go func() {
		var once sync.Once
		buf := make([]byte, 4096)
		for {
			n, err := b.Read(buf)
			if n > 0 {
				once.Do(func() { close(arrived) })
			}
			if err != nil {
				return
			}
		}
	}()
	c = New(wire.NewConn(a, wire.Client), "a0a0a0a0")
	t.Cleanup(func() { _ = c.Close(); _ = b.Close() })
	return c, arrived
}

// TestAStalledServerDelaysOnlyItsOwnCalls is NFR-14 / FR-32: server A's
// link holds a Files.Read with no answer while server B and the local host
// each serve 50 reads; A's read is still pending after them, and ends with
// remote.timeout when its deadline fires.
func TestAStalledServerDelaysOnlyItsOwnCalls(t *testing.T) {
	a, arrived := stalledServer(t)
	var held *heldCtx
	heldSet := make(chan struct{})
	a.deadline = func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		held = newHeldCtx(ctx)
		close(heldSet)
		return held, held.fire
	}

	b, _, _ := pipeClient(t)
	bDir := syncedFolder(t, b)

	lDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(lDir, "a.txt"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := local.New(local.Options{
		Home:  lDir,
		Roots: func(context.Context) ([]string, []string, error) { return []string{lDir}, nil, nil },
	})

	type result struct {
		fc  workspace.FileContent
		err error
	}
	aDone := make(chan result, 1)
	go func() {
		fc, err := a.Files().Read(ctxT(t), "/srv/app", "a.txt")
		aDone <- result{fc, err}
	}()
	wait(t, heldSet, "A's call to take its deadline")
	wait(t, arrived, "A's request to reach the stalled link")

	const n = 50
	errs := make(chan error, 2*n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			fc, err := b.Files().Read(ctxT(t), bDir, "a.txt")
			if err == nil && fc.Text != "hello\n" {
				err = io.ErrUnexpectedEOF
			}
			errs <- err
		}()
		go func() {
			defer wg.Done()
			fc, err := host.Files().Read(ctxT(t), lDir, "a.txt")
			if err == nil && fc.Text != "local\n" {
				err = io.ErrUnexpectedEOF
			}
			errs <- err
		}()
	}
	wait(t, done(wg.Wait), "B's and the local reads while A is stalled")
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a read beside the stalled server failed: %v", err)
		}
	}

	select {
	case r := <-aDone:
		t.Fatalf("A's read ended before its deadline: %+v, %v", r.fc, r.err)
	default:
	}

	held.fire()
	r := wait(t, aDone, "A's read to end at its deadline")
	if !isCode(r.err, "remote.timeout") {
		t.Fatalf("A's read = %v, want remote.timeout", r.err)
	}

	// The stall cost A only its call: B still answers, and A's connection
	// is still up (a timeout is not a dead link).
	if _, err := b.Files().Read(ctxT(t), bDir, "b.txt"); err != nil {
		t.Errorf("B after A's timeout: %v", err)
	}
	if err := a.Err(); err != nil {
		t.Errorf("A's connection after a timeout: %v, want it still up", err)
	}
}
