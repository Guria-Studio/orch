package state

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestEventFieldsCoverTheClosedSet(t *testing.T) {
	for name := range eventTypes {
		if _, ok := EventFields[name]; !ok {
			t.Errorf("%q is an event type with no entry in EventFields", name)
		}
	}
	for name := range EventFields {
		if !eventTypes[name] {
			t.Errorf("%q has an entry in EventFields and is not an event type", name)
		}
	}
}

func TestUnwrittenEventTypesHaveNoFields(t *testing.T) {
	for name, spec := range EventFields {
		if !spec.Written && len(spec.Fields) > 0 {
			t.Errorf("%q is written by no Go code, yet lists fields %v", name, spec.Fields)
		}
	}
}

// The names F29's contract gives the events a later task writes and reads.
func TestFailureAndHandoverEventFields(t *testing.T) {
	for name, want := range map[string][]string{
		"route_paused":    {"server", "routes", "reason", "since"},
		"route_resumed":   {"server", "routes", "waited_s"},
		"handover_capped": {"from_route", "route", "cause", "count", "after_s"},
		"escalate": {"attempt", "from_route", "to_route", "from_cli_model", "to_cli_model",
			"failure_class", "reason", "cause", "after_s", "doing", "ci_attempts", "pr_url"},
	} {
		spec := EventFields[name]
		if !spec.Written || !slices.Equal(spec.Fields, want) {
			t.Errorf("%s: written %v, fields %v; want written, %v", name, spec.Written, spec.Fields, want)
		}
	}
}

// The page reads testdata/event-fields.json (F26.4.T2). When this fails, copy
// the JSON it prints into the file.
func TestEventFieldsFileMatchesTheTable(t *testing.T) {
	type entry struct {
		Fields  []string `json:"fields"`
		Written bool     `json:"written"`
	}
	all := map[string]entry{}
	for name, spec := range EventFields {
		fields := append([]string{}, spec.Fields...)
		slices.Sort(fields)
		all[name] = entry{Fields: fields, Written: spec.Written}
	}
	want, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	got, err := os.ReadFile("testdata/event-fields.json")
	if err != nil {
		t.Errorf("read the file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("testdata/event-fields.json differs from EventFields; it should hold:\n%s", want)
	}
}
