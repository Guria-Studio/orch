package show

import (
	"encoding/json"
	"strings"
	"testing"
)

var abOptions = OptionsData{Question: "Which spec wins?", Choices: []Choice{{ID: "1", Label: "A"}, {ID: "2", Label: "<b>B</b>"}}}

func TestTextOptionsListsTheQuestionAndChoices(t *testing.T) {
	raw, _ := json.Marshal(abOptions)
	text := Text(Shown{Component: Options, Data: raw, Wait: true})
	for _, want := range []string{"Which spec wins?", "1. A", "2. <b>B</b>"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestOptionsResultStartsWithTheOutcome(t *testing.T) {
	for _, c := range []struct {
		r          Result
		first, has string
	}{
		{Result{Outcome: OutcomeChosen, Choice: "2"}, "chosen: <b>B</b>", "chose"},
		{Result{Outcome: OutcomeDismissed}, "dismissed", "in words"},
		{Result{Outcome: OutcomeCancelled}, "cancelled", "not answered"},
		{Result{Outcome: OutcomeTimedOut}, "timed_out", "10 minutes"},
	} {
		got := OptionsResult(abOptions, c.r)
		first, rest, _ := strings.Cut(got, "\n")
		if first != c.first || !strings.Contains(rest, c.has) {
			t.Errorf("%s: result = %q, want first line %q and %q after", c.r.Outcome, got, c.first, c.has)
		}
	}
}
