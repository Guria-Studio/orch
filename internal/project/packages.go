package project

// What each package delivered (F30): its tasks with what their verify, its
// review and E2E, and their spend say, and the closing task's verdict. Only
// what the data says is here: a field with no answer is left out, never zero.

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

// Package is one package of the DAG, F<phase>.<n>.
type Package struct {
	ID    string        `json:"id"`
	Phase int           `json:"phase"`
	Title string        `json:"title"` // "" when no spec heads it
	Tasks []PackageTask `json:"tasks"`
	// CloserTask is the task that closes the package, and Verdict the line
	// starting "Verdict:" its agent wrote: an agent's words, plain text.
	CloserTask string `json:"closer_task,omitempty"`
	Verdict    string `json:"verdict,omitempty"`
}

// PackageTask is one task of a package.
type PackageTask struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Status model.Status `json:"status"`
	// Findings are those of the newest verify that reviewed; nil when it did
	// not, so "none found" and "not read" differ.
	Findings          *PackageFindings `json:"findings,omitempty"`
	ReviewUnavailable string           `json:"review_unavailable,omitempty"`
	ReviewFallback    string           `json:"review_fallback,omitempty"`
	E2E               *PackageE2E      `json:"e2e,omitempty"`
	// CostUSD is every attempt's spend, priced as `orch status` prices it.
	// CostEstimated: part of it comes from pricing.yaml, not a bill.
	// CostPartial: some spend has no price of its own.
	CostUSD       *float64 `json:"cost_usd,omitempty"`
	CostEstimated bool     `json:"cost_estimated,omitempty"`
	CostPartial   bool     `json:"cost_partial,omitempty"`
}

// PackageFindings counts a review's findings.
type PackageFindings struct {
	Blocking int `json:"blocking"`
	Minor    int `json:"minor"`
}

// PackageE2E is what the newest verify says of the task's E2E.
type PackageE2E struct {
	Result string     `json:"result,omitempty"` // passed, failed, needs_person
	Suite  string     `json:"suite,omitempty"`  // smoke, full
	Counts *E2ECounts `json:"counts,omitempty"`
}

// E2ECounts is that attempt's report.
type E2ECounts struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Flaky   int `json:"flaky"`
	Skipped int `json:"skipped"`
}

// verdictMax bounds the verdict line, in characters.
const verdictMax = 500

// Packages lists the packages of hydrated tasks. events is the whole log,
// oldest first, and spend every row: one read of each, however many tasks.
func Packages(tasks []model.Task, events []Event, spend []Spend, prices pricing.Table, outline Outline) []Package {
	byID := make(map[string]model.Task, len(tasks))
	for _, t := range tasks {
		byID[t.ID] = t
	}
	verified := verifiedByTask(events)
	costs := costByTask(spend, prices)
	dispatched := map[string]time.Time{}
	for _, e := range events {
		if at, ok := state.ParseTS(e.TS); ok && e.EventType == "dispatch" && at.After(dispatched[e.TaskID]) {
			dispatched[e.TaskID] = at
		}
	}

	out := []Package{}
	for _, u := range graph.Units(tasks) {
		if u.Package == "" {
			continue
		}
		p := Package{
			ID: "F" + u.Package, Phase: u.Phase, Title: outline.Packages[u.Package],
			Tasks: make([]PackageTask, 0, len(u.Tasks)), CloserTask: u.Closer,
		}
		for _, id := range u.Tasks {
			t := byID[id]
			row := verified[id].task()
			row.ID, row.Title, row.Status = id, t.Title, t.Status
			c := costs[id]
			row.CostUSD, row.CostEstimated, row.CostPartial = c.usd(), c.sum.Estimated > 0, c.partial
			p.Tasks = append(p.Tasks, row)
		}
		// A closer back at work has no verdict: the last one was about other
		// work.
		if c := byID[u.Closer]; c.Status == model.StatusDone || c.Status == model.StatusBlocked {
			p.Verdict = verdictLine(c.Comments, dispatched[u.Closer])
		}
		out = append(out, p)
	}
	return out
}

// taskVerify is what a task's events say about its newest verify. The review
// and the E2E are kept apart: the re-verify after a merge runs no review, so
// the earlier one still stands for the work.
type taskVerify struct {
	review, e2e map[string]any
	// report is the e2e_report of the verify in e2e; pending is one no
	// verify event has claimed yet.
	report, pending map[string]any
}

// reviewless reports a re-verify's pass: the only verify_passed with no
// reviewer key at all.
func reviewless(e Event) bool {
	_, ok := e.Extra["reviewer"]
	return e.EventType == "verify_passed" && !ok
}

func verifiedByTask(events []Event) map[string]taskVerify {
	out := map[string]taskVerify{}
	for _, e := range events {
		v := out[e.TaskID]
		switch e.EventType {
		case "dispatch":
			v.pending = nil
		case "e2e_report":
			v.pending = e.Extra
		case "verify_passed", "verify_failed":
			if !reviewless(e) {
				v.review = e.Extra
			}
			v.e2e = map[string]any{"passed": e.EventType == "verify_passed"}
			for _, k := range []string{"e2e_ran", "e2e_failed", "needs_person", "suite"} {
				v.e2e[k] = e.Extra[k]
			}
			v.report, v.pending = v.pending, nil
		case "salvage_accepted":
			// The work taken is not the one any verify read.
			v = taskVerify{}
		default:
			continue
		}
		out[e.TaskID] = v
	}
	return out
}

func (v taskVerify) task() PackageTask {
	var t PackageTask
	if x := v.review; x != nil {
		t.ReviewUnavailable = plainLine(x["review_unavailable"])
		t.ReviewFallback = plainLine(x["review_fallback"])
		findings, _ := x["findings"].([]any)
		reviewer, _ := x["reviewer"].(string)
		if len(findings) > 0 || reviewer != "" {
			t.Findings = &PackageFindings{}
			for _, f := range findings {
				if m, _ := f.(map[string]any); m["severity"] == "blocking" {
					t.Findings.Blocking++
				} else {
					t.Findings.Minor++
				}
			}
		}
	}
	var e2e PackageE2E
	if x := v.e2e; x != nil {
		needs, _ := x["needs_person"].([]any)
		switch {
		case len(needs) > 0:
			e2e.Result = "needs_person"
		case x["e2e_failed"] == true:
			e2e.Result = "failed"
		case x["e2e_ran"] == true && x["passed"] == true:
			e2e.Result = "passed"
		}
		e2e.Suite, _ = x["suite"].(string)
	}
	if x := v.report; x != nil {
		e2e.Counts = &E2ECounts{
			Passed: count(x["passed"]), Failed: count(x["failed"]),
			Flaky: count(x["flaky"]), Skipped: count(x["skipped"]),
		}
		if suite, _ := x["suite"].(string); suite != "" {
			e2e.Suite = suite
		}
	}
	if e2e != (PackageE2E{}) {
		t.E2E = &e2e
	}
	return t
}

// count reads a number of an event's extra, a float64 once it has been
// through the database.
func count(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

type taskCost struct {
	sum pricing.Sum
	// partial: a row nobody billed has no tokens, or no price of its model's
	// own. known: some row has a bill or tokens.
	partial, known bool
}

func costByTask(spend []state.Spend, prices pricing.Table) map[string]taskCost {
	out := map[string]taskCost{}
	for _, r := range spend {
		c := out[r.TaskID]
		c.sum.Add(prices, r.CostUSD, r.Model, r.Tokens())
		c.known = c.known || r.CostUSD > 0 || r.Tokens() != pricing.Tokens{}
		c.partial = c.partial || unpriced(r, prices)
		out[r.TaskID] = c
	}
	return out
}

// unpriced reports a spend row neither a bill nor the table can put a price
// on: a model with no row of its own, or no tokens to price. A model priced at
// 0 on purpose is priced, tokens or not.
func unpriced(r state.Spend, prices pricing.Table) bool {
	if r.CostUSD > 0 {
		return false
	}
	return !prices.Has(r.Model) ||
		r.Tokens() == pricing.Tokens{} && prices.ForModel(r.Model) != pricing.ModelPrice{}
}

// usd is the task's cost, nil when nothing says what it was.
func (c taskCost) usd() *float64 {
	if !c.known {
		return nil
	}
	total := c.sum.Total()
	return &total
}

// verdictLine is the last line starting "Verdict:" of the newest note an agent
// wrote that has one. A note of the operator, of orch, or of any kind (a
// note to the agent, a question, an answer) is not the closer's report. Any
// other author passes for the closer's agent: nothing in a note says which
// task's agent wrote it, as with every note in orch.
//
// A note older than since, the task's newest dispatch, is of an earlier
// attempt. One with no readable time is kept: the data does not tell.
func verdictLine(comments []json.RawMessage, since time.Time) string {
	for i := len(comments) - 1; i >= 0; i-- {
		var c struct {
			Author, Kind, Body, At string
		}
		if json.Unmarshal(comments[i], &c) != nil || c.Kind != "" || c.Author == OperatorAuthor ||
			c.Author == prompt.EngineAuthor || strings.HasPrefix(c.Author, prompt.EngineAuthor+"-") {
			continue
		}
		lines := strings.Split(c.Body, "\n")
		for n := len(lines) - 1; n >= 0; n-- {
			if strings.HasPrefix(lines[n], "Verdict:") {
				if at, ok := state.ParseTS(c.At); ok && at.Before(since) {
					return ""
				}
				return plainLine(lines[n])
			}
		}
	}
	return ""
}

// plainLine is a string from an event or a note as one bounded line of plain
// text, without control or direction characters.
func plainLine(v any) string {
	s, _ := v.(string)
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s))
	if runes := []rune(s); len(runes) > verdictMax {
		return string(runes[:verdictMax]) + "…"
	}
	return s
}
