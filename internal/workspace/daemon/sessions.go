package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Entry is one session the daemon holds: what sessions.list shows, and the
// local host's own id for it.
type Entry struct {
	workspace.Session
	Term string // the local Terminals id behind a "terminal" session
}

// Registry is the daemon's sessions (arch 002, C4 *Sessions*): random 12-hex
// ids, never reused while the daemon lives (F5.3 makes them unique across
// restarts too, with the boot and start time it records).
type Registry interface {
	// Register adds e under a fresh id, which it returns; e.ID is ignored.
	Register(e Entry) (string, error)
	Get(id string) (Entry, bool)
	// List is every session, oldest first.
	List() []workspace.Session
	// End removes id and returns what it held; false when it was not there.
	End(id string) (Entry, bool)
}

// NewRegistry is an in-memory Registry.
func NewRegistry() Registry {
	return &memRegistry{entries: map[string]Entry{}, order: map[string]int{}, used: map[string]bool{}}
}

type memRegistry struct {
	mu      sync.Mutex
	seq     int
	entries map[string]Entry
	order   map[string]int
	used    map[string]bool // every id handed out, so an ended one is never reused
}

// idBytes is 6 random bytes: 12 hex digits.
const idBytes = 6

func newID() (string, error) {
	var b [idBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("session id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func (r *memRegistry) Register(e Entry) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		id, err := newID()
		if err != nil {
			return "", err
		}
		if r.used[id] {
			continue
		}
		r.used[id] = true
		e.ID = id
		r.entries[id] = e
		r.seq++
		r.order[id] = r.seq
		return id, nil
	}
}

func (r *memRegistry) Get(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	return e, ok
}

func (r *memRegistry) List() []workspace.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.entries))
	for id := range r.entries {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.order[ids[i]] < r.order[ids[j]] })
	out := make([]workspace.Session, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.entries[id].Session)
	}
	return out
}

func (r *memRegistry) End(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if ok {
		delete(r.entries, id)
		delete(r.order, id)
	}
	return e, ok
}
