package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

const (
	at1 = "2026-09-20T11:00:00Z"
	at2 = "2026-09-20T11:30:00Z"
	at3 = "2026-09-20T11:45:00Z"
)

var attentionNow = time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)

// comment is an entry of a task's comments, as state.appendComment writes it.
func comment(kind, body, at string) json.RawMessage {
	fields := map[string]any{"author": "claude", "body": body, "at": at}
	if kind != "" {
		fields["kind"] = kind
	}
	b, err := json.Marshal(fields)
	if err != nil {
		panic(err)
	}
	return b
}

func attentionTask(status model.Status, comments ...json.RawMessage) model.Task {
	return model.Task{ID: "T1", Title: "Login", Status: status, Comments: comments}
}

func eventAt(eventType, at string, extra map[string]any) Event {
	return Event{EventType: eventType, TaskID: "T1", TS: at, Extra: extra}
}

func because(reason string) map[string]any { return map[string]any{"reason": reason} }

func budgetSkip(resetAt string) Event {
	return eventAt("budget_skip", at1, map[string]any{"reset_at": resetAt, "reason": "claude over threshold"})
}

// TestAttentionOfATask is what one task gives: at most one item, the first
// reason that applies.
func TestAttentionOfATask(t *testing.T) {
	const later = "2026-09-20T13:00:00Z"
	waiting := comment("", questionReason("T1"), at1)
	question := comment(state.NoteKindQuestion, "Which region?", at1)
	stalled := eventAt("agent_stalled", at1, because("its log has been silent for 10m0s"))
	looping := eventAt("agent_looping", at1, because("it made the same call 5 times in its last 20: Read a.go"))
	item := func(reason AttentionReason, since, detail string) *AttentionItem {
		return &AttentionItem{TaskID: "T1", Title: "Login", Reason: reason, Since: since, Detail: detail}
	}

	cases := []struct {
		name string
		task model.Task
		ci   string
		last Event
		want *AttentionItem
	}{
		{name: "a question", task: attentionTask(model.StatusBlocked, waiting, question),
			last: eventAt("success", at2, nil), want: item(AttentionQuestion, at1, "")},
		{name: "a question with no readable time", task: attentionTask(model.StatusBlocked, waiting, comment(state.NoteKindQuestion, "Which region?", "")),
			last: eventAt("success", at2, nil), want: item(AttentionQuestion, "", "")},
		{name: "a question somebody wrote after", task: attentionTask(model.StatusBlocked, waiting, question, comment(state.NoteKindOperator, "wait", at2)),
			want: item(AttentionBlocked, at1, questionReason("T1"))},

		{name: "blocked with a reason", task: attentionTask(model.StatusBlocked, comment("", "dispatched", at1), comment("", "tests fail", at2)),
			last: eventAt("fail", at1, because("exit 1")), want: item(AttentionBlocked, at2, "tests fail")},
		{name: "blocked, its reason with no time", task: attentionTask(model.StatusBlocked, comment("", "tests fail", "yesterday")),
			last: eventAt("fail", at1, because("exit 1")), want: item(AttentionBlocked, "", "tests fail")},
		{name: "blocked, its reason with a time that is not text", task: attentionTask(model.StatusBlocked, json.RawMessage(`{"body":"tests fail","at":7}`)),
			want: item(AttentionBlocked, "", "tests fail")},
		{name: "blocked, only the event says why", task: attentionTask(model.StatusBlocked),
			last: eventAt("block", at1, because("spawn failed")), want: item(AttentionBlocked, at1, "spawn failed")},
		{name: "blocked and nothing says why", task: attentionTask(model.StatusBlocked), want: item(AttentionBlocked, "", "")},
		{name: "blocked with a failed CI", task: attentionTask(model.StatusBlocked, comment("", "CI failed", at1)), ci: "failure",
			last: eventAt("ci_blocked", at1, because("CI failed")), want: item(AttentionBlocked, at1, "CI failed")},
		{name: "blocked while its agent is stalled", task: attentionTask(model.StatusBlocked, comment("", "needs a key", at1)),
			last: stalled, want: item(AttentionBlocked, at1, "needs a key")},

		{name: "stalled", task: attentionTask(model.StatusInProgress), last: stalled,
			want: item(AttentionStalled, at1, "its log has been silent for 10m0s")},
		{name: "looping", task: attentionTask(model.StatusInProgress), last: looping,
			want: item(AttentionLooping, at1, "it made the same call 5 times in its last 20: Read a.go")},
		{name: "a repeated call that may be ordinary work", task: attentionTask(model.StatusInProgress),
			last: eventAt("agent_looping", at1, map[string]any{"reason": "it made the same call 5 times in its last 20: Edit a.go", "vague": true})},
		{name: "a repeated call that may be ordinary work, with a failed CI", task: attentionTask(model.StatusInProgress), ci: "failure",
			last: eventAt("agent_looping", at1, map[string]any{"vague": true}), want: item(AttentionCIFailing, "", "")},
		{name: "stalled with a failed CI", task: attentionTask(model.StatusInProgress), ci: "failure", last: stalled,
			want: item(AttentionStalled, at1, "its log has been silent for 10m0s")},
		{name: "a stall that ended", task: attentionTask(model.StatusInProgress), last: eventAt("agent_resumed", at2, nil)},
		{name: "a stall and a new dispatch", task: attentionTask(model.StatusInProgress), last: eventAt("dispatch", at2, nil)},
		{name: "a stalled agent that was swept", task: attentionTask(model.StatusInProgress), last: eventAt("reconciled", at2, because("process is gone"))},
		{name: "a stall of a task back in line", task: attentionTask(model.StatusTodo), last: stalled},
		{name: "silent but working", task: attentionTask(model.StatusInProgress), last: eventAt("agent_waiting", at2, because("computing"))},

		{name: "CI failing", task: attentionTask(model.StatusInProgress, comment("", "CI failed", at1), comment("", "in-progress", at2)), ci: "failure",
			last: eventAt("ci_blocked", at1, because("CI failed")), want: item(AttentionCIFailing, at2, "")},
		{name: "CI failing with no comments", task: attentionTask(model.StatusTodo), ci: "failure",
			last: eventAt("ci_blocked", at1, because("CI failed")), want: item(AttentionCIFailing, "", "")},
		{name: "CI failing and waiting for the budget", task: attentionTask(model.StatusTodo, comment("", "todo", at2)), ci: "failure",
			last: budgetSkip(later), want: item(AttentionCIFailing, at2, "")},
		{name: "CI pending", task: attentionTask(model.StatusInProgress), ci: "pending"},

		{name: "waiting for the budget", task: attentionTask(model.StatusTodo), last: budgetSkip(later),
			want: item(AttentionBudgetWait, at1, "claude over threshold")},
		{name: "a budget window that has reset", task: attentionTask(model.StatusTodo), last: budgetSkip(at2)},
		{name: "running after a budget wait", task: attentionTask(model.StatusInProgress), last: budgetSkip(later)},

		{name: "todo", task: attentionTask(model.StatusTodo)},
		{name: "backlog", task: attentionTask(model.StatusBacklog)},
		{name: "done, whatever its events and its CI say", task: attentionTask(model.StatusDone, waiting, question), ci: "failure", last: stalled},
		{name: "done with a budget wait", task: attentionTask(model.StatusDone), last: budgetSkip(later)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := AttentionInput{
				Tasks: []model.Task{c.task},
				CI:    map[string]string{"T1": c.ci},
				Last:  map[string]Event{"T1": c.last},
				Now:   attentionNow,
			}
			var want []AttentionItem
			if c.want != nil {
				want = []AttentionItem{*c.want}
			}
			if got := Attention(in); !slices.Equal(got, want) {
				t.Errorf("Attention = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAttentionOfARun(t *testing.T) {
	all := []model.Status{model.StatusBacklog, model.StatusTodo, model.StatusInProgress, model.StatusBlocked, model.StatusDone}
	runItem := AttentionItem{Reason: AttentionRunDied, Since: at2}
	cases := []struct {
		name     string
		run      *RunInfo
		statuses []model.Status
		want     bool
	}{
		{"died with a task to do", &RunInfo{State: RunDied, EndedAt: at2}, []model.Status{model.StatusDone, model.StatusTodo}, true},
		{"died with a task in progress", &RunInfo{State: RunDied, EndedAt: at2}, []model.Status{model.StatusInProgress}, true},
		{"died with a task blocked", &RunInfo{State: RunDied, EndedAt: at2}, []model.Status{model.StatusBlocked}, true},
		{"died with every task done", &RunInfo{State: RunDied, EndedAt: at2}, []model.Status{model.StatusDone, model.StatusDone}, false},
		{"died with only the backlog left", &RunInfo{State: RunDied, EndedAt: at2}, []model.Status{model.StatusDone, model.StatusBacklog}, false},
		{"died with no tasks", &RunInfo{State: RunDied, EndedAt: at2}, nil, false},
		{"never ran", nil, all, false},
		{"live", &RunInfo{State: RunLive}, all, false},
		{"finished", &RunInfo{State: RunFinished, EndedAt: at2}, all, false},
		{"stopped", &RunInfo{State: RunStopped, EndedAt: at2}, all, false},
		{"stuck", &RunInfo{State: RunStuck, EndedAt: at2}, all, false},
		{"failed", &RunInfo{State: RunFailed, EndedAt: at2}, all, false},
		{"ended", &RunInfo{State: RunEnded, EndedAt: at2}, all, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := AttentionInput{Run: c.run, Now: attentionNow}
			for i, s := range c.statuses {
				in.Tasks = append(in.Tasks, model.Task{ID: fmt.Sprintf("T%d", i), Status: s})
			}
			var got []AttentionItem
			for _, i := range Attention(in) {
				if i.TaskID == "" {
					got = append(got, i)
				}
			}
			var want []AttentionItem
			if c.want {
				want = []AttentionItem{runItem}
			}
			if !slices.Equal(got, want) {
				t.Errorf("the run's items = %+v, want %+v", got, want)
			}
		})
	}

	died := AttentionInput{Tasks: []model.Task{{ID: "T1", Status: model.StatusTodo}}, Run: &RunInfo{State: RunDied}, Now: attentionNow}
	if got := Attention(died); len(got) != 1 || got[0].Since != "" {
		t.Errorf("a run that died and left no event = %+v, want one item with no since", got)
	}
}

// allReasons is a project with every reason in it, and the order they go in.
func allReasons() (AttentionInput, []string) {
	in := AttentionInput{
		CI: map[string]string{}, Last: map[string]Event{}, Now: attentionNow,
		Run: &RunInfo{State: RunDied, EndedAt: "2026-09-20T09:00:00Z"},
	}
	add := func(id string, status model.Status, last Event, comments ...json.RawMessage) {
		in.Tasks = append(in.Tasks, model.Task{ID: id, Status: status, Comments: comments})
		if last.EventType != "" {
			last.TaskID = id
			in.Last[id] = last
		}
	}
	add("budget", model.StatusTodo, budgetSkip("2026-09-20T13:00:00Z"))
	add("ci", model.StatusTodo, Event{}, comment("", "todo", at3))
	in.CI["ci"] = "failure"
	add("looping", model.StatusInProgress, eventAt("agent_looping", at3, nil))
	add("stalled", model.StatusInProgress, eventAt("agent_stalled", at3, nil))
	add("blocked-undated", model.StatusBlocked, Event{}, comment("", "x", ""))
	add("blocked-old", model.StatusBlocked, Event{}, comment("", "x", at1))
	add("blocked-b", model.StatusBlocked, Event{}, comment("", "x", at2))
	add("blocked-a", model.StatusBlocked, Event{}, comment("", "x", at2))
	// 11:45 UTC in another spelling, which as text sorts after every other.
	add("blocked-new", model.StatusBlocked, Event{}, comment("", "x", "2026-09-20T13:45:00.5+02:00"))
	add("question", model.StatusBlocked, Event{}, comment(state.NoteKindQuestion, "Which region?", at1))
	return in, []string{"", "question", "blocked-new", "blocked-a", "blocked-b", "blocked-old", "blocked-undated",
		"stalled", "looping", "ci", "budget"}
}

func TestAttentionOrder(t *testing.T) {
	in, want := allReasons()
	ids := func(items []AttentionItem) []string {
		var out []string
		for _, i := range items {
			out = append(out, i.TaskID)
		}
		return out
	}

	first := Attention(in)
	if got := ids(first); !slices.Equal(got, want) {
		t.Fatalf("order = %q, want %q", got, want)
	}
	if got := first[2].Since; got != at3 {
		t.Errorf("since = %q, want the one spelling %q", got, at3)
	}
	if again := Attention(in); !reflect.DeepEqual(again, first) {
		t.Errorf("the same input gave another list:\n %+v\n %+v", again, first)
	}
	slices.Reverse(in.Tasks)
	if reversed := Attention(in); !reflect.DeepEqual(reversed, first) {
		t.Errorf("the tasks in another order gave another list:\n %+v\n %+v", reversed, first)
	}
}

// A client compares since to know what is new, so a later sweep, an edit of
// the task or the time passing must not move it, nor change the reason.
func TestAttentionSinceDoesNotMove(t *testing.T) {
	cases := []struct {
		name string
		task model.Task
		ci   string
		last Event
	}{
		{"question", attentionTask(model.StatusBlocked, comment("", questionReason("T1"), at1), comment(state.NoteKindQuestion, "Which region?", at1)), "",
			eventAt("dispatch", at1, nil)},
		{"blocked", attentionTask(model.StatusBlocked, comment("", "tests fail", at1)), "", eventAt("fail", at1, because("tests fail"))},
		{"blocked in tasks.json, with no comment", attentionTask(model.StatusBlocked), "", Event{}},
		{"ci_failing", attentionTask(model.StatusInProgress, comment("", "in-progress", at1)), "failure", eventAt("ci_blocked", at1, because("CI failed"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := AttentionInput{Tasks: []model.Task{c.task}, CI: map[string]string{"T1": c.ci}, Last: map[string]Event{"T1": c.last}, Now: attentionNow}
			before := Attention(in)
			if len(before) != 1 {
				t.Fatalf("Attention = %+v, want one item", before)
			}
			in.Now = attentionNow.Add(48 * time.Hour)
			in.Last = map[string]Event{"T1": eventAt("task_edited", at3, map[string]any{"source": "dashboard"})}
			if after := Attention(in); !slices.Equal(after, before) {
				t.Errorf("after an edit = %+v, want %+v", after, before)
			}
			if len(c.task.Comments) == 0 {
				return // no run has touched it, so none sweeps it
			}
			in.Last = map[string]Event{"T1": eventAt("reconciled", at3, because("process is gone"))}
			if after := Attention(in); !slices.Equal(after, before) {
				t.Errorf("after a sweep = %+v, want %+v", after, before)
			}
		})
	}
}

func TestAttentionDetailIsOneShortLine(t *testing.T) {
	long := "línea uno\r\n\tline two\u2028" + strings.Repeat("ñ", 300)
	in := AttentionInput{Tasks: []model.Task{attentionTask(model.StatusBlocked, comment("", long, at1))}, Now: attentionNow}
	got := Attention(in)
	if len(got) != 1 {
		t.Fatalf("Attention = %+v, want one item", got)
	}
	d := got[0].Detail
	if n := len([]rune(d)); n != 200 {
		t.Errorf("detail is %d characters, want 200", n)
	}
	if !strings.HasPrefix(d, "línea uno line two ññ") || !strings.HasSuffix(d, "ñ…") || strings.ContainsAny(d, "\r\n\t\u2028") {
		t.Errorf("detail = %q, want one line that says it was cut", d)
	}

	exact := strings.Repeat("ñ", 200)
	in.Tasks = []model.Task{attentionTask(model.StatusBlocked, comment("", exact, at1))}
	if got := Attention(in); len(got) != 1 || got[0].Detail != exact {
		t.Errorf("a reason of 200 characters = %+v, want it whole", got)
	}
}

func TestCapAttention(t *testing.T) {
	var many []AttentionItem
	for i := range 60 {
		many = append(many, AttentionItem{TaskID: fmt.Sprintf("T%02d", i), Reason: AttentionBlocked})
	}
	got := CapAttention(many)
	if got.Total != 60 || !slices.Equal(got.Items, many[:50]) {
		t.Errorf("60 items = %d of %d, want the first 50 of 60", len(got.Items), got.Total)
	}

	wire := func(items []AttentionItem) string {
		b, err := json.Marshal(CapAttention(items))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := wire(nil), `{"items":[],"total":0}`; got != want {
		t.Errorf("no items = %s, want %s", got, want)
	}
	if got, want := wire([]AttentionItem{{Reason: AttentionRunDied}}),
		`{"items":[{"task_id":"","title":"","reason":"run_died","since":"","detail":""}],"total":1}`; got != want {
		t.Errorf("one item = %s, want %s", got, want)
	}
}

// attentionOf is what a client receives for a project's tasks, read back from
// its database.
func attentionOf(t *testing.T, b AttentionReader, tasks []model.Task) (NeedsAttention, string) {
	t.Helper()
	ctx := context.Background()
	hydrated, err := Hydrate(ctx, b, tasks)
	if err != nil {
		t.Fatal(err)
	}
	items, err := ReadAttention(ctx, b, hydrated, nil, attentionNow)
	if err != nil {
		t.Fatalf("ReadAttention: %v", err)
	}
	out := CapAttention(items)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return out, string(raw)
}

// The text of a question never leaves the task: not while it is open, not
// after somebody writes over it, not once it is answered.
func TestAttentionNeverQuotesAQuestion(t *testing.T) {
	ctx := context.Background()
	b, _ := runDB(t)
	tasks := []model.Task{{ID: "T1", Title: "Login", Status: model.StatusTodo}}
	if err := b.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	steer := Steer{Backend: b}
	ask := func() { must(Ask(ctx, b, "T1", "Does ACME pay for SSO?", []string{"ACME pays", "we pay"}, "claude")) }

	var reason AttentionReason
	check := func(when string, want AttentionReason) {
		t.Helper()
		got, raw := attentionOf(t, b, tasks)
		for _, secret := range []string{"ACME", "SSO", "we pay"} {
			if strings.Contains(raw, secret) {
				t.Errorf("%s: %q is in %s", when, secret, raw)
			}
		}
		reason = ""
		if len(got.Items) == 1 {
			reason = got.Items[0].Reason
		}
		if len(got.Items) > 1 || reason != want {
			t.Errorf("%s: items = %+v, want one %q", when, got.Items, want)
		}
	}

	ask()
	check("asked", AttentionQuestion)
	must(steer.Note(ctx, "T1", "ACME is thinking about SSO"))
	check("asked, then a note over it", AttentionBlocked)
	ask()
	_, err := steer.Answer(ctx, "T1", "ACME pays")
	must(err)
	check("answered", "")
	must(b.SetTaskCIStatus(ctx, "T1", "failure"))
	check("answered, and its CI failing", AttentionCIFailing)
	must(b.Transition(ctx, "T1", model.StatusInProgress, state.Note{Body: "dispatched"}))
	must(RecordEvent(ctx, b, "T1", "agent_stalled", because("its log has been silent for 10m0s")))
	check("answered, and its agent stalled", AttentionStalled)
}

func TestReadAttention(t *testing.T) {
	ctx := context.Background()
	b, _ := runDB(t)
	tasks := []model.Task{
		{ID: "blocked", Status: model.StatusTodo}, {ID: "ci", Status: model.StatusTodo},
		{ID: "done", Status: model.StatusTodo}, {ID: "stalled", Status: model.StatusTodo},
	}
	if err := b.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	at, _ := ParseTS(at1)
	for id, to := range map[string]model.Status{
		"blocked": model.StatusBlocked, "ci": model.StatusInProgress, "done": model.StatusDone, "stalled": model.StatusInProgress,
	} {
		if err := b.Transition(ctx, id, to, state.Note{Body: "moved " + id, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"ci", "done"} {
		if err := b.SetTaskCIStatus(ctx, id, "failure"); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"done", "stalled"} {
		if err := b.AppendEvent(ctx, "", Event{EventType: "agent_stalled", TaskID: id, TS: at2, Extra: because("silent")}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := attentionOf(t, b, tasks)
	want := []AttentionItem{
		{TaskID: "blocked", Reason: AttentionBlocked, Since: at1, Detail: "moved blocked"},
		{TaskID: "stalled", Reason: AttentionStalled, Since: at2, Detail: "silent"},
		{TaskID: "ci", Reason: AttentionCIFailing, Since: at1},
	}
	if !slices.Equal(got.Items, want) {
		t.Errorf("items = %+v, want %+v", got.Items, want)
	}
}

// fakeAttention records which tasks' events were asked for.
type fakeAttention struct {
	asked           []string
	rowErr, lastErr error
}

func (f *fakeAttention) Tasks(context.Context, state.TaskFilter) ([]TaskRuntime, error) {
	return nil, f.rowErr
}

func (f *fakeAttention) LastEventByTask(_ context.Context, ids []string) (map[string]Event, error) {
	f.asked = ids
	return nil, f.lastErr
}

func (f *fakeAttention) ServerEvents(context.Context, time.Time) ([]Event, error) { return nil, nil }

// A nil list asks LastEventByTask for every task, so a project with nothing
// left must not pass one.
func TestReadAttentionAsksOnlyForTasksThatAreNotDone(t *testing.T) {
	read := func(f *fakeAttention, tasks ...model.Task) error {
		_, err := ReadAttention(context.Background(), f, tasks, nil, attentionNow)
		return err
	}
	done, open := model.Task{ID: "T1", Status: model.StatusDone}, model.Task{ID: "T2", Status: model.StatusTodo}

	f := &fakeAttention{}
	if err := read(f, done, open); err != nil || !slices.Equal(f.asked, []string{"T2"}) {
		t.Errorf("asked for %q (err %v), want T2 only", f.asked, err)
	}
	f = &fakeAttention{}
	if err := read(f, done); err != nil || f.asked == nil || len(f.asked) != 0 {
		t.Errorf("with every task done, asked for %#v (err %v), want an empty list that is not nil", f.asked, err)
	}

	broken := errors.New("disk I/O error")
	if err := read(&fakeAttention{rowErr: broken}, open); !errors.Is(err, broken) {
		t.Errorf("a failed read of the CI states = %v, want %v", err, broken)
	}
	if err := read(&fakeAttention{lastErr: broken}, open); !errors.Is(err, broken) {
		t.Errorf("a failed read of the events = %v, want %v", err, broken)
	}
}

// A server the live run paused is one item, whatever its routes and however
// many tasks wait for it.
// A route_paused of a key that was still wrong names when its pause began.
func TestAttentionKeepsTheTimeAKeyPauseBegan(t *testing.T) {
	event := func(kind, at string, extra map[string]any) Event {
		extra["server"] = "http://a:1"
		return Event{EventType: kind, RunID: "r1", TaskID: "T1", TS: at, Extra: extra}
	}
	const began, again = "2026-12-26T10:00:00Z", "2026-12-26T10:10:00Z"
	got := Attention(AttentionInput{
		Run: &RunInfo{RunID: "r1", StartedAt: began, State: RunLive},
		ServerEvents: []Event{
			event("route_paused", began, map[string]any{"reason": "key"}),
			event("route_resumed", again, map[string]any{}),
			event("route_paused", again, map[string]any{"reason": "key", "since": began}),
		},
	})
	if len(got) != 1 || got[0].Since != began {
		t.Errorf("items = %+v, want one since %s", got, began)
	}
}

func TestAttentionOfAPausedServer(t *testing.T) {
	const server = "http://127.0.0.1:8080"
	paused := func(task, at, reason string) Event {
		return Event{EventType: "route_paused", RunID: "r1", TaskID: task, TS: at, Extra: map[string]any{
			"server": server, "routes": []any{"pi/qwen-local", "pi/devstral"}, "reason": reason,
		}}
	}
	resumed := Event{EventType: "route_resumed", TaskID: "T1", TS: at3, Extra: map[string]any{"server": server}}
	waiting := []model.Task{
		{ID: "T1", Title: "Login", Status: model.StatusTodo},
		{ID: "T2", Title: "Logout", Status: model.StatusTodo},
	}
	live := &RunInfo{RunID: "r1", StartedAt: at1, State: RunLive}
	item := func(words string) []AttentionItem {
		return []AttentionItem{{TaskID: "T1", Title: "Login", Reason: AttentionServerDown, Since: at2,
			Detail: server + words + ": pi/qwen-local, pi/devstral"}}
	}

	cases := []struct {
		name   string
		run    *RunInfo
		events []Event
		want   []AttentionItem
	}{
		{name: "down", run: live, events: []Event{paused("T1", at2, "down")}, want: item(" (down)")},
		{name: "rejects the key", run: live, events: []Event{paused("T1", at2, "key")}, want: item(" (key)")},
		{name: "keeps failing", run: live, events: []Event{paused("T1", at2, "failing")}, want: item(" (failing)")},
		{name: "a reason of a newer orch is not shown", run: live, events: []Event{paused("T1", at2, "melted")}, want: item("")},
		{name: "paused twice keeps its first time", run: live,
			events: []Event{paused("T1", at2, "down"), paused("T2", at3, "down")}, want: item(" (down)")},
		{name: "paused in the second the run started", run: &RunInfo{RunID: "r1", StartedAt: at2, State: RunLive},
			events: []Event{paused("T1", at2, "down")}, want: item(" (down)")},
		{name: "the latest run ended and the writer lives", run: &RunInfo{RunID: "r2", StartedAt: at3, State: RunFinished,
			Others: []LiveRun{{RunID: "r1", StartedAt: at1}}},
			events: []Event{paused("T1", at2, "down")}, want: item(" (down)")},
		{name: "resumed", run: live, events: []Event{paused("T1", at2, "down"), resumed}},
		{name: "a dead run", run: &RunInfo{RunID: "r1", StartedAt: at1, State: RunStopped}, events: []Event{paused("T1", at2, "down")}},
		{name: "no run", events: []Event{paused("T1", at2, "down")}},
		{name: "the writer started before the latest run", run: &RunInfo{RunID: "r2", StartedAt: at3, State: RunLive,
			Others: []LiveRun{{RunID: "r1", StartedAt: at1}}},
			events: []Event{paused("T1", at2, "down")}, want: item(" (down)")},
		{name: "only an agent of the writer lives", run: &RunInfo{RunID: "r2", StartedAt: at1, State: RunFinished, OthersLive: true},
			events: []Event{paused("T1", at2, "down")}},
		{name: "written by a run that is over", run: &RunInfo{RunID: "r2", StartedAt: at3, State: RunLive},
			events: []Event{paused("T1", at2, "down")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Attention(AttentionInput{Tasks: waiting, Run: tc.run, ServerEvents: tc.events, Now: attentionNow})
			if !slices.Equal(got, tc.want) {
				t.Errorf("items = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("two servers", func(t *testing.T) {
		other := paused("T2", at3, "key")
		other.Extra = map[string]any{"server": "http://127.0.0.1:8081", "routes": []any{"pi/other"}, "reason": "key"}
		got := Attention(AttentionInput{Tasks: waiting, Run: live, ServerEvents: []Event{paused("T1", at2, "down"), other}, Now: attentionNow})
		want := append([]AttentionItem{{TaskID: "T2", Title: "Logout", Reason: AttentionServerDown, Since: at3,
			Detail: "http://127.0.0.1:8081 (key): pi/other"}}, item(" (down)")...)
		if !slices.Equal(got, want) {
			t.Errorf("items = %+v, want %+v", got, want)
		}
	})

	t.Run("between a question and a block", func(t *testing.T) {
		tasks := []model.Task{
			{ID: "A", Status: model.StatusBlocked, Comments: []json.RawMessage{comment("", "tests fail", at3)}},
			{ID: "B", Status: model.StatusBlocked, Comments: []json.RawMessage{
				comment("", questionReason("B"), at1), comment(state.NoteKindQuestion, "Which region?", at1)}},
		}
		got := Attention(AttentionInput{Tasks: tasks, Run: live, ServerEvents: []Event{paused("A", at2, "down")}, Now: attentionNow})
		var order []AttentionReason
		for _, i := range got {
			order = append(order, i.Reason)
		}
		if want := []AttentionReason{AttentionQuestion, AttentionServerDown, AttentionBlocked}; !slices.Equal(order, want) {
			t.Errorf("order = %q, want %q", order, want)
		}
	})
}

// The rows come from the database.
func TestReadAttentionReadsThePausedServers(t *testing.T) {
	ctx := context.Background()
	b, _ := runDB(t)
	tasks := []model.Task{{ID: "T1", Title: "Login", Status: model.StatusTodo}}
	if err := b.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	for _, e := range []Event{
		{EventType: "route_paused", TaskID: "T1", TS: at1, Extra: map[string]any{"server": "http://a:1", "routes": []string{"pi/a"}, "reason": "down"}},
		{EventType: "route_paused", TaskID: "T1", TS: at2, Extra: map[string]any{"server": "http://b:1", "routes": []string{"pi/b"}, "reason": "key"}},
		{EventType: "route_resumed", TaskID: "T1", TS: at3, Extra: map[string]any{"server": "http://a:1"}},
	} {
		if err := b.AppendEvent(ctx, "r1", e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadAttention(ctx, b, tasks, &RunInfo{RunID: "r1", StartedAt: at1, State: RunLive}, attentionNow)
	if err != nil {
		t.Fatal(err)
	}
	want := []AttentionItem{{TaskID: "T1", Title: "Login", Reason: AttentionServerDown, Since: at2,
		Detail: "http://b:1 (key): pi/b"}}
	if !slices.Equal(got, want) {
		t.Errorf("items = %+v, want %+v", got, want)
	}
}

// With --task-locks a run that began before the latest one keeps its pause
// while it lives, and loses it when it ends, paused or not.
func TestReadAttentionOfAnOlderRunsPause(t *testing.T) {
	ctx := context.Background()
	b, stateDir := runDB(t)
	tasks := []model.Task{{ID: "T1", Title: "Login", Status: model.StatusTodo}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.Bootstrap(ctx, tasks))
	now := state.FormatTS(time.Now())
	end := func(run string) {
		must(b.AppendEvent(ctx, run, Event{EventType: "run_ended", TS: now, Extra: because("finished")}))
	}
	must(b.StartRun(ctx, "a", "auto"))
	must(b.AppendEvent(ctx, "a", Event{EventType: "route_paused", TaskID: "T1", TS: now,
		Extra: map[string]any{"server": "http://a:1", "routes": []string{"pi/a"}, "reason": "down"}}))
	must(b.StartRun(ctx, "b", "auto"))
	end("b")
	items := func() int {
		got, err := ReadAttention(ctx, b, tasks, readRun(t, b, stateDir), time.Now())
		must(err)
		return len(got)
	}
	if n := items(); n != 1 {
		t.Errorf("with the writer live: %d items, want the server", n)
	}
	end("a")
	if n := items(); n != 0 {
		t.Errorf("with the writer over: %d items, want none", n)
	}
}
