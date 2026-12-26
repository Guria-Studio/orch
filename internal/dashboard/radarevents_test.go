package dashboard

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

// The conflict radar's events (#482) read as warnings naming the other task.
func TestRadarEventsReadInTheLog(t *testing.T) {
	for etype, want := range map[string]string{
		"files_overlap":   "[20:00:00] RADAR B files_overlap (with A)",
		"branch_conflict": "[20:00:00] RADAR B branch_conflict (with A)",
	} {
		got := formatEvent(state.Event{EventType: etype, TaskID: "B", TS: "2026-10-22T20:00:00Z",
			Extra: map[string]any{"with": "A", "files": []any{"README.md"}}})
		if got.Human != want || got.Severity != "warn" {
			t.Errorf("%s = %q %q, want %q warn", etype, got.Human, got.Severity, want)
		}
	}
}

// agent_waiting (#524) reads as information with its evidence: the agent is
// working, nothing to act on.
func TestAgentWaitingReadsInTheLog(t *testing.T) {
	got := formatEvent(state.Event{EventType: "agent_waiting", TaskID: "F7.7", TS: "2026-10-22T20:00:00Z",
		Extra: map[string]any{"reason": "downloading data: +163 MB in 1h0m0s", "activity": "download"}})
	if want := "[20:00:00] WATCH F7.7 agent_waiting (downloading data: +163 MB in 1h0m0s)"; got.Human != want || got.Severity != "info" {
		t.Errorf("agent_waiting = %q %q, want %q info", got.Human, got.Severity, want)
	}
}

// A loop reads as a warning with its call. A repeated call that may be ordinary
// work does not, and neither does a loop's end, which had no silence.
func TestLoopsReadInTheLog(t *testing.T) {
	const over = "it no longer repeats the same call: Bash make test"
	for name, tt := range map[string]struct {
		etype, human, severity string
		extra                  map[string]any
	}{
		"a loop": {"agent_looping", "agent_looping (Bash make test)", "warn", map[string]any{"call": "Bash make test"}},
		"a vague one": {"agent_looping", "agent_looping (Edit a.go; may be ordinary work)", "info",
			map[string]any{"call": "Edit a.go", "vague": true}},
		"a loop's end":        {"agent_resumed", "agent_resumed (" + over + ")", "info", map[string]any{"reason": over}},
		"a silence's end":     {"agent_resumed", "agent_resumed (silent 12m 00s)", "info", map[string]any{"silent_s": float64(720)}},
		"an end that is bare": {"agent_resumed", "agent_resumed", "info", nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := formatEvent(state.Event{EventType: tt.etype, TaskID: "B", TS: "2026-10-22T20:00:00Z", Extra: tt.extra})
			if want := "[20:00:00] WATCH B " + tt.human; got.Human != want || got.Severity != tt.severity {
				t.Errorf("got %q %q, want %q %s", got.Human, got.Severity, want, tt.severity)
			}
		})
	}
}

// semantic_collision (#522) reads as a warning with the rule's reason.
func TestSemanticCollisionReadsInTheLog(t *testing.T) {
	got := formatEvent(state.Event{EventType: "semantic_collision", TaskID: "B", TS: "2026-10-22T20:00:00Z",
		Extra: map[string]any{"with": "base", "key": "005", "reason": "migrations: db/005_b.sql adds 005, which main already has as db/005_a.sql"}})
	if want := "[20:00:00] COLLIDE B semantic_collision (migrations: db/005_b.sql adds 005, which main already has as db/005_a.sql)"; got.Human != want || got.Severity != "warn" {
		t.Errorf("semantic_collision = %q %q, want %q warn", got.Human, got.Severity, want)
	}
}
