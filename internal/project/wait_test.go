package project_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

var waitStart = time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)

// waitTS is the time s seconds after waitStart, as the database spells it.
func waitTS(s int) string { return state.FormatTS(waitStart.Add(time.Duration(s) * time.Second)) }

func waitRun(id, st string) *project.RunInfo { return &project.RunInfo{RunID: id, State: st} }

func blockedAt(since string) project.AttentionItem {
	return project.AttentionItem{TaskID: "T1", Reason: project.AttentionBlocked, Since: since}
}

func TestWaiter(t *testing.T) {
	const s = time.Second
	defaults := project.WaitOptions{Interval: 10 * s, Grace: 15 * s}
	with := func(f func(*project.WaitOptions)) project.WaitOptions {
		o := defaults
		f(&o)
		return o
	}
	since := func(n int) project.WaitOptions {
		return with(func(o *project.WaitOptions) { o.Since = waitStart.Add(time.Duration(n) * s) })
	}
	timeout := func(d time.Duration) project.WaitOptions {
		return with(func(o *project.WaitOptions) { o.Timeout = d })
	}
	reading := func(run *project.RunInfo, items ...project.AttentionItem) *project.WaitReading {
		return &project.WaitReading{Run: run, Attention: items}
	}
	live := waitRun("r1", project.RunLive)
	died := waitRun("r1", project.RunDied)
	finished := waitRun("r1", project.RunFinished)
	diedItem := project.AttentionItem{Reason: project.AttentionRunDied, Since: waitTS(-60)}

	// A look happens at seconds after the start; the last one of a case
	// decides it, and every earlier one must keep waiting.
	type look struct {
		at      time.Duration
		reading *project.WaitReading
	}
	cases := []struct {
		name  string
		opts  project.WaitOptions
		looks []look
		// reason "" with no err is "keep waiting", with sleep to check.
		reason string
		exit   int
		items  int
		sleep  time.Duration
		err    error
	}{
		{name: "live and quiet waits an interval", opts: defaults,
			looks: []look{{0, reading(live)}}, sleep: 10 * s},
		{name: "finished", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(finished)}},
			reason: project.WaitRunEnded, exit: project.WaitExitFinished},
		{name: "finished before the start, after the grace", opts: defaults,
			looks:  []look{{0, reading(finished)}, {10 * s, reading(finished)}, {15 * s, reading(finished)}},
			reason: project.WaitRunEnded, exit: project.WaitExitFinished},
		{name: "the grace is honoured, not the interval", opts: defaults,
			looks: []look{{0, reading(finished)}, {10 * s, reading(finished)}}, sleep: 5 * s},
		{name: "no grace", opts: with(func(o *project.WaitOptions) { o.Grace = 0 }),
			looks:  []look{{0, reading(finished)}},
			reason: project.WaitRunEnded, exit: project.WaitExitFinished},
		{name: "stopped", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(waitRun("r1", project.RunStopped))}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "stuck", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(waitRun("r1", project.RunStuck))}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "failed", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(waitRun("r1", project.RunFailed))}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "died with nothing left", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(died)}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "died with work left", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(died, diedItem)}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "an older orch's run", opts: defaults,
			looks:  []look{{0, reading(waitRun("r1", project.RunEnded))}, {15 * s, reading(waitRun("r1", project.RunEnded))}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "another run's agent still works", opts: defaults,
			looks: []look{{0, reading(&project.RunInfo{RunID: "r1", State: project.RunFinished, OthersLive: true})}},
			sleep: 10 * s},
		{name: "already blocked at the start", opts: defaults,
			looks:  []look{{0, reading(live, blockedAt(waitTS(-60)))}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "attention before the end", opts: defaults,
			looks:  []look{{0, reading(live)}, {10 * s, reading(finished, blockedAt(waitTS(5)))}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "a budget wait does not wake", opts: defaults,
			looks: []look{{0, reading(live, project.AttentionItem{Reason: project.AttentionBudgetWait, Since: waitTS(-5)})}},
			sleep: 10 * s},
		{name: "since drops what is not later", opts: since(-60),
			looks: []look{{0, reading(live, blockedAt(waitTS(-60)), blockedAt(""))}},
			sleep: 10 * s},
		{name: "since keeps what is later", opts: since(-61),
			looks:  []look{{0, reading(live, blockedAt(waitTS(-60)))}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "without since an undated item wakes", opts: defaults,
			looks:  []look{{0, reading(live, blockedAt(""))}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "the second of the reading is not over", opts: defaults,
			looks: []look{{400 * time.Millisecond, reading(finished, blockedAt(waitTS(0)))}},
			sleep: 600 * time.Millisecond},
		{name: "a run appears within the grace", opts: defaults,
			looks: []look{{0, reading(finished)}, {10 * s, reading(waitRun("r2", project.RunLive))}},
			sleep: 10 * s},
		{name: "a run comes and goes between two readings", opts: defaults,
			looks:  []look{{0, reading(finished)}, {10 * s, reading(waitRun("r2", project.RunStopped))}},
			reason: project.WaitRunEnded, exit: project.WaitExitEnded},
		{name: "the old run's death waits for the new run", opts: defaults,
			looks: []look{{0, reading(died, diedItem)}}, sleep: 10 * s},
		{name: "no new run: the old death is told", opts: defaults,
			looks:  []look{{0, reading(died, diedItem)}, {15 * s, reading(died, diedItem)}},
			reason: project.WaitAttention, exit: project.WaitExitAttention, items: 1},
		{name: "never ran, within the grace", opts: defaults,
			looks: []look{{0, reading(nil)}}, sleep: 10 * s},
		{name: "never ran", opts: defaults,
			looks: []look{{0, reading(nil)}, {15 * s, reading(nil)}}, err: project.ErrNeverRan},
		{name: "never readable", opts: defaults,
			looks: []look{{0, nil}, {15 * s, nil}}, err: project.ErrNeverRan},
		{name: "readable only after the grace began: the old run is not a new one", opts: defaults,
			looks: []look{{0, nil}, {10 * s, reading(finished)}}, sleep: 5 * s},
		{name: "timeout", opts: timeout(25 * s),
			looks:  []look{{0, reading(live)}, {20 * s, reading(live)}, {25 * s, reading(live)}},
			reason: project.WaitTimeout, exit: project.WaitExitTimeout},
		{name: "timeout under the interval", opts: timeout(3 * s),
			looks: []look{{0, reading(live)}}, sleep: 3 * s},
		{name: "timeout under the grace", opts: timeout(3 * s),
			looks:  []look{{0, reading(finished)}, {3 * s, reading(finished)}},
			reason: project.WaitTimeout, exit: project.WaitExitTimeout},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := project.NewWaiter(c.opts, waitStart)
			for i, l := range c.looks {
				res, sleep, err := w.Look(l.reading, waitStart.Add(l.at))
				if i < len(c.looks)-1 {
					if res != nil || err != nil {
						t.Fatalf("look %d ended the wait: %+v, %v", i, res, err)
					}
					continue
				}
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, want %v", err, c.err)
				}
				if c.reason == "" {
					if res != nil || sleep != c.sleep {
						t.Fatalf("result %+v, sleep %v; want to keep waiting %v", res, sleep, c.sleep)
					}
					return
				}
				if res == nil {
					t.Fatalf("keeps waiting (%v), want %s", sleep, c.reason)
				}
				if res.Reason != c.reason || res.Exit != c.exit || len(res.NeedsAttention.Items) != c.items {
					t.Errorf("result = %s, exit %d, %d items; want %s, %d, %d",
						res.Reason, res.Exit, len(res.NeedsAttention.Items), c.reason, c.exit, c.items)
				}
			}
		})
	}
}

// Calling wait again with --since the last "at" must neither repeat an item nor
// lose one written later in the second of the first reading.
func TestWaiterAtIsTheNextSince(t *testing.T) {
	opts := project.WaitOptions{Interval: time.Second}
	run := waitRun("r1", project.RunLive)
	look := func(since string, at time.Duration, items ...project.AttentionItem) *project.WaitResult {
		o := opts
		if since != "" {
			o.Since, _ = project.ParseTS(since)
		}
		res, _, err := project.NewWaiter(o, waitStart.Add(at)).Look(
			&project.WaitReading{Run: run, Attention: items}, waitStart.Add(at))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	old := blockedAt(waitTS(-5))
	first := look("", 200*time.Millisecond, old)
	if first == nil || first.At != waitTS(-1) {
		t.Fatalf("first = %+v, want at %s", first, waitTS(-1))
	}
	if again := look(first.At, 300*time.Millisecond, old); again != nil {
		t.Errorf("the same item woke twice: %+v", again)
	}
	// Written after the first reading, within its second.
	late := project.AttentionItem{TaskID: "T2", Reason: project.AttentionQuestion, Since: waitTS(0)}
	next := look(first.At, time.Second, old, late)
	if next == nil || len(next.NeedsAttention.Items) != 1 || next.NeedsAttention.Items[0].TaskID != "T2" {
		t.Errorf("next = %+v, want only T2", next)
	}
}

// OpenToWatch opens only what Open would leave as it is.
func TestOpenToWatchWritesNothing(t *testing.T) {
	ctx := context.Background()
	setUp := func(t *testing.T) (config.Paths, config.Config, string) {
		t.Helper()
		paths, err := config.ResolvePaths(t.TempDir(), "p", "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := config.Load(paths.ConfigYAML, paths.Root)
		if err != nil {
			t.Fatal(err)
		}
		return paths, res.Config, paths.SQLitePath(res.Config)
	}
	create := func(t *testing.T, path, pragma string) []byte {
		t.Helper()
		db, _, err := state.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if pragma != "" {
			setUserVersion(t, path, pragma)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("no database", func(t *testing.T) {
		paths, cfg, path := setUp(t)
		if _, err := project.OpenToWatch(ctx, paths, cfg); !errors.Is(err, project.ErrNoDatabase) {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the state folder was made: %v", err)
		}
	})
	t.Run("older schema", func(t *testing.T) {
		paths, cfg, path := setUp(t)
		before := create(t, path, "17")
		if _, err := project.OpenToWatch(ctx, paths, cfg); err == nil {
			t.Fatal("an older database was opened, which migrates it")
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Error("the database changed")
		}
	})
	t.Run("read-only file", func(t *testing.T) {
		paths, cfg, path := setUp(t)
		create(t, path, "")
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		p, err := project.OpenToWatch(ctx, paths, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		if _, err := project.ReadRun(ctx, p.Backend, paths.StateDir()); err != nil {
			t.Fatal(err)
		}
	})
}

// setUserVersion makes the database at path read as one of another version.
func setUserVersion(t *testing.T, path, version string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = " + version); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
