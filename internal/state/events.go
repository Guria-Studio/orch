package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
)

// AllEvents returns events across every task, oldest first. n <= 0 means all;
// n > 0 returns the TAIL — the newest n, still in chronological order.
//
// `Events` answers "what happened to this task"; this answers "what happened",
// which is the question a log view and any per-task aggregate both start from.
// Doing it as one query rather than a loop over `Events` matters at both ends:
// a project with 400 tasks is 400 round trips, and a log view that fetched
// per task could not order the result without reading everything anyway.
//
// # Ordering
//
// By time, then by `id`. Python sorts its merged JSONL + SQLite rows with
// `sort(key=ts)`, which is stable, so rows sharing a timestamp keep the order
// they were read in — insertion order, which is `id`. Two events inside the
// same second are not rare: a dispatch and its block land together all the
// time. Ordering by `id` alone would be right for one project and wrong for
// one that migrated from JSONL, where ids were assigned at import.
//
// Sorted in Go on the parsed time, not with `ORDER BY ts`: migration 015 made
// every stored spelling canonical, but an older orch still running against
// the same file can write `+00:00` after it, and as text `...09:00:00Z` sorts
// after `...10:00:00+02:00`. The tail is cut after the sort, so it reads every
// row; a project's events are thousands, not millions.
func (b *SQLite) AllEvents(ctx context.Context, n int) ([]Event, error) {
	rows, err := b.db.read.QueryContext(ctx,
		`SELECT id, run_id, event_type, task_id, COALESCE(backend, ''), ts,
		        COALESCE(extra_json, '{}')
		   FROM events
		  WHERE project_id = ?
		  ORDER BY id`, b.projectID)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Event
	for rows.Next() {
		var (
			e     Event
			extra string
		)
		if err := rows.Scan(&e.ID, &e.RunID, &e.EventType, &e.TaskID,
			&e.Backend, &e.TS, &extra); err != nil {
			return nil, fmt.Errorf("scan event row: %w", err)
		}
		e.Extra = decodeExtra(extra)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	// Stable over id order, so equal times keep insertion order. An
	// unreadable ts parses as the zero time and sorts first, as '' did in SQL.
	slices.SortStableFunc(out, func(a, b Event) int {
		ta, _ := ParseTS(a.TS)
		tb, _ := ParseTS(b.TS)
		return ta.Compare(tb)
	})
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out, nil
}

// lastEventTail is how many of the newest rows by id LastEvent reads.
const lastEventTail = 200

// NOT INDEXED walks the primary key backwards and stops at the limit. Left to
// choose, SQLite takes one of the project's indexes, reads every row of the
// project and sorts them in a temporary b-tree. Projects that share a database
// (an absolute state.sqlite_path) make the walk longer for one with few events,
// up to the whole table; the answer is the same.
const lastEventQuery = `SELECT id, run_id, event_type, task_id, COALESCE(backend, ''), ts,
		        COALESCE(extra_json, '{}')
		   FROM events NOT INDEXED
		  WHERE project_id = ?
		  ORDER BY id DESC LIMIT ?`

// LastEvent returns the newest event of the project, false when it has none:
// the one AllEvents(ctx, 1) answers, without reading the log.
//
// It reads the last lastEventTail rows by id and picks the newest by time, the
// higher id winning a tie. That is its limit: an event whose time is the
// newest but whose id is more than lastEventTail rows back (a JSONL import in
// a strange order, a clock that jumped) is not found, and the newest of the
// tail is answered instead. The times are compared here for the reason
// AllEvents gives.
func (b *SQLite) LastEvent(ctx context.Context) (Event, bool, error) {
	rows, err := b.db.read.QueryContext(ctx, lastEventQuery, b.projectID, lastEventTail)
	if err != nil {
		return Event{}, false, fmt.Errorf("query the last event: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var (
		last  Event
		at    time.Time
		extra string
		found bool
	)
	for rows.Next() {
		var (
			e   Event
			raw string
		)
		if err := rows.Scan(&e.ID, &e.RunID, &e.EventType, &e.TaskID,
			&e.Backend, &e.TS, &raw); err != nil {
			return Event{}, false, fmt.Errorf("scan event row: %w", err)
		}
		// Ids come down, so only a later time takes the place.
		if t, _ := ParseTS(e.TS); !found || t.After(at) {
			last, at, extra, found = e, t, raw, true
		}
	}
	if err := rows.Err(); err != nil {
		return Event{}, false, fmt.Errorf("iterate the last events: %w", err)
	}
	if found {
		last.Extra = decodeExtra(extra)
	}
	return last, found, nil
}

// RunEnd is what a run's history says about its end.
type RunEnd struct {
	// Event is the run's newest run_ended, else its newest sprint_done, else
	// nil.
	Event *Event
	// LastTS is the time of the run's newest event, "" when it has none:
	// newest by time, since a run that takes a dead one's tasks over writes
	// their outcomes under its id later, dated when each agent exited.
	// reconciled events do not count: a later sweep writes them too, and their
	// time is the clean-up's and not the death's.
	LastTS string
	// Options is the extra of the run's run_started event, nil for a run with
	// no limits or of an older orch.
	Options map[string]any
}

// RunEnd reads how a run ended without loading its history: both queries walk
// idx_events_run_ts, which SQLite would otherwise pass over for the project's
// index and read every event the project has.
//
// LastTS orders the times as text. That is time order for the Z every write
// has had since migration 015; the +00:00 an older orch can still write goes
// before the Z of its own second, and never past another second.
//
// One window stays open. An agent's exit is recorded (engine.RecordExit) before
// the first event dated at or after it. With --task-locks, when a run is killed
// in between, the run that takes the task over writes an outcome newer than the
// dead run's own last event, and LastTS moves forward to that exit.
func (b *SQLite) RunEnd(ctx context.Context, runID string) (RunEnd, error) {
	var out RunEnd
	err := b.db.read.QueryRowContext(ctx,
		`SELECT ts FROM events INDEXED BY idx_events_run_ts
		  WHERE run_id = ? AND project_id = ? AND event_type <> 'reconciled'
		  ORDER BY ts DESC, id DESC LIMIT 1`, runID, b.projectID).Scan(&out.LastTS)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return RunEnd{}, fmt.Errorf("read the last event of run %q: %w", runID, err)
	}
	out.LastTS = canonicalTS(out.LastTS)

	var options string
	err = b.db.read.QueryRowContext(ctx,
		`SELECT COALESCE(extra_json, '{}') FROM events INDEXED BY idx_events_run_ts
		  WHERE run_id = ? AND project_id = ? AND event_type = 'run_started'
		  ORDER BY id LIMIT 1`, runID, b.projectID).Scan(&options)
	switch {
	case err == nil:
		out.Options = decodeExtra(options)
	case !errors.Is(err, sql.ErrNoRows):
		return RunEnd{}, fmt.Errorf("read the options of run %q: %w", runID, err)
	}

	var (
		e     Event
		extra string
	)
	err = b.db.read.QueryRowContext(ctx,
		`SELECT id, run_id, event_type, task_id, COALESCE(backend, ''), ts,
		        COALESCE(extra_json, '{}')
		   FROM events INDEXED BY idx_events_run_ts
		  WHERE run_id = ? AND project_id = ?
		    AND event_type IN ('run_ended', 'sprint_done')
		  ORDER BY event_type = 'run_ended' DESC, id DESC LIMIT 1`, runID, b.projectID).
		Scan(&e.ID, &e.RunID, &e.EventType, &e.TaskID, &e.Backend, &e.TS, &extra)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return RunEnd{}, fmt.Errorf("read the end of run %q: %w", runID, err)
	}
	e.Extra = decodeExtra(extra)
	out.Event = &e
	return out, nil
}

// FirstEventBackend reports whether the project has any event of eventType and
// the backend of the earliest one, by id: what the onboarding progress reads
// (#378) — "has this project ever dispatched", and with which CLI.
func (b *SQLite) FirstEventBackend(ctx context.Context, eventType string) (backend string, ok bool, err error) {
	err = b.db.read.QueryRowContext(ctx,
		`SELECT COALESCE(backend, '') FROM events
		  WHERE project_id = ? AND event_type = ?
		  ORDER BY id LIMIT 1`, b.projectID, eventType).Scan(&backend)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("query the first %s event: %w", eventType, err)
	}
	return backend, true, nil
}
