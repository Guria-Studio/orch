package project

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func TestCurrentHandover(t *testing.T) {
	escalate := func(from, to, cause string) Event {
		extra := map[string]any{"from_route": from, "to_route": to}
		if cause != "" {
			extra["cause"] = cause
		}
		return Event{EventType: "escalate", TS: "2026-12-26T10:00:00Z", Extra: extra}
	}
	// Extra comes back from the database as JSON, so numbers are floats and
	// lists are []any.
	edited := func(fields ...any) Event {
		extra := map[string]any{"source": "cli"}
		if fields != nil {
			extra["fields"] = fields
		}
		return Event{EventType: EventTaskEdited, Extra: extra}
	}
	for name, tc := range map[string]struct {
		events []Event
		want   string // the route it is on, "" for none
	}{
		"none":                         {[]Event{{EventType: "retry"}}, ""},
		"one":                          {[]Event{escalate("small", "big", "attempt")}, "big"},
		"two, the newest wins":         {[]Event{escalate("small", "big", "verify"), escalate("small", "bigger", "ci")}, "bigger"},
		"no cause, written before F29": {[]Event{escalate("small", "big", "")}, ""},
		"from another route":           {[]Event{escalate("other", "big", "attempt")}, ""},
		"another route's after it":     {[]Event{escalate("small", "big", "attempt"), escalate("other", "bigger", "attempt")}, "big"},
		"the model was edited since":   {[]Event{escalate("small", "big", "attempt"), edited("model", "title")}, ""},
		"something else was edited":    {[]Event{escalate("small", "big", "attempt"), edited("title"), edited()}, "big"},
		"handed over after an edit":    {[]Event{edited("model"), escalate("small", "big", "attempt")}, "big"},
	} {
		h, ok := CurrentHandover(model.Task{ID: "T-1", Model: "small"}, tc.events)
		if ok != (tc.want != "") || h.To != tc.want {
			t.Errorf("%s: %+v, %v; want %q", name, h, ok, tc.want)
		}
	}

	full := escalate("small", "big", "ci")
	full.Extra["after_s"], full.Extra["ci_attempts"], full.Extra["pr_url"] = float64(90), float64(2), "https://x/1"
	h, _ := CurrentHandover(model.Task{Model: "small"}, []Event{full})
	want := Handover{From: "small", To: "big", Cause: "ci", At: "2026-12-26T10:00:00Z", AfterS: 90, CIAttempts: 2, PRURL: "https://x/1"}
	if h != want {
		t.Errorf("got %+v, want %+v", h, want)
	}
}
