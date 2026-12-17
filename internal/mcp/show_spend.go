package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveSpend reads the project's recorded spend per UTC day and provider
// for a Spend component, show.DefaultSpendDays unless the agent named days
// (PRD 004 FR-18): every day of the period, empty ones included.
func (s *server) resolveSpend(ctx context.Context, in json.RawMessage) (show.Shown, error) {
	var req show.SpendIn
	if err := json.Unmarshal(in, &req); err != nil {
		return show.Shown{}, err
	}
	days := req.Days
	if days == 0 {
		days = show.DefaultSpendDays
	}
	got, err := s.opts.Project.SpendByDay(ctx, days, showNow())
	if err != nil {
		return show.Shown{}, err
	}
	d := show.SpendData{Days: days, From: got.From, To: got.To, Totals: got.Totals, Daily: make([]show.SpendDay, len(got.Days))}
	for i, day := range got.Days {
		d.Daily[i] = show.SpendDay{Day: day.Day, ByBackend: day.ByBackend}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the spend: %w", err)
	}
	return show.Shown{Component: show.Spend, Source: show.SourceOrch, Data: raw}, nil
}
