package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Entry is one session the daemon holds: what sessions.list shows, and the
// local host's own id for it.
type Entry struct {
	workspace.Session
	Term string // the local Terminals id behind a "terminal" session
}

// Registry is the daemon's sessions (arch 002, C4 *Sessions*): random 12-hex
// ids, never reused while the daemon lives, and salted with the daemon's
// start so that another daemon of the same user (a restart) draws from a
// different space even if its random source repeated.
type Registry interface {
	// Register adds e under a fresh id, which it returns; e.ID is ignored.
	Register(e Entry) (string, error)
	Get(id string) (Entry, bool)
	// List is every live session, oldest first: an ended one is not listed.
	List() []workspace.Session
	// Ended marks id as ended: its command is gone, but Get still finds it
	// until End, so a client can still attach for its output and exit. It is
	// no longer listed nor counted as live, and its Gone is closed.
	Ended(id string)
	// End removes id and returns what it held; false when it was not there.
	End(id string) (Entry, bool)
	// Gone is closed when id ends or leaves the registry; nil when it is not
	// there or has ended.
	Gone(id string) <-chan struct{}
}

// NewRegistry is an in-memory Registry drawing from crypto/rand, salted with
// this process's id and the current time.
func NewRegistry() Registry {
	return newRegistry(rand.Reader, registrySalt(time.Now(), os.Getpid()))
}

// newRegistry is a Registry whose ids are the first 6 bytes of
// sha256(salt || 8 bytes of rnd).
func newRegistry(rnd io.Reader, salt []byte) *memRegistry {
	return &memRegistry{
		rnd:     rnd,
		salt:    append([]byte(nil), salt...),
		entries: map[string]Entry{},
		order:   map[string]int{},
		used:    map[string]bool{},
		gone:    map[string]chan struct{}{},
		ended:   map[string]bool{},
	}
}

// registrySalt is what tells one daemon's ids from the next one's: its start
// time to the nanosecond and its pid. Two daemons of one user never run at
// once (the lock), so a restart always has a later start.
func registrySalt(started time.Time, pid int) []byte {
	b := make([]byte, 16)
	binary.BigEndian.PutUint64(b[:8], uint64(started.UnixNano()))
	binary.BigEndian.PutUint64(b[8:], uint64(pid)) // #nosec G115 -- a pid is never negative
	return b
}

type memRegistry struct {
	mu      sync.Mutex
	rnd     io.Reader
	salt    []byte
	seq     int
	entries map[string]Entry
	order   map[string]int
	used    map[string]bool // every id handed out, so an ended one is never reused
	gone    map[string]chan struct{}
	ended   map[string]bool // registered sessions whose command is gone (Ended)
	// onCount, when set, is told how many sessions are live after each
	// Register, Ended and End, with r.mu held (the idle watch; it never
	// calls back).
	onCount func(n int)
}

// idBytes is 6 bytes: 12 hex digits.
const idBytes = 6

// newID draws an id. Called with r.mu held (rnd need not be safe for
// concurrent use).
func (r *memRegistry) newID() (string, error) {
	var b [8]byte
	if _, err := io.ReadFull(r.rnd, b[:]); err != nil {
		return "", fmt.Errorf("session id: %w", err)
	}
	h := sha256.New()
	h.Write(r.salt)
	h.Write(b[:])
	return hex.EncodeToString(h.Sum(nil)[:idBytes]), nil
}

func (r *memRegistry) Register(e Entry) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		id, err := r.newID()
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
		r.gone[id] = make(chan struct{})
		r.counted()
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
		if !r.ended[id] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return r.order[ids[i]] < r.order[ids[j]] })
	out := make([]workspace.Session, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.entries[id].Session)
	}
	return out
}

func (r *memRegistry) Ended(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[id]; !ok || r.ended[id] {
		return
	}
	r.ended[id] = true
	r.closeGone(id)
	r.counted()
}

func (r *memRegistry) End(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if ok {
		delete(r.entries, id)
		delete(r.order, id)
		delete(r.ended, id)
		r.closeGone(id)
		r.counted()
	}
	return e, ok
}

// closeGone closes id's Gone, once. Called with r.mu held.
func (r *memRegistry) closeGone(id string) {
	if ch, ok := r.gone[id]; ok {
		close(ch)
		delete(r.gone, id)
	}
}

func (r *memRegistry) Gone(id string) <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ch, ok := r.gone[id]; ok {
		return ch
	}
	return nil
}

func (r *memRegistry) counted() {
	if r.onCount != nil {
		r.onCount(len(r.entries) - len(r.ended))
	}
}

// --- sessions.list and sessions.end ---

// SessionInfo is one element of sessions.list's result. Its JSON shape is
// frozen v1 (arch 002, *Wire methods*): a client of any later version reads
// it to list and end a daemon's sessions before replacing it, so its fields
// and names never change; a new field may only be added.
type SessionInfo struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // "terminal" | "chat"
	Title   string `json:"title"`
	Dir     string `json:"dir"`
	Started string `json:"started"` // RFC 3339, UTC
}

// sessionEndTimeout bounds how long sessions.end waits for a hung-up
// session's command to exit.
const sessionEndTimeout = 5 * time.Second

// sessionsList answers every live session, oldest first; never null. A
// terminal whose command ended is not live, even while it is kept for a late
// attach (termExited).
func (c *conn) sessionsList(context.Context, json.RawMessage) (any, error) {
	all := c.d.sessions.List()
	out := make([]SessionInfo, 0, len(all))
	for _, s := range all {
		out = append(out, SessionInfo{ID: s.ID, Kind: s.Kind, Title: s.Title, Dir: s.Dir, Started: s.Started})
	}
	return out, nil
}

// sessionsEnd ends session id: its terminal is hung up and the call answers
// once the command has exited and the session left the registry. A command
// that outlives the hang-up past sessionEndTimeout stays listed, and the
// call fails, so it can be tried again. A session that ended (before or by
// this call) is not kept for a late attach: the person ended it, so the
// output and exit the local host held for one are let go.
func (c *conn) sessionsEnd(ctx context.Context, params json.RawMessage) (any, error) {
	var p termIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if e, ok := c.d.sessions.Get(p.ID); ok && e.Kind == "chat" {
		return nil, c.d.endChat(ctx, p.ID) // answers once the agent has ended
	}
	e, err := c.entry(p.ID)
	if err != nil {
		return nil, err
	}
	gone := c.d.sessions.Gone(e.ID)
	if gone == nil { // its command exited already
		c.discard(ctx, e)
		return nil, nil
	}
	if err := c.terms().Close(ctx, e.Term); err != nil {
		if errors.Is(err, local.ErrNoTerminal) {
			c.d.forgetTerm(e.Term)
			return nil, nil
		}
		return nil, err
	}
	select {
	case <-gone:
		c.discard(ctx, e)
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.d.after(sessionEndTimeout):
		return nil, &wire.Error{Code: wire.CodeInternal, Message: "session " + e.ID + " was hung up but its command has not exited"}
	}
}

// discard lets go of the ended session e: closing an ended terminal drops
// what the local host kept of it, whose OnForget takes e out of the
// registry. An attachment still delivering e's exit gets it all the same.
func (c *conn) discard(ctx context.Context, e Entry) {
	if err := c.terms().Close(ctx, e.Term); errors.Is(err, local.ErrNoTerminal) {
		c.d.forgetTerm(e.Term) // gone already, or never there: the registry follows
	}
}

// discardTerm is discard for terminal term whose exit was sent to a client.
func (d *Daemon) discardTerm(term string) {
	if err := d.host.Terminals().Close(context.Background(), term); errors.Is(err, local.ErrNoTerminal) {
		d.forgetTerm(term)
	}
}
