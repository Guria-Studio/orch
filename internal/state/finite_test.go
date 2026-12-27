package state

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
)

// A number that cannot be written down is refused, whoever sent it; the row
// and its tokens stay, marked estimated.
func TestSpendRefusesNumbersThatAreNotFinite(t *testing.T) {
	b := newBackend(t)
	ctx := context.Background()
	for i, v := range []float64{math.Inf(1), math.Inf(-1), math.NaN(), 1e308} {
		s := Spend{TS: FormatTS(time.Unix(int64(i), 0)), TaskID: "T1", Backend: "codex", TokensIn: 7, CostUSD: v, DurationS: v}
		if err := b.RecordSpend(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := b.AllSpend(ctx, time.Time{})
	if err != nil || len(rows) != 4 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, r := range rows {
		if r.CostUSD != 0 || r.DurationS != 0 || r.TokensIn != 7 || !r.Estimated {
			t.Errorf("%+v", r)
		}
	}
}

// An opinion that cannot be serialised is dropped; the event is not.
func TestEventSurvivesAnOpinionThatCannotBeSerialised(t *testing.T) {
	b := newBackend(t)
	ctx := context.Background()
	extra := map[string]any{"reason": "a finding", "judge": &contract.JudgeOpinion{CostUSD: math.Inf(1)}}
	err := b.AppendEvent(ctx, "r1", Event{TS: FormatTS(time.Unix(1, 0)), TaskID: "T1", EventType: "verify_failed", Extra: extra})
	if err != nil {
		t.Fatal(err)
	}
	events, err := b.Events(ctx, "T1", 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("%d events, %v", len(events), err)
	}
	if got, _ := json.Marshal(events[0].Extra); string(got) != `{"reason":"a finding"}` {
		t.Errorf("extra %s", got)
	}
	if _, ok := extra["judge"]; !ok {
		t.Error("the caller's map was changed")
	}
}
