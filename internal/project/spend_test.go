package project_test

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// spendRows is a backend whose spend is rows as written, timestamps
// included: AllSpend returns those ParseTS places at or after since, as
// the SQLite backend does, without rewriting their spelling.
type spendRows struct {
	state.Backend
	rows []state.Spend
}

func (b spendRows) AllSpend(_ context.Context, since time.Time) ([]state.Spend, error) {
	var out []state.Spend
	for _, s := range b.rows {
		if ts, ok := state.ParseTS(s.TS); ok && !ts.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func spendProject(rows ...state.Spend) *project.Project {
	return project.New(config.Paths{}, config.Config{}, spendRows{rows: rows})
}

var spendNow = time.Date(2026, 12, 17, 15, 30, 0, 0, time.UTC)

func TestSpendByDaySumsPerDayAndBackend(t *testing.T) {
	p := spendProject(
		state.Spend{TS: "2026-12-15T09:00:00Z", Backend: "claude", CostUSD: 0.25},
		state.Spend{TS: "2026-12-15T10:00:00Z", Backend: "claude", CostUSD: 0.5},
		state.Spend{TS: "2026-12-15T11:00:00Z", Backend: "codex", CostUSD: 0.1},
		state.Spend{TS: "2026-12-16T11:00:00Z", Backend: "codex", CostUSD: 0.333},
		state.Spend{TS: "2026-12-17T08:00:00Z", Backend: "claude", CostUSD: 1},
		state.Spend{TS: "2026-12-17T09:00:00Z", Backend: "codex", CostUSD: 0.2},
	)
	got, err := p.SpendByDay(context.Background(), 3, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	want := []project.DaySpend{
		{Day: "2026-12-15", ByBackend: map[string]float64{"claude": 0.75, "codex": 0.1}},
		{Day: "2026-12-16", ByBackend: map[string]float64{"codex": 0.33}},
		{Day: "2026-12-17", ByBackend: map[string]float64{"claude": 1, "codex": 0.2}},
	}
	if !reflect.DeepEqual(got.Days, want) {
		t.Errorf("days = %+v, want %+v", got.Days, want)
	}
	if got.From != "2026-12-15" || got.To != "2026-12-17" {
		t.Errorf("period %s..%s", got.From, got.To)
	}
	if !reflect.DeepEqual(got.Totals, map[string]float64{"claude": 1.75, "codex": 0.63}) {
		t.Errorf("totals = %v", got.Totals)
	}
}

func TestSpendByDaySplitsAtUTCMidnight(t *testing.T) {
	p := spendProject(
		state.Spend{TS: "2026-12-15T23:59:59Z", Backend: "claude", CostUSD: 1},
		state.Spend{TS: "2026-12-16T00:00:00Z", Backend: "claude", CostUSD: 2},
	)
	got, err := p.SpendByDay(context.Background(), 3, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Days[0].ByBackend["claude"] != 1 || got.Days[1].ByBackend["claude"] != 2 {
		t.Errorf("days = %+v, want 1 on the 15th and 2 on the 16th", got.Days)
	}
}

// Python wrote +00:00; such a row still counts, on its UTC day.
func TestSpendByDayReadsAnOffsetTimestamp(t *testing.T) {
	p := spendProject(
		state.Spend{TS: "2026-12-16T10:00:00+00:00", Backend: "claude", CostUSD: 0.5},
		state.Spend{TS: "2026-12-16T23:30:00-02:00", Backend: "claude", CostUSD: 0.25}, // 01:30Z on the 17th
	)
	got, err := p.SpendByDay(context.Background(), 2, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Days[0].ByBackend["claude"] != 0.5 || got.Days[1].ByBackend["claude"] != 0.25 {
		t.Errorf("days = %+v", got.Days)
	}
}

func TestSpendByDayLeavesOutOlderRows(t *testing.T) {
	p := spendProject(
		state.Spend{TS: "2026-12-14T23:59:59Z", Backend: "claude", CostUSD: 9},
		state.Spend{TS: "2026-12-15T00:00:00Z", Backend: "claude", CostUSD: 1},
	)
	got, err := p.SpendByDay(context.Background(), 3, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Totals["claude"] != 1 {
		t.Errorf("totals = %v, want only the row inside the period", got.Totals)
	}
}

func TestSpendByDayHasEveryDayOfThePeriod(t *testing.T) {
	p := spendProject(state.Spend{TS: "2026-12-13T12:00:00Z", Backend: "claude", CostUSD: 1})
	got, err := p.SpendByDay(context.Background(), 7, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 7 || got.Days[0].Day != "2026-12-11" || got.Days[6].Day != "2026-12-17" {
		t.Fatalf("days = %+v, want 7 from the 11th to the 17th", got.Days)
	}
	for _, d := range got.Days {
		if d.ByBackend == nil {
			t.Errorf("%s: by_backend is nil, want an empty map", d.Day)
		}
	}
	if len(got.Days[1].ByBackend) != 0 || got.Days[2].ByBackend["claude"] != 1 {
		t.Errorf("days = %+v", got.Days)
	}
}

func TestSpendByDayTotalsAreTheSumOfTheDays(t *testing.T) {
	var rows []state.Spend
	for i := range 40 {
		rows = append(rows, state.Spend{TS: spendNow.Add(-time.Duration(i) * 7 * time.Hour).Format(time.RFC3339), Backend: []string{"claude", "codex", "gemini"}[i%3], CostUSD: 0.137 * float64(i+1)})
	}
	got, err := spendProject(rows...).SpendByDay(context.Background(), 14, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string]float64{}
	for _, d := range got.Days {
		for b, v := range d.ByBackend {
			sums[b] += v
		}
	}
	for b, v := range got.Totals {
		if math.Abs(sums[b]-v) > 1e-9 {
			t.Errorf("%s: total %v, days sum to %v", b, v, sums[b])
		}
	}
	if len(got.Totals) != 3 {
		t.Errorf("totals = %v, want three backends", got.Totals)
	}
}

// Through the real database: what RecordSpend wrote is what SpendByDay sums.
func TestSpendByDayReadsTheSpendTable(t *testing.T) {
	ctx := context.Background()
	p, backend := openTransitionProject(t, "todo")
	for _, s := range []state.Spend{
		{TS: "2026-12-16T10:00:00Z", TaskID: "T-1", Backend: "claude", Model: "m", CostUSD: 0.4, Attempt: 1},
		{TS: "2026-12-17T10:00:00Z", TaskID: "T-1", Backend: "claude", Model: "m", CostUSD: 0.6, Attempt: 2},
	} {
		if err := backend.RecordSpend(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := p.SpendByDay(ctx, 14, spendNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 14 || got.Totals["claude"] != 1 {
		t.Errorf("%d days, totals %v", len(got.Days), got.Totals)
	}
}
