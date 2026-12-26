package receipt

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

// summaryRun is #456's scenario, written the way the engine writes it: A is
// done with a PR whose CI passed; B passed its agent twice and was rejected
// by the local verify both times (verify_failed, then the terminal fail with
// no failure class); C hit the provider's rate limit, was retried, and
// blocked; D's agent blocked it and exited cleanly, so its outcome event says
// success and only the task's status and note say why.
func summaryRun() *Receipt {
	note, _ := json.Marshal(map[string]string{"author": "claude", "body": "needs a Stripe test key in .env"})
	return summaryRunWith(note)
}

// summaryRunWith is summaryRun with dNotes as D's comments.
func summaryRunWith(dNotes ...json.RawMessage) *Receipt {
	ev := func(typ, task, ts string, extra map[string]any) state.Event {
		return state.Event{RunID: "r", EventType: typ, TaskID: task, Backend: "claude", TS: "2026-09-10T" + ts + "Z", Extra: extra}
	}
	verify := "The task's app did not start. orch's local verify ran `npm start` in your working dir and it failed (exit status 1):"
	events := []state.Event{
		ev("dispatch", "A", "10:00:00", nil),
		ev("dispatch", "B", "10:00:00", nil),
		ev("dispatch", "C", "10:00:00", nil),
		ev("dispatch", "D", "10:00:00", nil),
		ev("fail", "C", "10:05:00", map[string]any{"failure_class": "rate_limit", "reason": "429 Too Many Requests"}),
		ev("retry", "C", "10:06:00", map[string]any{"failure_class": "rate_limit"}),
		ev("success", "B", "10:15:00", nil),
		ev("verify_failed", "B", "10:16:00", map[string]any{"reason": verify}),
		ev("dispatch", "B", "10:17:00", nil),
		ev("dispatch", "C", "10:10:00", nil),
		ev("fail", "C", "10:12:00", map[string]any{"failure_class": "rate_limit", "reason": "429 Too Many Requests"}),
		ev("success", "A", "10:20:00", nil),
		ev("pr_created", "A", "10:21:00", map[string]any{"pr_url": "https://github.com/x/y/pull/7"}),
		ev("success", "D", "10:25:00", nil),
		ev("success", "B", "10:30:00", nil),
		ev("fail", "B", "10:31:00", map[string]any{"failure_class": "", "reason": "local verify still failing after the agent's retries: " + verify}),
		ev("sprint_done", "", "11:00:00", nil),
	}
	tasks := []state.TaskRuntime{
		{ID: "A", Status: model.StatusDone, CIStatus: "success", PRURL: "https://github.com/x/y/pull/7"},
		{ID: "B", Status: model.StatusBlocked, UpdatedAt: "2026-09-10T10:31:00Z"},
		{ID: "C", Status: model.StatusBlocked, UpdatedAt: "2026-09-10T10:12:00Z"},
		{ID: "D", Status: model.StatusBlocked, UpdatedAt: "2026-09-10T10:25:00Z", Comments: dNotes},
	}
	titles := map[string]string{"A": "Login form", "B": "Checkout page", "C": "Search index", "D": "Payments webhook"}
	return Build(events, nil, tasks, titles, pricing.Table{}, "")
}

func TestSummaryGolden(t *testing.T) {
	r := summaryRun()
	if r == nil {
		t.Fatal("no receipt")
	}
	for _, lang := range []string{"en", "es", "pt"} {
		got := r.Summary(lang, false).Text()
		path := filepath.Join("testdata", "summary-"+lang+".txt")
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path) // #nosec G304 -- fixed test path
		if err != nil {
			t.Fatalf("read golden (go test ./internal/receipt -run TestSummaryGolden -update): %v", err)
		}
		if got != string(want) {
			t.Errorf("%s summary differs from %s:\n--- got\n%s--- want\n%s", lang, path, got, want)
		}
	}
}

// The facts the golden pins, asserted by name so a reworded golden cannot
// quietly drop one: each blocked task names its cause and gets the command
// that retries it.
func TestSummaryNamesEachCause(t *testing.T) {
	r := summaryRun()
	if len(r.Done) != 1 || len(r.Blocked) != 3 {
		t.Fatalf("done=%+v blocked=%+v, want A done and B, C, D blocked", r.Done, r.Blocked)
	}
	causes := map[string]string{}
	for _, b := range r.Blocked {
		causes[b.TaskID] = b.Cause + "/" + b.FailureClass
	}
	if causes["B"] != "verify/" || causes["C"] != "failure/rate_limit" || causes["D"] != "agent/" {
		t.Errorf("causes = %v", causes)
	}
	s := r.Summary("en", false)
	if len(s.Actions) != 3 {
		t.Fatalf("actions = %+v, want 3", s.Actions)
	}
	for i, id := range []string{"C", "B", "D"} {
		if want := "orch task set --id " + id + " --status todo && orch run"; s.Actions[i].Command != want {
			t.Errorf("action %d command = %q, want %q", i, s.Actions[i].Command, want)
		}
	}
	if !strings.Contains(s.Actions[1].Text, "verify.app.start") {
		t.Errorf("the verify action should name verify.app.start: %q", s.Actions[1].Text)
	}
}

// With nothing blocked, a PR whose CI passed is the next thing to do — unless
// the project merges on its own.
func TestSummaryMergeAction(t *testing.T) {
	r := &Receipt{RunID: "r", Finished: true, Done: []TaskRef{{TaskID: "A", Title: "Alpha"}}, Blocked: []TaskRef{},
		PRs: []PR{{TaskID: "A", URL: "https://github.com/x/y/pull/7", CIStatus: "success"}}}
	if a := r.Summary("en", false).Actions; len(a) != 1 || !strings.Contains(a[0].Text, "#7") {
		t.Errorf("actions = %+v, want merge #7", a)
	}
	if a := r.Summary("en", true).Actions; len(a) != 0 {
		t.Errorf("auto-merge on: actions = %+v, want none", a)
	}
	if !strings.Contains(r.Summary("xx", true).Text(), "Nothing is waiting on you") {
		t.Error("an unknown language should fall back to English")
	}
}

// #463: a review's rejection is summed up by its structured findings, read
// back from the event as the database returns them, not by the reason's first
// line, which only says a review asked for changes.
func TestSummaryNamesTheReviewFindings(t *testing.T) {
	reason := "orch's local verify had your work reviewed and the review asks for changes. Fix the blocking findings:\n\n## orch review (gemini)"
	var findings []any
	if err := json.Unmarshal([]byte(`[{"severity":"blocking","file":"app.go","line":3,"title":"B is never tested"},{"severity":"blocking","title":"Missing changelog"}]`), &findings); err != nil {
		t.Fatal(err)
	}
	ev := func(typ, ts string, extra map[string]any) state.Event {
		return state.Event{RunID: "r", EventType: typ, TaskID: "B", Backend: "claude", TS: "2026-09-10T" + ts + "Z", Extra: extra}
	}
	r := Build([]state.Event{
		ev("dispatch", "10:00:00", nil),
		ev("success", "10:10:00", nil),
		ev("verify_failed", "10:11:00", map[string]any{"reason": reason, "sent_back": false, "findings": findings}),
		ev("fail", "10:11:00", map[string]any{"reason": "local verify still failing after the agent's retries: " + reason}),
	}, nil, []state.TaskRuntime{{ID: "B", Status: model.StatusBlocked}}, nil, pricing.Table{}, "r")
	got := r.Summary("en", false).Text()
	if want := "2 review findings: app.go:3 B is never tested; Missing changelog"; !strings.Contains(got, want) {
		t.Errorf("summary = %q, want it to contain %q", got, want)
	}
}

// A reason cut with "…" is not followed by the sentence's own ".".
func TestSummaryCutReasonEndsOnce(t *testing.T) {
	r := &Receipt{RunID: "r", Finished: true, Done: []TaskRef{}, Blocked: []TaskRef{{TaskID: "B", Cause: "verify", Reason: strings.Repeat("long reason ", 30)}}}
	for _, lang := range []string{"en", "es", "pt"} {
		line := r.Summary(lang, false).Lines[1]
		if !strings.HasSuffix(line, "…") || strings.HasSuffix(line, "….") {
			t.Errorf("%s: %q, want it to end on the cut's …", lang, line)
		}
	}
}

// A blocked curation is not in tasks.json, so `orch task set … && orch run`
// cannot retry it: its next action is a fresh `orch knowledge curate` (#452).
func TestSummaryRetriesACurationWithCurate(t *testing.T) {
	r := summaryRun()
	id := "knowledge-curate-20261024-155754"
	r.Blocked[0].TaskID = id
	for _, a := range r.Summary("en", false).Actions {
		if strings.Contains(a.Text, id) {
			if a.Command != "orch knowledge curate" {
				t.Errorf("the curation's command = %q, want orch knowledge curate", a.Command)
			}
			return
		}
	}
	t.Fatalf("no action names %s", id)
}

// The summary goes to the notification channels, so a note the operator wrote
// on the task after it blocked is not its reason.
func TestSummaryReasonIsNotTheOperatorsNote(t *testing.T) {
	r := summaryRunWith(
		json.RawMessage(`{"author":"claude","body":"needs a Stripe test key"}`),
		json.RawMessage(`{"author":"operator","kind":"operator_note","body":"ask Ana for it"}`),
	)
	for _, b := range r.Blocked {
		if b.TaskID == "D" && (b.Cause != "agent" || b.Reason != "needs a Stripe test key") {
			t.Errorf("D = %+v, want the reason its agent gave", b)
		}
	}
}

// A task blocked on its agent's question (orch_ask) is the operator's to
// answer: the summary says so and names `orch task answer`, whose answer
// reaches the next attempt, not a bare retry, whose would not.
func TestSummaryAsksToAnswerAQuestion(t *testing.T) {
	q, _ := json.Marshal(map[string]any{"author": "claude", "body": "Stripe or Paddle?", "options": []string{"Stripe", "Paddle"}, "kind": "agent_question"})
	r := summaryRunWith(q)
	var d TaskRef
	for _, b := range r.Blocked {
		if b.TaskID == "D" {
			d = b
		}
	}
	if d.Cause != "question" || d.Reason != "" {
		t.Fatalf("D = %+v, want cause question and no text: the summary goes to the notification channels", d)
	}
	for _, a := range r.Summary("en", false).Actions {
		if strings.Contains(a.Text, "D") && a.Command == "orch task answer --id D" {
			return
		}
	}
	t.Errorf("no action answers D: %+v", r.Summary("en", false).Actions)
}

// failureClasses is every providers.Failure constant, read from that
// package's source: a list copied here would not grow with the next class.
func failureClasses(t *testing.T) []providers.Failure {
	t.Helper()
	files, err := filepath.Glob("../providers/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []providers.Failure
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.Ident); !ok || typ.Name != "Failure" {
				return true
			}
			for _, v := range spec.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s: a Failure constant that is not a string literal", path)
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, providers.Failure(s))
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatal("no providers.Failure constant found")
	}
	return out
}

func TestSummaryWordsEveryFailureClass(t *testing.T) {
	for _, class := range failureClasses(t) {
		for _, lang := range []string{"en", "es", "pt"} {
			if words[lang]["class."+string(class)] == "" {
				t.Errorf("%s: no words for failure class %q", lang, class)
			}
		}
	}
}

func TestSummarySaysAStoppedServerAndAStuckAgent(t *testing.T) {
	cases := []struct {
		lang  string
		class providers.Failure
		want  string
	}{
		{"en", providers.FailureServerDown, "B stopped: its model server was not available."},
		{"es", providers.FailureServerDown, "B se detuvo: el servidor de su modelo no estaba disponible."},
		{"pt", providers.FailureServerDown, "B parou: o servidor do modelo não estava disponível."},
		{"en", providers.FailureStuck, "B stopped: its agent was stuck and was stopped."},
		{"es", providers.FailureStuck, "B se detuvo: su agente quedó trabado y se lo detuvo."},
		{"pt", providers.FailureStuck, "B parou: o agente travou e foi interrompido."},
	}
	for _, c := range cases {
		r := &Receipt{RunID: "r", Finished: true, Blocked: []TaskRef{{TaskID: "B", Cause: "failure", FailureClass: string(c.class)}}}
		if got := r.Summary(c.lang, false).Text(); !strings.Contains(got, c.want+"\n") {
			t.Errorf("%s %s: summary = %q, want the line %q", c.lang, c.class, got, c.want)
		}
	}
}

// A PR that Accept merged while the run was live is not asked to be merged.
func TestSummarySkipsAMergedPR(t *testing.T) {
	url := "https://github.com/x/y/pull/7"
	note, _ := json.Marshal(map[string]string{"author": "operator", "body": "PR merged: " + url})
	events := []state.Event{
		{RunID: "r", EventType: "success", TaskID: "A", TS: "2026-09-10T10:00:00Z"},
		{RunID: "r", EventType: "pr_created", TaskID: "A", TS: "2026-09-10T10:01:00Z", Extra: map[string]any{"pr_url": url}},
	}
	tasks := []state.TaskRuntime{{ID: "A", Status: model.StatusDone, CIStatus: "success", Comments: []json.RawMessage{note}}}
	r := Build(events, nil, tasks, nil, pricing.Table{}, "r")
	if a := r.Summary("en", false).Actions; len(a) != 0 {
		t.Errorf("actions = %+v, want none", a)
	}
}

// A task accepted while its retry waited is done, not forgotten.
func TestAcceptedDuringARetryWaitCountsAsDone(t *testing.T) {
	ev := func(typ, ts string) state.Event {
		return state.Event{RunID: "r", EventType: typ, TaskID: "A", TS: "2026-09-10T" + ts + "Z"}
	}
	events := []state.Event{ev("dispatch", "10:00:00"), ev("fail", "10:01:00"), ev("retry", "10:01:00"), ev("sprint_done", "10:10:00")}
	tasks := []state.TaskRuntime{{ID: "A", Status: model.StatusDone, UpdatedAt: "2026-09-10T10:05:00Z"}}
	if r := Build(events, nil, tasks, nil, pricing.Table{}, "r"); len(r.Done) != 1 || len(r.Blocked) != 0 {
		t.Errorf("done = %v, blocked = %v; want A done", r.Done, r.Blocked)
	}
}
