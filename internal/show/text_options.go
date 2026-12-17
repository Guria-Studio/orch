package show

import (
	"encoding/json"
	"fmt"
	"strings"
)

// textOptions is an Options component as text: the question and its
// numbered choices.
func textOptions(s Shown) string {
	var d OptionsData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		return "Shown the options."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Asked the operator: %s", d.Question)
	for _, c := range d.Choices {
		fmt.Fprintf(&b, "\n%s. %s", c.ID, c.Label)
	}
	return b.String()
}

// OptionsResult is the tool's result for an Options component that ended:
// the outcome on the first line ("chosen: <label>", "dismissed",
// "cancelled" or "timed_out"), then a sentence the agent can act on.
func OptionsResult(d OptionsData, r Result) string {
	switch r.Outcome {
	case OutcomeChosen:
		label := r.Choice
		for _, c := range d.Choices {
			if c.ID == r.Choice {
				label = c.Label
			}
		}
		return fmt.Sprintf("chosen: %s\nThe operator chose this answer to %q; go on with it.", label, d.Question)
	case OutcomeDismissed:
		return "dismissed\nThe operator chose none of these answers. Ask them in words what they want instead."
	case OutcomeTimedOut:
		return fmt.Sprintf("timed_out\nThe operator did not answer within %d minutes. Do not assume an answer: ask again later, or in words.", int(WaitTimeout.Minutes()))
	default:
		return "cancelled\nThe question was not answered: the turn or the conversation ended first. Do not assume an answer."
	}
}
