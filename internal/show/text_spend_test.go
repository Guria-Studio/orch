package show

import (
	"encoding/json"
	"strings"
	"testing"
)

func spendShown(t *testing.T, d SpendData) Shown {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return Shown{Component: Spend, V: Version, Source: SourceOrch, Data: raw}
}

func TestTextSpendNamesThePeriodTotalsAndDays(t *testing.T) {
	text := Text(spendShown(t, SpendData{
		Days: 3, From: "2026-12-15", To: "2026-12-17",
		Totals: map[string]float64{"claude": 1.75, "codex": 0.3},
		Daily: []SpendDay{
			{Day: "2026-12-15", ByBackend: map[string]float64{"claude": 0.75, "codex": 0.1}},
			{Day: "2026-12-16", ByBackend: map[string]float64{}},
			{Day: "2026-12-17", ByBackend: map[string]float64{"claude": 1, "codex": 0.2}},
		},
	}))
	for _, want := range []string{
		"last 3 days", "2026-12-15", "2026-12-17", "$2.05",
		"claude $1.75", "codex $0.30",
		"2026-12-15: claude $0.75, codex $0.10",
		"2026-12-16: nothing",
		"2026-12-17: claude $1.00, codex $0.20",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestTextSpendWithNothingRecorded(t *testing.T) {
	text := Text(spendShown(t, SpendData{Days: 14, From: "2026-12-04", To: "2026-12-17", Totals: map[string]float64{}, Daily: []SpendDay{{Day: "2026-12-04", ByBackend: map[string]float64{}}}}))
	if !strings.Contains(text, "No spend recorded in the last 14 days") {
		t.Errorf("text = %q", text)
	}
}
