package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// progressBuilds counts the reads a reporter makes and hands back what the
// test says the project looks like, so a report that was not due can be
// asserted by the read it did not make (review checklist rule 25).
type progressBuilds struct {
	calls []time.Time
	clock func() time.Time
	next  notify.Progress
	err   error
}

func (b *progressBuilds) build(context.Context, time.Time) (notify.Progress, error) {
	b.calls = append(b.calls, b.clock())
	return b.next, b.err
}

func newTestReporter(settings config.ProgressReport, clock func() time.Time) (*ProgressReporter, *progressBuilds, *recordingNotifier, *bytes.Buffer) {
	builds := &progressBuilds{clock: clock, next: notify.Progress{Done: 1, Total: 3}}
	n := &recordingNotifier{}
	out := &bytes.Buffer{}
	return &ProgressReporter{Settings: settings, Build: builds.build, Notify: n, Out: out}, builds, n, out
}

// A heartbeat every every_min minutes, counted from the start, the same text
// to the channel and to the run's output — and nothing read in between.
func TestProgressReporterIsAHeartbeat(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, builds, n, out := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 3}, func() time.Time { return now })

	sentAt := map[time.Duration]int{}
	for m := time.Duration(0); m <= 9*time.Minute; m += 30 * time.Second {
		now = start.Add(m)
		p.Check(ctx, now)
		sentAt[m] = len(n.progressList())
	}
	if got := len(n.progressList()); got != 3 {
		t.Fatalf("sent %d reports in nine minutes at every_min 3, want 3", got)
	}
	if sentAt[3*time.Minute-30*time.Second] != 0 || sentAt[3*time.Minute] != 1 || sentAt[6*time.Minute] != 2 || sentAt[9*time.Minute] != 3 {
		t.Errorf("reports went out at the wrong minutes: %v", sentAt)
	}
	if len(builds.calls) != 3 {
		t.Errorf("read the project %d times, want only the 3 reports that were due", len(builds.calls))
	}
	want := notify.ProgressText(builds.next)
	for i, text := range n.progressList() {
		if text != want {
			t.Errorf("report %d = %q, want the same report every time (a heartbeat): %q", i, text, want)
		}
	}
	if got := out.String(); got != strings.Repeat(want, 3) {
		t.Errorf("run output = %q, want the three reports", got)
	}
}

// Off sends nothing, reads nothing and prints nothing.
func TestProgressReporterOffDoesNothing(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, builds, n, out := newTestReporter(config.ProgressReport{EveryMin: 1}, func() time.Time { return now })
	for m := 0; m <= 60; m++ {
		now = start.Add(time.Duration(m) * time.Minute)
		p.Check(context.Background(), now)
	}
	if len(builds.calls) != 0 || len(n.progressList()) != 0 || out.Len() != 0 {
		t.Errorf("off: %d reads, %d sends, output %q; want none", len(builds.calls), len(n.progressList()), out.String())
	}
}

// only_on_change skips a report identical to the last one sent, and sends
// the first and any that differs.
func TestProgressReporterOnlyOnChange(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, builds, n, _ := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 1, OnlyOnChange: true}, func() time.Time { return now })
	step := func(m int, done int, want int) {
		t.Helper()
		builds.next = notify.Progress{Done: done, Total: 3, ETA: time.Duration(m) * time.Minute, HasETA: true}
		now = start.Add(time.Duration(m) * time.Minute)
		p.Check(context.Background(), now)
		if got := len(n.progressList()); got != want {
			t.Fatalf("minute %d (done %d): %d reports sent, want %d", m, done, got, want)
		}
	}
	step(0, 1, 0) // the interval starts
	step(1, 1, 1) // the first report
	step(2, 1, 1) // nothing changed but the ETA
	step(3, 2, 2) // a task finished
	step(4, 2, 2)
}

// A report that cannot be built is logged and skipped; the next one is due
// an interval later, not on the very next tick.
func TestProgressReporterBuildFailureIsSilent(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, builds, n, out := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 1}, func() time.Time { return now })
	builds.err = errors.New("database is locked")
	for s := 0; s <= 90; s += 10 {
		now = start.Add(time.Duration(s) * time.Second)
		p.Check(context.Background(), now)
	}
	if len(builds.calls) != 1 || len(n.progressList()) != 0 || out.Len() != 0 {
		t.Errorf("%d reads, %d sends, output %q; want one failed read and nothing sent", len(builds.calls), len(n.progressList()), out.String())
	}
}

// writeProgressConfig writes config.yaml with notifications.progress and
// moves its modification time to at, so a rewrite inside one filesystem tick
// is still seen as a change.
func writeProgressConfig(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// `orch notify progress off` writes config.yaml; the reporter follows it
// without a restart, and a file broken mid-edit keeps the value it had.
func TestProgressReporterFollowsConfigYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	mtime := time.Now().Add(-time.Hour)
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: true\n    every_min: 1\n", mtime)

	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, _, n, _ := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 1}, func() time.Time { return now })
	p.Reload = reloadProgress(path, dir)
	at := func(m int) {
		now = start.Add(time.Duration(m) * time.Minute)
		p.Check(context.Background(), now)
	}

	at(0)
	at(1)
	if got := len(n.progressList()); got != 1 {
		t.Fatalf("on: %d reports after a minute, want 1", got)
	}
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: true\n    every_min: [oops\n", mtime.Add(time.Minute))
	at(2)
	if got := len(n.progressList()); got != 2 {
		t.Fatalf("a broken config.yaml changed the reporter: %d reports, want 2", got)
	}
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: false\n", mtime.Add(2*time.Minute))
	for m := 3; m <= 10; m++ {
		at(m)
	}
	if got := len(n.progressList()); got != 2 {
		t.Errorf("turned off in config.yaml, yet %d reports went out, want still 2", got)
	}
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: true\n    every_min: 2\n", mtime.Add(3*time.Minute))
	at(11) // on again: the interval starts now
	at(12)
	if got := len(n.progressList()); got != 2 {
		t.Errorf("every_min 2 sent a report a minute after it was turned on: %d reports, want 2", got)
	}
	at(13)
	if got := len(n.progressList()); got != 3 {
		t.Errorf("on again with every_min 2: %d reports, want 3", got)
	}
}

// A save that is not atomic leaves config.yaml empty, or missing, for a
// moment. That is not an answer: the report goes on, on its own interval.
func TestProgressReporterIgnoresAnEmptyOrMissingConfig(t *testing.T) {
	const on = "notifications:\n  progress:\n    enabled: true\n    every_min: 2\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	mtime := time.Now().Add(-time.Hour)
	writeProgressConfig(t, path, on, mtime)
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, _, n, _ := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 2, Asked: true}, func() time.Time { return now })
	p.Reload = reloadProgress(path, dir)
	at := func(m, want int) {
		t.Helper()
		now = start.Add(time.Duration(m) * time.Minute)
		p.Check(context.Background(), now)
		if got := len(n.progressList()); got != want {
			t.Fatalf("minute %d: %d reports, want %d", m, got, want)
		}
	}
	at(0, 0)
	writeProgressConfig(t, path, "", mtime.Add(time.Minute))
	at(1, 0)
	writeProgressConfig(t, path, on, mtime.Add(2*time.Minute))
	at(2, 1)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	at(3, 1)
	at(4, 2)
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: false\n", mtime.Add(3*time.Minute))
	at(6, 2)
}

// With only_on_change, a report no channel took is not the last one sent: it
// goes again at the next interval.
func TestProgressReporterOnlyOnChangeRetriesARefusedReport(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := start
	p, _, n, _ := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 1, OnlyOnChange: true}, func() time.Time { return now })
	for m, step := range []struct {
		refuses bool
		want    int
	}{{false, 0}, {true, 1}, {false, 2}, {false, 2}} {
		n.refuses = step.refuses
		now = start.Add(time.Duration(m) * time.Minute)
		p.Check(context.Background(), now)
		if got := len(n.progressList()); got != step.want {
			t.Fatalf("minute %d: %d reports tried, want %d", m, got, step.want)
		}
	}
}

// progressRunFixture is a run that lasts ten minutes of the loop's clock: one
// task waiting on CI that goes green after that, as the stall test's.
func progressRunFixture(t *testing.T) *runnerFixture {
	t.Helper()
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1}},
		nil, SchedulerOptions{})
	v := &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}}
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{Provider: v, Backend: ci, PollInterval: time.Minute}
	start := f.r.now()
	sleep := f.r.sleep
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if f.r.now().Sub(start) > 10*time.Minute {
			v.mu.Lock()
			v.status[url] = vcs.CISuccess
			v.mu.Unlock()
		}
	}
	return f
}

// A run with the report off sends nothing to the channel and prints nothing,
// over a run long enough for several reports (#625's acceptance criterion).
func TestARunWithTheProgressReportOffSendsNothing(t *testing.T) {
	f := progressRunFixture(t)
	n := &recordingNotifier{}
	f.s.Notify = n
	p, builds, _, out := newTestReporter(config.ProgressReport{EveryMin: 1}, f.r.now)
	p.Notify = n
	f.r.Progress = p

	if code := f.runWithin(t, 60*time.Second); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if len(builds.calls) != 0 || len(n.progressList()) != 0 || out.Len() != 0 {
		t.Errorf("off: %d reads, %d sends, output %q; want none", len(builds.calls), len(n.progressList()), out.String())
	}
}

// The same run with the report on sends one a minute — and once it is turned
// off in config.yaml mid-run, no more: the live toggle (#625).
func TestTurningTheProgressReportOffStopsALiveRun(t *testing.T) {
	f := progressRunFixture(t)
	n := &recordingNotifier{}
	f.s.Notify = n
	p, builds, _, _ := newTestReporter(config.ProgressReport{Enabled: true, EveryMin: 1}, f.r.now)
	p.Notify = n
	f.r.Progress = p

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	mtime := time.Now().Add(-time.Hour)
	writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: true\n    every_min: 1\n", mtime)
	p.Reload = reloadProgress(path, dir)

	start := f.r.now()
	offAt := start.Add(4*time.Minute + 30*time.Second)
	turnedOff := false
	sleep := f.r.sleep
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if !turnedOff && !f.r.now().Before(offAt) {
			turnedOff = true
			writeProgressConfig(t, path, "notifications:\n  progress:\n    enabled: false\n", mtime.Add(time.Minute))
		}
	}

	if code := f.runWithin(t, 60*time.Second); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !turnedOff {
		t.Fatal("the run ended before the switch was turned off; the fixture is too short")
	}
	if got := len(n.progressList()); got != 4 {
		t.Errorf("sent %d reports, want 4: one a minute until it was turned off at 4m30s", got)
	}
	for _, at := range builds.calls {
		if at.After(offAt) {
			t.Errorf("a report was built at %v, after the switch was turned off at %v", at.Sub(start), offAt.Sub(start))
		}
	}
}

func TestProgressBudget(t *testing.T) {
	got := progressBudget(map[string]budget.ProviderSnapshot{
		"gemini": {TokenBudget: 100000, ThresholdPct: 80, TokensUsed: 90000, Capped: true},
		"claude": {TokenBudget: 100000, ThresholdPct: 80, TokensUsed: 40000},
		"codex":  {TokenBudget: 0, ThresholdPct: 80},
		// `source: provider` with a fresh report: the plan's window decides,
		// and the token count beside it is only for reading.
		"opencode": {TokenBudget: 100000, ThresholdPct: 80, TokensUsed: 1000, UsagePct: 60,
			Source: budget.SourceProvider, ProviderWindows: []budget.ProviderWindow{{Window: "5h", UsedPct: 60}}},
		// The same source before any report: the token window decides.
		"pi": {TokenBudget: 100000, ThresholdPct: 80, TokensUsed: 20000, UsagePct: 20, Source: budget.SourceProvider},
	})
	want := []notify.ProviderBudget{
		{Provider: "claude", PctOfCap: 50},
		{Provider: "gemini", PctOfCap: 112.5, Capped: true},
		{Provider: "opencode", PctOfCap: 75},
		{Provider: "pi", PctOfCap: 25},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("progressBudget = %+v, want %+v (sorted, of the cap, no budget no line)", got, want)
	}
}
