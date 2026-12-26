package dashboard

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/project"
)

// The events that belong to a run rather than a task, and escalate.
func TestRunEventsReadForAPerson(t *testing.T) {
	for name, c := range map[string]struct {
		eventType string
		extra     map[string]any
		severity  string
		want      []string
	}{
		"finished": {"run_ended", map[string]any{"reason": "finished", "detail": ""}, "ok", []string{"(finished)"}},
		"stopped": {"run_ended", map[string]any{"reason": "stopped", "detail": "by the operator"}, "warn",
			[]string{"(stopped: by the operator)"}},
		"stuck":  {"run_ended", map[string]any{"reason": "stuck", "detail": "nothing is ready"}, "err", []string{"(stuck: nothing is ready)"}},
		"failed": {"run_ended", map[string]any{"reason": "failed", "detail": "disk full"}, "err", []string{"(failed: disk full)"}},
		"budget pause": {"budget_pause", map[string]any{"reset_at": "2026-09-11T15:00:00Z", "wait_seconds": 60.0}, "warn",
			[]string{"2026-09-11T15:00:00Z"}},
		"budget resumed": {"budget_resumed", map[string]any{"waited_s": 600.0}, "info", []string{"(waited 10m 00s)"}},
		"escalate": {"escalate", map[string]any{"from_route": "claude/haiku", "to_route": "claude/opus"}, "warn",
			[]string{"(claude/haiku -> claude/opus)"}},
	} {
		got := formatEvent(project.Event{EventType: c.eventType, TS: "2026-09-11T10:00:00Z", Extra: c.extra})
		if got.Severity != c.severity {
			t.Errorf("%s: severity = %q, want %q", name, got.Severity, c.severity)
		}
		if strings.Contains(got.Human, " * ") {
			t.Errorf("%s: no icon: %q", name, got.Human)
		}
		for _, w := range c.want {
			if !strings.Contains(got.Human, w) {
				t.Errorf("%s: %q does not say %q", name, got.Human, w)
			}
		}
	}
}

// F29's events: their weight and their line, and an escalate row that says its
// cause reads as one that does not.
func TestFailureAndHandoverEventsReadForAPerson(t *testing.T) {
	for name, c := range map[string]struct {
		eventType string
		extra     map[string]any
		severity  string
		human     string
	}{
		"paused": {"route_paused", map[string]any{"server": "http://127.0.0.1:8080", "reason": "down"}, "warn",
			"[10:00:00] ROUTE T-1 route_paused"},
		"resumed": {"route_resumed", map[string]any{"server": "http://127.0.0.1:8080", "waited_s": 60.0}, "info",
			"[10:00:00] ROUTE T-1 route_resumed"},
		"capped": {"handover_capped", map[string]any{"from_route": "pi/qwen-local", "count": 3.0}, "err",
			"[10:00:00] ESC T-1 handover_capped"},
		"handed over": {"escalate", map[string]any{"from_route": "pi/qwen-local", "to_route": "claude/sonnet", "cause": "stalled", "after_s": 612.0}, "warn",
			"[10:00:00] ESC T-1 escalate (pi/qwen-local -> claude/sonnet)"},
	} {
		got := formatEvent(project.Event{EventType: c.eventType, TaskID: "T-1", TS: "2026-09-11T10:00:00Z", Extra: c.extra})
		if got.Severity != c.severity {
			t.Errorf("%s: severity = %q, want %q", name, got.Severity, c.severity)
		}
		if got.Human != c.human {
			t.Errorf("%s: line = %q, want %q", name, got.Human, c.human)
		}
	}
}
