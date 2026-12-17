package show

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/estimate"
)

func estimateShown(t *testing.T, d EstimateData) Shown {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return Shown{Component: Estimate, V: Version, Source: SourceOrch, Data: raw}
}

func TestTextEstimateNamesEveryProviderAndTheConfidence(t *testing.T) {
	text := Text(estimateShown(t, EstimateData{Only: "F2.*", Estimate: estimate.Estimate{
		Tasks: []string{"F2.T1", "F2.T2", "F2.T3"}, CostUSD: 3.5,
		ByBackend: map[string]float64{"claude": 2.25, "codex": 1.25},
		WallS:     5400, CriticalPathS: 3600, Slots: 2,
		PastAttempts: 12, AttemptsPerTask: 1.5, Confidence: "medium",
		Backlog: []string{"F3.T1"},
	}}))
	for _, want := range []string{"3 tasks", "$3.50", "1h30m", "claude $2.25", "codex $1.25", "confidence medium", "12 past attempts", "F3.T1", "F2.*"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "already going") {
		t.Errorf("text says a run is going:\n%s", text)
	}
}

func TestTextEstimateWithNoHistorySaysConfidenceNone(t *testing.T) {
	text := Text(estimateShown(t, EstimateData{Running: true, Estimate: estimate.Estimate{
		Tasks: []string{"A"}, CostUSD: 0.4, ByBackend: map[string]float64{"claude": 0.4}, WallS: 600, Slots: 1, Confidence: "none",
	}}))
	for _, want := range []string{"1 task", "confidence none", "No history yet", "A run is already going"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestTextEstimateWithNothingToRun(t *testing.T) {
	text := Text(estimateShown(t, EstimateData{Estimate: estimate.Estimate{ByBackend: map[string]float64{}, Confidence: "none", Backlog: []string{"B-1"}}}))
	if !strings.Contains(text, "0 tasks") || !strings.Contains(text, "B-1") {
		t.Errorf("text = %q", text)
	}
}
