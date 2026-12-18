package project

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// dayLayout is a UTC day as SpendByDay names it.
const dayLayout = "2006-01-02"

// DaySpend is one UTC day of SpendByDay: USD per backend, only the backends
// that spent that day (an empty map for a day nobody did).
type DaySpend struct {
	Day       string
	ByBackend map[string]float64
}

// SpendDays is the project's spend over a period of UTC days, From and To
// inclusive: every day of it in order, empty ones included, and each
// backend's total. Money is rounded to cents per day and backend; a total
// is the sum of its days.
type SpendDays struct {
	From, To string
	Days     []DaySpend
	Totals   map[string]float64
}

// SpendByDay is the project's recorded spend (the database's spend rows)
// over the last days UTC days, today — now's UTC day — included, per day and
// backend: what orch_show's Spend component charts (PRD 004 FR-18). Rows are
// placed by their timestamp read with state.ParseTS, so a row written as
// `+00:00` lands on its UTC day as a `Z` one does.
func (p *Project) SpendByDay(ctx context.Context, days int, now time.Time) (SpendDays, error) {
	if days < 1 {
		return SpendDays{}, fmt.Errorf("spend over %d days: at least 1", days)
	}
	n := now.UTC()
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -(days - 1))
	rows, err := p.Backend.AllSpend(ctx, start)
	if err != nil {
		return SpendDays{}, fmt.Errorf("reading spend: %w", err)
	}
	out := SpendDays{From: start.Format(dayLayout), To: today.Format(dayLayout), Days: make([]DaySpend, days), Totals: map[string]float64{}}
	index := make(map[string]int, days)
	for i := range out.Days {
		day := start.AddDate(0, 0, i).Format(dayLayout)
		out.Days[i] = DaySpend{Day: day, ByBackend: map[string]float64{}}
		index[day] = i
	}
	for _, r := range rows {
		ts, ok := state.ParseTS(r.TS)
		if !ok {
			continue
		}
		i, in := index[ts.UTC().Format(dayLayout)]
		if !in { // before the period, or after today
			continue
		}
		out.Days[i].ByBackend[r.Backend] += r.CostUSD
	}
	for _, d := range out.Days {
		for b, v := range d.ByBackend {
			d.ByBackend[b] = cents(v)
			out.Totals[b] += d.ByBackend[b]
		}
	}
	for b, v := range out.Totals {
		out.Totals[b] = cents(v)
	}
	return out, nil
}

func cents(v float64) float64 { return math.Round(v*100) / 100 }
