package receipt

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/state"
)

// TestARunSaysWhatNobodyReviewed (#1002): the done tasks whose last verify had
// no completed review are counted, with the reason most of them share, and
// nothing a provider printed.
func TestARunSaysWhatNobodyReviewed(t *testing.T) {
	ts := 0
	ev := func(typ, task string, extra map[string]any) state.Event {
		ts++
		return state.Event{RunID: "r", EventType: typ, TaskID: task, Backend: "claude",
			TS: "2026-12-10T10:00:" + string(rune('0'+ts/10)) + string(rune('0'+ts%10)) + "Z", Extra: extra}
	}
	passed := func(task, unavailable string) []state.Event {
		extra := map[string]any{"reviewer": "codex"}
		if unavailable != "" {
			extra = map[string]any{"review_unavailable": unavailable}
		}
		return []state.Event{ev("dispatch", task, nil), ev("success", task, nil), ev("verify_passed", task, extra)}
	}
	var events []state.Event
	events = append(events, passed("A", "gemini's review failed twice: gemini failed: secret-looking output")...)
	events = append(events, passed("B", "codex is over its budget window: 250,000 tokens used")...)
	events = append(events, passed("C", "codex is over its budget window: 370,000 tokens used")...)
	events = append(events, passed("D", "")...)
	// E passed unreviewed at first and was reviewed after its CI retry.
	events = append(events, passed("E", "codex is over its budget window: 1")...)
	events = append(events, passed("E", "")...)
	events = append(events, ev("sprint_done", "", nil))

	r := Build(events, nil, nil, nil, pricing.Table{}, "")
	if r == nil || r.Unreviewed == nil || *r.Unreviewed != (Unreviewed{Tasks: 3, Reason: "codex is over its budget window", WithReason: 2}) {
		t.Fatalf("Unreviewed = %+v, want 3 tasks, 2 of them for codex's budget", r.Unreviewed)
	}
	for lang, want := range map[string]string{
		"en": "Not reviewed by a second provider: 3 of 5 done. Most common reason: codex is over its budget window (2).",
		"es": "Sin revisión de un segundo proveedor: 3 de 5 hechas.",
		"pt": "Sem revisão de um segundo provedor: 3 de 5 concluídas.",
	} {
		if got := r.Summary(lang, false).Text(); !strings.Contains(got, want) || strings.Contains(got, "secret") {
			t.Errorf("%s summary = %q, want %q in it", lang, got, want)
		}
	}
	if r := Build(append(passed("A", ""), ev("sprint_done", "", nil)), nil, nil, nil, pricing.Table{}, ""); r.Unreviewed != nil {
		t.Errorf("Unreviewed = %+v with every task reviewed, want nil", r.Unreviewed)
	}
}
