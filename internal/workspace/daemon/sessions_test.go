package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"regexp"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F5.3.T3: the session registry, sessions.list (frozen v1) and sessions.end.

func listSessions(t *testing.T, c *wire.Conn) []SessionInfo {
	t.Helper()
	var got []SessionInfo
	if err := c.Call(ctxT(t), wire.MethodSessionsList, nil, &got); err != nil {
		t.Fatalf("sessions.list: %v", err)
	}
	return got
}

func TestAnOpenTerminalIsListedWithKindTerminalAndItsTitle(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	if got := listSessions(t, c); len(got) != 0 {
		t.Fatalf("a fresh daemon lists %+v", got)
	}
	id := open(t, c, "/bin/sh")

	got := listSessions(t, c)
	if len(got) != 1 {
		t.Fatalf("sessions.list = %+v, want one session", got)
	}
	s := got[0]
	if s.ID != id || s.Kind != "terminal" || s.Title != "sh" || s.Dir != f.home {
		t.Errorf("session = %+v, want id %s kind terminal title sh dir %s", s, id, f.home)
	}
	if _, err := time.Parse(time.RFC3339, s.Started); err != nil {
		t.Errorf("started %q is not RFC 3339: %v", s.Started, err)
	}

	// The shape is frozen v1: exactly these keys, lower case.
	var raw []map[string]any
	if err := c.Call(ctxT(t), wire.MethodSessionsList, nil, &raw); err != nil {
		t.Fatal(err)
	}
	want := []string{"dir", "id", "kind", "started", "title"}
	if len(raw) != 1 || len(raw[0]) != len(want) {
		t.Fatalf("sessions.list JSON = %v, want one object with keys %v", raw, want)
	}
	for _, k := range want {
		if _, ok := raw[0][k].(string); !ok {
			t.Errorf("sessions.list JSON %v has no string %q", raw[0], k)
		}
	}
}

func TestSessionsListIsAnEmptyArrayNotNull(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	var raw json.RawMessage
	if err := c.Call(ctxT(t), wire.MethodSessionsList, nil, &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Errorf("sessions.list with no session = %s, want []", raw)
	}
}

func TestSessionsEndEndsTheShellAndUnlistsIt(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	id, st := openShell(t, c)
	input(t, st, "echo pid:$$:\n")
	m := regexp.MustCompile(`pid:(\d+):`).FindStringSubmatch(readUntil(t, st, regexp.MustCompile(`pid:\d+:`)))
	pid, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("sessions.end: %v", err)
	}
	// sessions.end answers once the shell was reaped and unlisted.
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("shell %d is still there after sessions.end: %v", pid, err)
	}
	if got := listSessions(t, c); len(got) != 0 {
		t.Errorf("sessions.list after sessions.end = %+v", got)
	}
	// Ended by the person, it is not kept for a late attach either.
	if _, ok := f.d.sessions.Get(id); ok {
		t.Error("a session ended by sessions.end is still registered")
	}
	if err := c.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: id}, nil); !isSessionEnded(err) {
		t.Errorf("second sessions.end = %v, want remote.session_ended", err)
	}
}

func TestSessionsEndOfAnUnattachedSessionEndsIt(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	id := open(t, c)
	if err := c.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: id}, nil); err != nil {
		t.Fatalf("sessions.end: %v", err)
	}
	if got := listSessions(t, c); len(got) != 0 {
		t.Errorf("sessions.list after sessions.end = %+v", got)
	}
}

// Two daemons started in a row, even drawing the very same random stream,
// never hand out the same id: each one's start salts its ids.
func TestIDsOfTwoDaemonsStartedInARowNeverCollide(t *testing.T) {
	const draws = 1000
	start := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	hex12 := regexp.MustCompile(`^[0-9a-f]{12}$`)
	seen := map[string]int{}
	for daemon, started := range []time.Time{start, start.Add(time.Nanosecond)} {
		seeded := rand.NewChaCha8([32]byte{1, 2, 3}) // the same seed for both
		r := newRegistry(seeded, registrySalt(started, 4242))
		for range draws {
			id, err := r.Register(Entry{})
			if err != nil {
				t.Fatal(err)
			}
			if !hex12.MatchString(id) {
				t.Fatalf("id %q is not 12 hex", id)
			}
			if prev, dup := seen[id]; dup {
				t.Fatalf("daemon %d drew %s, already drawn by daemon %d", daemon, id, prev)
			}
			seen[id] = daemon
		}
	}
	if len(seen) != 2*draws {
		t.Errorf("%d distinct ids, want %d", len(seen), 2*draws)
	}
}

// A random source that repeats itself still never gets an id reused, even
// after the session holding it ended.
func TestAnEndedIDIsNeverHandedOutAgain(t *testing.T) {
	block := []byte{9, 9, 9, 9, 9, 9, 9, 9}
	other := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	src := bytes.NewReader(bytes.Join([][]byte{block, block, other}, nil))
	r := newRegistry(src, registrySalt(time.Unix(0, 0), 1))
	first, err := r.Register(Entry{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.End(first); !ok {
		t.Fatal("End did not find the session")
	}
	second, err := r.Register(Entry{})
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatalf("id %s was handed out twice", first)
	}
}
