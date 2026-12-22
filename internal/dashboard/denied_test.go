package dashboard

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// The tool calls a task's CLI refused without asking reach the SPA, so a
// card can say so: until now they were a WARN line in the run's log, and the
// outcome event's permission_denials, which nothing read. Only the latest
// attempt counts: a new dispatch, or an attempt that was refused nothing,
// clears them. A task never refused anything has no field.
func TestTasksCarryTheirPermissionDenials(t *testing.T) {
	denied := func(task, kind, ts string, calls ...any) state.Event {
		e := state.Event{EventType: kind, TaskID: task, Backend: "claude", TS: ts, Extra: map[string]any{"attempt": 1}}
		if len(calls) > 0 {
			e.Extra["permission_denials"] = calls // as the database decodes the JSON: []any
		}
		return e
	}
	s := newReadServer(t, &fakeState{
		tasks: []state.TaskRuntime{
			{ID: "T-1", Status: model.StatusDone},
			{ID: "T-2", Status: model.StatusInProgress},
			{ID: "T-3", Status: model.StatusBlocked},
			{ID: "T-4", Status: model.StatusTodo},
		},
		events: []state.Event{
			{EventType: "dispatch", TaskID: "T-1", TS: "2026-12-20T10:00:00Z"},
			denied("T-1", "success", "2026-12-20T10:05:00Z", "Bash(cd /x && cat a; ls)", "WebFetch"),
			// A later event that is not an attempt's (CI, a comment) keeps them.
			{EventType: "pr_created", TaskID: "T-1", TS: "2026-12-20T10:06:00Z"},
			// Refused on its first attempt, dispatched again: the new attempt has not been refused.
			denied("T-2", "fail", "2026-12-20T10:00:00Z", "Bash(ls)"),
			{EventType: "dispatch", TaskID: "T-2", TS: "2026-12-20T10:01:00Z"},
			// Refused on the first attempt, nothing on the second.
			denied("T-3", "fail", "2026-12-20T09:00:00Z", "Bash(ls)"),
			denied("T-3", "fail", "2026-12-20T09:30:00Z"),
		},
	})
	var got tasksPayload
	decode(t, get(t, s, "/api/tasks"), &got)
	byID := map[string]taskPayload{}
	for _, row := range got.Tasks {
		byID[row.ID] = row
	}
	d := byID["T-1"].PermissionDenials
	if d == nil || d.Backend != "claude" || !slices.Equal(d.Calls, []string{"Bash(cd /x && cat a; ls)", "WebFetch"}) || d.At != "2026-12-20T10:05:00Z" {
		t.Errorf("T-1 permission_denials = %+v, want its attempt's two calls from claude", d)
	}
	for _, id := range []string{"T-2", "T-3", "T-4"} {
		if d := byID[id].PermissionDenials; d != nil {
			t.Errorf("%s permission_denials = %+v, want none", id, d)
		}
	}

	raw := get(t, s, "/api/task/T-4")
	defer func() { _ = raw.Body.Close() }()
	b, err := io.ReadAll(raw.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "permission_denials") {
		t.Errorf("a task never refused anything carries the field: %s", b)
	}
}

// The refused calls are command lines from the operator's machine: a
// client's session (stakeholder, portal) never gets them.
func TestAClientDoesNotSeeThePermissionDenials(t *testing.T) {
	p := taskPayload{ID: "T-1", PermissionDenials: &deniedPayload{Backend: "claude", Calls: []string{"Bash(cat ~/.ssh/config)"}}}
	if got := withoutQuestion(p, true).PermissionDenials; got != nil {
		t.Errorf("client view = %+v, want none", got)
	}
	if got := withoutQuestion(p, false).PermissionDenials; got == nil {
		t.Error("the operator lost the permission denials")
	}
}
