package state

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// AllEvents against a real database, because what it is for is the ordering
// and the tail, and both live in the SQL.
func TestAllEventsIsChronologicalAcrossTasks(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1", "T2")

	// Appended out of order on purpose, and two share a timestamp.
	rows := []struct{ task, etype, ts string }{
		{"T2", "dispatch", "2026-09-11T10:05:00Z"},
		{"T1", "dispatch", "2026-09-11T10:00:00Z"},
		{"T1", "success", "2026-09-11T10:05:00Z"},
		{"T2", "fail", "2026-09-11T10:10:00Z"},
	}
	for i, r := range rows {
		if err := b.AppendEvent(ctx, "run-1", Event{
			EventType: r.etype, TaskID: r.task, Backend: "claude", TS: r.ts,
			Extra: map[string]any{"pid": i},
		}); err != nil {
			t.Fatalf("AppendEvent %d: %v", i, err)
		}
	}

	all, err := b.AllEvents(ctx, 0)
	if err != nil {
		t.Fatalf("AllEvents: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d events, want 4", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].TS < all[i-1].TS {
			t.Fatalf("not chronological: %q after %q", all[i].TS, all[i-1].TS)
		}
	}
	// The two rows sharing 10:05 keep insertion order, which is id order —
	// T2's dispatch was written first.
	if all[1].TaskID != "T2" || all[2].TaskID != "T1" {
		t.Errorf("tie at 10:05 resolved as %s then %s, want T2 then T1",
			all[1].TaskID, all[2].TaskID)
	}
}

// n > 0 is the TAIL, still oldest first. "The last 2 events" read forwards is
// how a person follows what just happened.
func TestAllEventsTailKeepsChronologicalOrder(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	for _, ts := range []string{
		"2026-09-11T10:00:00Z", "2026-09-11T10:01:00Z", "2026-09-11T10:02:00Z",
	} {
		if err := b.AppendEvent(ctx, "run-1", Event{
			EventType: "dispatch", TaskID: "T1", Backend: "claude", TS: ts,
			Extra: map[string]any{"pid": ts},
		}); err != nil {
			t.Fatalf("AppendEvent: %v", err)
		}
	}

	got, err := b.AllEvents(ctx, 2)
	if err != nil {
		t.Fatalf("AllEvents: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d events, want 2", len(got))
	}
	if got[0].TS != "2026-09-11T10:01:00Z" || got[1].TS != "2026-09-11T10:02:00Z" {
		t.Errorf("tail = %q, %q; want the newest two, oldest first", got[0].TS, got[1].TS)
	}
}

// A project with no events answers an empty list, not an error. An empty log
// is the normal state of a project nobody has run yet.
func TestAllEventsOnAnUntouchedProject(t *testing.T) {
	got, err := seeded(t, "T1").AllEvents(context.Background(), 0)
	if err != nil {
		t.Fatalf("AllEvents: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d events on a project that has never run", len(got))
	}
}

// Another project's events are another project's. The dashboard reads through
// this and a leak here would be one project's log rendered on another's page.
func TestAllEventsIsScopedToItsProject(t *testing.T) {
	ctx := context.Background()
	db, _, err := Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	a := NewSQLite(db, "alpha", "/tmp/alpha")
	z := NewSQLite(db, "zulu", "/tmp/zulu")
	if err := a.Bootstrap(ctx, tasks("A1")); err != nil {
		t.Fatalf("bootstrap alpha: %v", err)
	}
	if err := z.Bootstrap(ctx, tasks("Z1")); err != nil {
		t.Fatalf("bootstrap zulu: %v", err)
	}

	if err := a.AppendEvent(ctx, "run-a", Event{
		EventType: "dispatch", TaskID: "A1", Backend: "claude",
		TS: "2026-09-11T10:00:00Z", Extra: map[string]any{"pid": 1},
	}); err != nil {
		t.Fatalf("alpha AppendEvent: %v", err)
	}

	got, err2 := z.AllEvents(ctx, 0)
	if err2 != nil {
		t.Fatalf("zulu AllEvents: %v", err2)
	}
	if len(got) != 0 {
		t.Errorf("zulu sees %d of alpha's events", len(got))
	}
}

// ---- spend -----------------------------------------------------------------

// AllSpend against a real database: the ordering and the `since` cutoff are
// both in the SQL, and so is the one behaviour worth pinning — a row whose
// timestamp does not parse is dropped rather than dated to the epoch.
func TestAllSpendIsOrderedAndWindowed(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1", "T2")

	rows := []Spend{
		{TS: "2026-09-11T12:00:00Z", TaskID: "T2", Backend: "codex", Model: "gpt-5", TokensIn: 3, CostUSD: 0.3},
		{TS: "2026-09-11T10:00:00Z", TaskID: "T1", Backend: "claude", Model: "sonnet", TokensIn: 1, CostUSD: 0.1},
		{TS: "2026-09-11T12:00:00Z", TaskID: "T1", Backend: "claude", Model: "sonnet", TokensIn: 2, CostUSD: 0.2},
		{TS: "not a timestamp", TaskID: "T1", Backend: "claude", Model: "sonnet", TokensIn: 9, CostUSD: 9},
	}
	for i, r := range rows {
		if err := b.RecordSpend(ctx, r); err != nil {
			t.Fatalf("RecordSpend %d: %v", i, err)
		}
	}

	all, err := b.AllSpend(ctx, time.Time{})
	if err != nil {
		t.Fatalf("AllSpend: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("got %d rows, want 3 — the undated one is dropped, not dated to the epoch", len(all))
	}
	// Chronological, and the two sharing 12:00 break the tie on task id.
	want := []string{"T1", "T1", "T2"}
	for i, w := range want {
		if all[i].TaskID != w {
			t.Errorf("row %d is %s, want %s (order is ts then task id)", i, all[i].TaskID, w)
		}
	}

	cutoff, _ := ParseTS("2026-09-11T11:00:00Z")
	windowed, err := b.AllSpend(ctx, cutoff)
	if err != nil {
		t.Fatalf("AllSpend windowed: %v", err)
	}
	if len(windowed) != 2 {
		t.Fatalf("got %d rows since 11:00, want 2", len(windowed))
	}
	// It crosses backends — that is what separates it from SpendSince.
	backends := map[string]bool{}
	for _, s := range windowed {
		backends[s.Backend] = true
	}
	if !backends["claude"] || !backends["codex"] {
		t.Errorf("saw backends %v, want both claude and codex", backends)
	}
}

func TestAllSpendIsScopedToItsProject(t *testing.T) {
	ctx := context.Background()
	db, _, err := Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	a := NewSQLite(db, "alpha", "/tmp/alpha")
	z := NewSQLite(db, "zulu", "/tmp/zulu")
	if err := a.Bootstrap(ctx, tasks("A1")); err != nil {
		t.Fatalf("bootstrap alpha: %v", err)
	}
	if err := z.Bootstrap(ctx, tasks("Z1")); err != nil {
		t.Fatalf("bootstrap zulu: %v", err)
	}
	if err := a.RecordSpend(ctx, Spend{
		TS: "2026-09-11T10:00:00Z", TaskID: "A1", Backend: "claude", Model: "sonnet", CostUSD: 1,
	}); err != nil {
		t.Fatalf("alpha RecordSpend: %v", err)
	}

	got, err := z.AllSpend(ctx, time.Time{})
	if err != nil {
		t.Fatalf("zulu AllSpend: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("zulu sees %d of alpha's spend rows", len(got))
	}
}

func TestRunEnd(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	other := NewSQLite(b.db, "other", "/tmp/other")

	add := func(b *SQLite, run, etype, task, ts string, pid int) {
		t.Helper()
		if err := b.AppendEvent(ctx, run, Event{
			EventType: etype, TaskID: task, TS: ts, Extra: map[string]any{"pid": pid},
		}); err != nil {
			t.Fatalf("AppendEvent %s: %v", etype, err)
		}
	}
	// "both": the newest run_ended wins over a later sprint_done.
	add(b, "both", "run_ended", "", "2026-09-11T10:00:00Z", 1)
	add(b, "both", "run_ended", "", "2026-09-11T10:01:00Z", 2)
	add(b, "both", "sprint_done", "", "2026-09-11T10:02:00Z", 3)
	// "sprint": sprint_done alone, then a later event that is neither.
	add(b, "sprint", "sprint_done", "", "2026-09-11T11:00:00Z", 1)
	add(b, "sprint", "block", "T1", "2026-09-11T11:05:00Z", 2)
	// "open": neither; the newest by time, not by id, is the last.
	add(b, "open", "dispatch", "T1", "2026-09-11T12:30:00Z", 1)
	add(b, "open", "block", "T1", "2026-09-11T12:00:00Z", 2)
	// "swept": a later sweep writes reconciled under a dead run's id.
	add(b, "swept", "dispatch", "T1", "2026-09-11T14:00:00Z", 1)
	add(b, "swept", "reconciled", "T1", "2026-09-11T15:00:00Z", 2)
	// Another project's events under the same run ids.
	add(other, "open", "run_ended", "", "2026-09-11T13:00:00Z", 9)
	add(other, "sprint", "run_ended", "", "2026-09-11T13:00:00Z", 9)

	for _, c := range []struct{ run, event, ts, last string }{
		{"both", "run_ended", "2026-09-11T10:01:00Z", "2026-09-11T10:02:00Z"},
		{"sprint", "sprint_done", "2026-09-11T11:00:00Z", "2026-09-11T11:05:00Z"},
		{"open", "", "", "2026-09-11T12:30:00Z"},
		{"swept", "", "", "2026-09-11T14:00:00Z"},
		{"absent", "", "", ""},
	} {
		got, err := b.RunEnd(ctx, c.run)
		if err != nil {
			t.Fatalf("RunEnd(%s): %v", c.run, err)
		}
		if got.LastTS != c.last {
			t.Errorf("%s: LastTS = %q, want %q", c.run, got.LastTS, c.last)
		}
		switch {
		case c.event == "":
			if got.Event != nil {
				t.Errorf("%s: Event = %+v, want nil", c.run, got.Event)
			}
		case got.Event == nil:
			t.Errorf("%s: no event, want %s", c.run, c.event)
		case got.Event.EventType != c.event || got.Event.TS != c.ts || got.Event.RunID != c.run:
			t.Errorf("%s: Event = %+v, want %s at %s", c.run, got.Event, c.event, c.ts)
		}
	}
}

// An older orch on the same file can write a time as +00:00. As text it goes
// before the same second with a Z, never on the wrong side of another second,
// and it is read back in the one spelling.
func TestRunEndReadsAnOldSpellingOfATime(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		stored []string
		want   string
	}{
		"the newest is the old one": {[]string{"2026-09-11T10:00:00Z", "2026-09-11T10:00:01+00:00"}, "2026-09-11T10:00:01Z"},
		"the newest is the new one": {[]string{"2026-09-11T10:00:01Z", "2026-09-11T10:00:00.900000+00:00"}, "2026-09-11T10:00:01Z"},
		"the same second twice":     {[]string{"2026-09-11T10:00:00Z", "2026-09-11T10:00:00.900000+00:00"}, "2026-09-11T10:00:00Z"},
		"only the old one":          {[]string{"2026-09-11T10:00:00.900000+00:00"}, "2026-09-11T10:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			b := seeded(t, "T1")
			for i, ts := range c.stored {
				// Not AppendEvent, which would write the one spelling.
				if _, err := b.db.write.ExecContext(ctx,
					`INSERT INTO events (project_id, run_id, event_type, task_id, ts, extra_json, dedup_hash)
					 VALUES (?, 'run', 'dispatch', 'T1', ?, '{}', ?)`, b.projectID, ts, i); err != nil {
					t.Fatal(err)
				}
			}
			got, err := b.RunEnd(ctx, "run")
			if err != nil {
				t.Fatalf("RunEnd: %v", err)
			}
			if got.LastTS != c.want {
				t.Errorf("LastTS = %q, want %q", got.LastTS, c.want)
			}
		})
	}
}

// ---- LastEvent -------------------------------------------------------------

// rawEvent inserts a row with its ts as given: AppendEvent would write the one
// spelling, and an older orch on the same file does not.
func rawEvent(t *testing.T, b *SQLite, etype, ts string) {
	t.Helper()
	if _, err := b.db.write.ExecContext(context.Background(),
		`INSERT INTO events (project_id, run_id, event_type, task_id, ts)
		 VALUES (?, 'r', ?, 'T1', ?)`, b.projectID, etype, ts); err != nil {
		t.Fatalf("raw insert %q: %v", ts, err)
	}
}

// sameAsAllEvents fails unless LastEvent answers the one event AllEvents
// calls the newest, and returns it.
func sameAsAllEvents(t *testing.T, b *SQLite) Event {
	t.Helper()
	ctx := context.Background()
	all, err := b.AllEvents(ctx, 1)
	if err != nil || len(all) != 1 {
		t.Fatalf("AllEvents(1) = %d events, %v", len(all), err)
	}
	got, ok, err := b.LastEvent(ctx)
	if err != nil || !ok {
		t.Fatalf("LastEvent = ok %v, %v", ok, err)
	}
	if !reflect.DeepEqual(got, all[0]) {
		t.Errorf("LastEvent = %+v, AllEvents(1) = %+v", got, all[0])
	}
	return got
}

// Compared after every insert, so each prefix of the log is an order of its
// own.
func TestLastEventIsTheNewestByTime(t *testing.T) {
	for name, stored := range map[string][]string{
		"mixed spellings": {
			"2026-09-04T10:00:00+02:00", "2026-09-04T09:00:00Z",
			"2026-09-04T08:30:00.123456+00:00", "2026-09-04T08:45:00",
		},
		// As text the +02:00 one is the newest; in time it is the oldest.
		"an offset that reads later": {"2026-09-04T09:00:00Z", "2026-09-04T10:00:00+02:00"},
		"written late, dated earlier": {
			"2026-09-04T09:00:00Z", "2026-09-04T11:00:00Z",
			"2026-09-04T07:00:00Z", "2026-09-04T10:59:59+00:00",
		},
		"the same time twice": {
			"2026-09-04T09:00:00Z", "2026-09-04T09:00:00+00:00",
			"2026-09-04T11:00:00+02:00", "2026-09-04T08:00:00Z",
		},
		"a time nothing can read": {"nonsense", "2026-09-04T09:00:00Z", "", "also nonsense"},
		"no time can be read":     {"nonsense", "", "also nonsense"},
	} {
		t.Run(name, func(t *testing.T) {
			b := seeded(t, "T1")
			for i, ts := range stored {
				rawEvent(t, b, fmt.Sprintf("e%d", i), ts)
				sameAsAllEvents(t, b)
			}
		})
	}
}

func TestLastEventBreaksATieByID(t *testing.T) {
	b := seeded(t, "T1")
	for _, etype := range []string{"dispatch", "fail", "block"} {
		rawEvent(t, b, etype, "2026-09-11T10:00:00Z")
	}
	if got := sameAsAllEvents(t, b); got.EventType != "block" {
		t.Errorf("last event is %q, want block, the higher id", got.EventType)
	}
}

func TestLastEventOnAnUntouchedProject(t *testing.T) {
	got, ok, err := seeded(t, "T1").LastEvent(context.Background())
	if err != nil || ok {
		t.Errorf("LastEvent = %+v, %v, %v; want none", got, ok, err)
	}
}

func TestLastEventIsScopedToItsProject(t *testing.T) {
	b := seeded(t, "T1")
	other := NewSQLite(b.db, "other", "/tmp/other")
	if err := other.Bootstrap(context.Background(), tasks("Z1")); err != nil {
		t.Fatalf("bootstrap other: %v", err)
	}
	rawEvent(t, other, "theirs", "2026-09-11T12:00:00Z")
	if got, ok, err := b.LastEvent(context.Background()); err != nil || ok {
		t.Errorf("LastEvent = %+v, %v, %v; want none of another project's", got, ok, err)
	}
	rawEvent(t, b, "ours", "2026-09-11T10:00:00Z")
	rawEvent(t, other, "theirs", "2026-09-11T13:00:00Z")
	if got := sameAsAllEvents(t, b); got.EventType != "ours" {
		t.Errorf("last event is %q, want ours", got.EventType)
	}
}

// The stated limit: only the last lastEventTail ids are read, so a newest time
// written further back than that is not found.
func TestLastEventStatedLimitIsTheTailByID(t *testing.T) {
	b := seeded(t, "T1")
	rawEvent(t, b, "newest-time", "2026-09-11T23:00:00Z")
	for i := range lastEventTail - 1 {
		rawEvent(t, b, "filler", FormatTS(time.Date(2026, 9, 11, 10, 0, i, 0, time.UTC)))
	}
	// lastEventTail ids back, the newest included: still found.
	if got := sameAsAllEvents(t, b); got.EventType != "newest-time" {
		t.Fatalf("last event is %q, want newest-time", got.EventType)
	}
	rawEvent(t, b, "last-written", "2026-09-11T11:00:00Z")
	got, ok, err := b.LastEvent(context.Background())
	if err != nil || !ok || got.EventType != "last-written" {
		t.Errorf("LastEvent = %q, %v, %v; want last-written, the newest of the tail", got.EventType, ok, err)
	}
}

// The limit saves nothing if SQLite reads the project's events and sorts them.
func TestLastEventWalksBackFromTheEnd(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	rows, err := b.db.read.QueryContext(ctx, "EXPLAIN QUERY PLAN "+lastEventQuery, b.projectID, lastEventTail)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var step string
		if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, step)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan, []string{"SCAN events"}) {
		t.Errorf("plan = %q, want the primary key walked and no TEMP B-TREE", plan)
	}
}
