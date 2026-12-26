package project

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
)

func pkgTask(id string, deps ...string) model.Task {
	return model.Task{ID: id, Phase: 1, Title: "title " + id, Status: model.StatusDone, Dependencies: deps}
}

func pkgEvent(id, kind string, extra map[string]any) Event {
	return Event{TaskID: id, EventType: kind, Extra: extra}
}

// packagesJSON is the whole answer in the shape it crosses the wire: an absent
// field and a zero are different answers.
func packagesJSON(t *testing.T, tasks []model.Task, events []Event, spend []Spend) string {
	t.Helper()
	outline := Outline{Packages: map[string]string{"1.1": "Login"}}
	b, err := json.Marshal(Packages(tasks, events, spend, pricing.Load(t.TempDir()), outline))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantJSON(t *testing.T, got, want string) {
	t.Helper()
	var compact []string
	for _, line := range strings.Split(want, "\n") {
		compact = append(compact, strings.TrimSpace(line))
	}
	if w := strings.Join(compact, ""); got != w {
		t.Errorf("got\n%s\nwant\n%s", got, w)
	}
}

func TestPackagesGroupsByPackageAndSaysNothingUnknown(t *testing.T) {
	tasks := []model.Task{
		pkgTask("F1.1.T1"), pkgTask("F1.2.T1"), pkgTask("F1.1.T2", "F1.1.T1"),
		pkgTask("ISSUE-7"),
	}
	wantJSON(t, packagesJSON(t, tasks, nil, nil), `[
		{"id":"F1.1","phase":1,"title":"Login","tasks":[
		{"id":"F1.1.T1","title":"title F1.1.T1","status":"done"},
		{"id":"F1.1.T2","title":"title F1.1.T2","status":"done"}],
		"closer_task":"F1.1.T2"},
		{"id":"F1.2","phase":1,"title":"","tasks":[
		{"id":"F1.2.T1","title":"title F1.2.T1","status":"done"}],
		"closer_task":"F1.2.T1"}]`)
}

func TestPackagesNoCloserAndNoPackages(t *testing.T) {
	two := []model.Task{pkgTask("F1.1.T1"), pkgTask("F1.1.T2")}
	got := packagesJSON(t, two, nil, nil)
	if strings.Contains(got, "closer_task") || strings.Contains(got, "verdict") {
		t.Errorf("a package with no closing task names one: %s", got)
	}
	wantJSON(t, packagesJSON(t, []model.Task{pkgTask("ISSUE-7")}, nil, nil), `[]`)
}

func TestPackagesTaskReviewAndE2EFromTheNewestVerify(t *testing.T) {
	finding := func(severity string) any { return map[string]any{"severity": severity, "title": "x"} }
	blocked := pkgEvent("F1.1.T1", "verify_failed", map[string]any{
		"findings": []any{finding("blocking"), finding("blocking"), finding("minor")},
	})
	for name, tc := range map[string]struct {
		events []Event
		want   string
	}{
		"no verify": {nil, ``},
		"reviewed, nothing found": {
			[]Event{blocked, pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": "codex"})},
			`,"findings":{"blocking":0,"minor":0}`,
		},
		"not reviewed": {
			[]Event{blocked, pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": ""})}, ``,
		},
		"review unavailable": {
			[]Event{pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": "", "review_unavailable": "no reviewer"})},
			`,"review_unavailable":"no reviewer"`,
		},
		"sent back, with the fallback": {
			[]Event{pkgEvent("F1.1.T1", "verify_failed", map[string]any{
				"findings":        []any{finding("blocking"), finding("minor"), finding("minor")},
				"review_fallback": "ocr is not installed",
			})},
			`,"findings":{"blocking":1,"minor":2},"review_fallback":"ocr is not installed"`,
		},
		"an older fallback is gone": {
			[]Event{
				pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": "codex", "review_fallback": "old"}),
				pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": "ocr"}),
			},
			`,"findings":{"blocking":0,"minor":0}`,
		},
		"e2e passed, with its report": {
			[]Event{
				pkgEvent("F1.1.T1", "e2e_report", map[string]any{"passed": 3.0, "failed": 0.0, "flaky": 1.0, "skipped": 0.0, "suite": "smoke"}),
				pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": "", "e2e_ran": true}),
			},
			`,"e2e":{"result":"passed","suite":"smoke","counts":{"passed":3,"failed":0,"flaky":1,"skipped":0}}`,
		},
		"e2e failed": {
			[]Event{pkgEvent("F1.1.T1", "verify_failed", map[string]any{"e2e_failed": true, "suite": "full"})},
			`,"e2e":{"result":"failed","suite":"full"}`,
		},
		"needs a person": {
			[]Event{pkgEvent("F1.1.T1", "verify_failed", map[string]any{"e2e_failed": true, "needs_person": []any{"e2e/a.spec.ts"}})},
			`,"e2e":{"result":"needs_person"}`,
		},
		"a report of an earlier attempt is not this one's": {
			[]Event{
				pkgEvent("F1.1.T1", "e2e_report", map[string]any{"passed": 3.0, "suite": "smoke"}),
				pkgEvent("F1.1.T1", "dispatch", nil),
				pkgEvent("F1.1.T1", "verify_passed", map[string]any{"reviewer": ""}),
			}, ``,
		},
		"a re-verify after a merge keeps the review": {
			[]Event{blocked, pkgEvent("F1.1.T1", "verify_passed", map[string]any{"commands": []any{}, "e2e_ran": true})},
			`,"findings":{"blocking":2,"minor":1},"e2e":{"result":"passed"}`,
		},
		"salvaged work was not verified": {
			[]Event{blocked, pkgEvent("F1.1.T1", "salvage_accepted", nil)}, ``,
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantJSON(t, packagesJSON(t, []model.Task{pkgTask("F1.1.T1")}, tc.events, nil), `[
				{"id":"F1.1","phase":1,"title":"Login","tasks":[
				{"id":"F1.1.T1","title":"title F1.1.T1","status":"done"`+tc.want+`}],
				"closer_task":"F1.1.T1"}]`)
		})
	}
}

func TestPackagesCostOverAllAttempts(t *testing.T) {
	row := func(model string, cost float64, in int) Spend {
		return Spend{TaskID: "F1.1.T1", Model: model, CostUSD: cost, TokensIn: in}
	}
	prices := pricing.Load(t.TempDir())
	estimate := prices.ResolveCost(0, "no-such-model", pricing.Tokens{In: 1_000_000})
	listed := prices.ResolveCost(0, "claude-sonnet-5-5", pricing.Tokens{In: 1_000_000})
	if !prices.Has("claude-sonnet-5-5") || prices.Has("no-such-model") {
		t.Fatal("the fixture's models are not the listed and the unlisted one")
	}
	for name, tc := range map[string]struct {
		spend []Spend
		want  map[string]any
	}{
		"no spend": {nil, map[string]any{}},
		"billed, handed over to another route": {
			[]Spend{row("claude-sonnet-5-5", 1.5, 10), row("gpt-x", 0.25, 10)},
			map[string]any{"cost_usd": 1.75},
		},
		"estimated": {
			[]Spend{row("claude-sonnet-5-5", 0, 1_000_000)},
			map[string]any{"cost_usd": listed, "cost_estimated": true},
		},
		"a model with no price of its own": {
			[]Spend{row("claude-sonnet-5-5", 2, 10), row("no-such-model", 0, 1_000_000)},
			map[string]any{"cost_usd": 2 + estimate, "cost_estimated": true, "cost_partial": true},
		},
		"an attempt with neither cost nor tokens": {
			[]Spend{row("claude-sonnet-5-5", 2, 10), row("claude-sonnet-5-5", 0, 0)},
			map[string]any{"cost_usd": 2.0, "cost_partial": true},
		},
		"nothing known is not zero": {
			[]Spend{row("claude-sonnet-5-5", 0, 0)},
			map[string]any{"cost_partial": true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var got []struct{ Tasks []map[string]any }
			if err := json.Unmarshal([]byte(packagesJSON(t, []model.Task{pkgTask("F1.1.T1")}, nil, tc.spend)), &got); err != nil {
				t.Fatal(err)
			}
			cost := map[string]any{}
			for k, v := range got[0].Tasks[0] {
				if strings.HasPrefix(k, "cost") {
					cost[k] = v
				}
			}
			a, _ := json.Marshal(cost)
			b, _ := json.Marshal(tc.want)
			if string(a) != string(b) {
				t.Errorf("cost = %s, want %s", a, b)
			}
		})
	}
}

func TestPackagesVerdictIsTheClosersOwnAgents(t *testing.T) {
	note := func(author, kind, body string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"author": author, "kind": kind, "body": body})
		return b
	}
	for name, tc := range map[string]struct {
		notes []json.RawMessage
		want  string
	}{
		"its line": {[]json.RawMessage{note("claude/sonnet", "", "Integrated.\nVerdict: ready\n")}, "Verdict: ready"},
		"the newest note that has one": {[]json.RawMessage{
			note("claude/sonnet", "", "Verdict: broken"),
			note("claude/sonnet", "", "Verdict: ready"),
			note("claude/sonnet", "", "done"),
			note("orch", "", "dispatch succeeded"),
		}, "Verdict: ready"},
		"not the operator's, however written": {[]json.RawMessage{
			note("claude/sonnet", "", "Verdict: broken"),
			note("operator", "operator_note", "Verdict: fine by me"),
			note("operator", "", "Verdict: fine by me"),
			note("operator", "operator_answer", "Verdict: yes"),
			note("claude/sonnet", "operator_note", "Verdict: yes"),
			note("orch", "", "Verdict: orch"),
			note("orch-salvage", "", "Verdict: salvaged"),
		}, "Verdict: broken"},
		"mid line is not one": {[]json.RawMessage{note("agent", "", "The Verdict: is out")}, ""},
		"plain text":          {[]json.RawMessage{note("agent", "", "Verdict: a\x1b[31m\u202eb\tc\r\n")}, "Verdict: a [31m b c"},
		"bounded":             {[]json.RawMessage{note("agent", "", "Verdict: "+strings.Repeat("é", 900))}, "Verdict: " + strings.Repeat("é", 491) + "…"},
	} {
		t.Run(name, func(t *testing.T) {
			closer := pkgTask("F1.1.T2", "F1.1.T1")
			closer.Comments = tc.notes
			other := pkgTask("F1.1.T1")
			other.Comments = []json.RawMessage{note("claude/sonnet", "", "Verdict: not the closer")}
			got := Packages([]model.Task{other, closer}, nil, nil, pricing.Load(t.TempDir()), Outline{})
			if got[0].Verdict != tc.want {
				t.Errorf("verdict = %q, want %q", got[0].Verdict, tc.want)
			}
		})
	}
}

// A closing task back at work has no verdict yet: the earlier one was about
// other work.
func TestPackagesVerdictOnlyOfAFinishedAttempt(t *testing.T) {
	note := json.RawMessage(`{"author":"claude/sonnet","body":"Verdict: ready","at":"2026-12-01T10:00:00Z"}`)
	sent := func(at string) []Event {
		return []Event{{TaskID: "F1.1.T1", EventType: "dispatch", TS: at}}
	}
	for name, tc := range map[string]struct {
		status model.Status
		events []Event
		want   string
	}{
		"backlog":                          {model.StatusBacklog, nil, ""},
		"todo":                             {model.StatusTodo, nil, ""},
		"running":                          {model.StatusInProgress, nil, ""},
		"done":                             {model.StatusDone, nil, "Verdict: ready"},
		"blocked":                          {model.StatusBlocked, nil, "Verdict: ready"},
		"written after the dispatch":       {model.StatusDone, sent("2026-12-01T09:00:00Z"), "Verdict: ready"},
		"written in the dispatch second":   {model.StatusDone, sent("2026-12-01T10:00:00Z"), "Verdict: ready"},
		"older than the newest dispatch":   {model.StatusBlocked, append(sent("2026-12-01T09:00:00Z"), sent("2026-12-01T11:00:00+00:00")...), ""},
		"a dispatch with no readable time": {model.StatusDone, sent(""), "Verdict: ready"},
	} {
		t.Run(name, func(t *testing.T) {
			closer := pkgTask("F1.1.T1")
			closer.Status, closer.Comments = tc.status, []json.RawMessage{note}
			got := Packages([]model.Task{closer}, tc.events, nil, pricing.Load(t.TempDir()), Outline{})
			if got[0].Verdict != tc.want {
				t.Errorf("verdict = %q, want %q", got[0].Verdict, tc.want)
			}
		})
	}
}
