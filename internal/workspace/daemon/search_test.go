package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// #819: search is scoped per connection. Two Macs on one server each run
// their own search, and one whose client stopped reading holds up only its
// own.

// stallBound is how long a call on a healthy connection may take while
// another connection is stuck: far above what it needs, far below testTimeout,
// so a stall fails with its own message.
const stallBound = 5 * time.Second

// searchTree is a folder of files with lines matching "needle" in each.
func searchTree(t *testing.T, files, lines int) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "needle %d %s\n", i, strings.Repeat("x", 60))
	}
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%04d.txt", i)), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// admitAll registers dirs with the daemon behind c (the registry is the
// daemon's, so every connection may search them).
func admitAll(t *testing.T, c *wire.Conn, dirs ...string) {
	t.Helper()
	if res := syncFolders(t, c, "test-mac", dirs...); len(res.Admitted) != len(dirs) {
		t.Fatalf("folders.sync = %+v", res)
	}
}

// watchSearch collects c's search.batch notifications. With hold, the
// handler blocks after the first one until hold closes: the client's reader
// stops, as on a stuck Mac.
func watchSearch(c *wire.Conn, hold <-chan struct{}) <-chan SearchBatch {
	ch := make(chan SearchBatch, 4096)
	c.HandleNotify(wire.MethodSearchBatch, func(p json.RawMessage) {
		var b SearchBatch
		if json.Unmarshal(p, &b) == nil {
			ch <- b
		}
		if hold != nil {
			<-hold
		}
	})
	return ch
}

// waitDone reads ch until search id's final event and returns it with the
// lines seen for id; batches of other ids are skipped.
func waitDone(t *testing.T, ch <-chan SearchBatch, id string, bound time.Duration) (SearchBatch, int) {
	t.Helper()
	timer := time.NewTimer(bound)
	defer timer.Stop()
	lines := 0
	for {
		select {
		case b := <-ch:
			if b.ID != id {
				continue
			}
			for _, f := range b.Event.Files {
				lines += len(f.Matches)
			}
			if b.Event.Done {
				return b, lines
			}
		case <-timer.C:
			t.Fatalf("search %s: no final event within %v (%d lines seen)", id, bound, lines)
			panic("unreachable")
		}
	}
}

// startSearch calls search.start on c within bound.
func startSearch(t *testing.T, c *wire.Conn, id, root string, bound time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), bound)
	defer cancel()
	if err := c.Call(ctx, wire.MethodSearchStart, searchStartParams{ID: id, Root: root, Query: "needle"}, nil); err != nil {
		t.Fatalf("search.start %s = %v", id, err)
	}
}

// pipeConn serves one connection of f's daemon over an in-process pipe: a
// pipe holds no bytes, so a client that stops reading stops the daemon's
// writer at once (a socket would buffer first).
func pipeConn(t *testing.T, f fixture) *wire.Conn {
	t.Helper()
	a, b := net.Pipe()
	served := make(chan error, 1)
	go func() { served <- f.d.ServeConn(context.Background(), b) }()
	t.Cleanup(func() {
		_ = a.Close()
		if err := wait(t, served, "ServeConn of the pipe to return"); err != nil {
			t.Errorf("ServeConn = %v", err)
		}
	})
	c, _ := handshake(t, a)
	return c
}

func TestSearchOnAnotherConnectionDoesNotCancelThisOne(t *testing.T) {
	f := startDaemon(t)
	a, _ := dial(t, f.sock)
	b, _ := dial(t, f.sock)
	heavy := searchTree(t, 600, 3) // 1800 lines: under the cap, many files to read
	small := searchTree(t, 1, 1)
	admitAll(t, a, heavy, small)
	aBatches := watchSearch(a, nil)
	bBatches := watchSearch(b, nil)

	startSearch(t, a, "a1", heavy, stallBound)
	startSearch(t, b, "b1", small, stallBound)

	if done, lines := waitDone(t, bBatches, "b1", stallBound); done.Event.Error != "" || lines != 1 {
		t.Errorf("b1 = %+v with %d lines, want 1 line and no error", done.Event, lines)
	}
	done, lines := waitDone(t, aBatches, "a1", stallBound)
	if done.Event.Error != "" || done.Event.Truncated != "" || lines != 1800 {
		t.Errorf("a1 = %+v with %d lines, want all 1800 lines: another connection's search must not cancel it", done.Event, lines)
	}
}

func TestSearchOnAStuckConnectionDoesNotStallAnother(t *testing.T) {
	f := startDaemon(t)
	heavy := searchTree(t, 40, 100) // 4000 lines: capped at 2000, ten batches and more
	small := searchTree(t, 1, 1)
	b, _ := dial(t, f.sock)
	admitAll(t, b, heavy, small)

	a := pipeConn(t, f)
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) }) // runs before the pipe closes
	aBatches := watchSearch(a, hold)
	startSearch(t, a, "a1", heavy, stallBound)
	wait(t, aBatches, "a1's first batch") // a's reader is now stuck in it

	bBatches := watchSearch(b, nil)
	startSearch(t, b, "b1", small, stallBound)
	if done, lines := waitDone(t, bBatches, "b1", stallBound); done.Event.Error != "" || lines != 1 {
		t.Errorf("b1 = %+v with %d lines, want 1 line and no error", done.Event, lines)
	}
	startSearch(t, b, "b2", heavy, stallBound)
	ctx, cancel := context.WithTimeout(context.Background(), stallBound)
	defer cancel()
	if err := b.Call(ctx, wire.MethodSearchCancel, searchCancelParams{ID: "b2"}, nil); err != nil {
		t.Fatalf("search.cancel b2 with another connection stuck = %v", err)
	}
}

func TestSearchStartOnTheSameConnectionReplacesItsSearch(t *testing.T) {
	f := startDaemon(t)
	a, _ := dial(t, f.sock)
	heavy := searchTree(t, 600, 3)
	small := searchTree(t, 1, 1)
	admitAll(t, a, heavy, small)
	batches := watchSearch(a, nil)

	startSearch(t, a, "s1", heavy, stallBound)
	startSearch(t, a, "s2", small, stallBound)
	// Whatever s1 sent went out before s2's first event; nothing of s1 may
	// follow one, and s2 runs to its end.
	timer := time.NewTimer(stallBound)
	defer timer.Stop()
	seenS2 := false
	for {
		select {
		case got := <-batches:
			switch {
			case got.ID == "s1" && seenS2:
				t.Fatalf("s1 sent %+v after s2 replaced it", got.Event)
			case got.ID == "s2":
				seenS2 = true
				if got.Event.Done {
					if got.Event.Error != "" {
						t.Errorf("s2 = %+v", got.Event)
					}
					return
				}
			}
		case <-timer.C:
			t.Fatal("s2: no final event")
		}
	}
}

func TestSearchOfAClosedConnectionIsDropped(t *testing.T) {
	ended := make(chan string, 4)
	f := startDaemon(t, func(d *Daemon) { d.onSearchEnd = func(id string) { ended <- id } })
	heavy := searchTree(t, 40, 100)
	b, _ := dial(t, f.sock)
	admitAll(t, b, heavy)

	a := pipeConn(t, f)
	hold := make(chan struct{})
	defer close(hold)
	aBatches := watchSearch(a, hold)
	startSearch(t, a, "a1", heavy, stallBound)
	wait(t, aBatches, "a1's first batch")

	_ = a.Close() // the Mac goes away mid-search, its reader stuck
	if got := wait(t, ended, "a1's state to be dropped"); got != "a1" {
		t.Errorf("dropped %q, want a1", got)
	}
}
