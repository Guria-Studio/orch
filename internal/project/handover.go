package project

import (
	"slices"

	"github.com/Guria-Studio/orch/internal/model"
)

// A task handed over to another route stays there (F29). The record is the
// event log: an `escalate` with a cause, until the task's model is edited.

// Handover is a task's move from the route tasks.json names to another.
type Handover struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Cause string `json:"cause"`
	PRURL string `json:"pr_url,omitempty"`
	At    string `json:"at"`
	// AfterS is the seconds from the dispatch of the attempt that ended it.
	AfterS     int `json:"after_s"`
	CIAttempts int `json:"ci_attempts,omitempty"`
}

// CurrentHandover is the hand-over task is on, over its events oldest first:
// the newest one from the model it names now, unless that model was edited
// after it.
func CurrentHandover(task model.Task, events []Event) (Handover, bool) {
	return newestHandover(events, func(from string) bool { return from == task.Model })
}

// LastHandover is the newest hand-over no edit of the model came after,
// whatever model it left. One whose From is not the task's model says the model
// changed and nobody wrote it down.
func LastHandover(events []Event) (Handover, bool) {
	return newestHandover(events, func(string) bool { return true })
}

func newestHandover(events []Event, from func(string) bool) (Handover, bool) {
	for _, e := range slices.Backward(events) {
		switch e.EventType {
		case EventTaskEdited:
			if editedModel(e.Extra["fields"]) {
				return Handover{}, false
			}
		case "escalate":
			h := Handover{
				From: text(e.Extra["from_route"]), To: text(e.Extra["to_route"]), Cause: text(e.Extra["cause"]),
				PRURL: text(e.Extra["pr_url"]), At: e.TS,
				AfterS: whole(e.Extra["after_s"]), CIAttempts: whole(e.Extra["ci_attempts"]),
			}
			// One with no cause was written before F29 and is never honoured.
			if h.Cause != "" && h.To != "" && from(h.From) {
				return h, true
			}
		}
	}
	return Handover{}, false
}

// TaskHandover is one hand-over of the list a person reads.
type TaskHandover struct {
	Task, From, To, Cause, At string
}

// Handovers is every hand-over of the log, oldest first: the `escalate` events
// with a cause. One with none was written before F29. The open models' list and
// `orch metrics` count from here, so they cannot disagree.
func Handovers(events []Event) []TaskHandover {
	var out []TaskHandover
	for _, e := range events {
		h := TaskHandover{
			Task: e.TaskID, From: text(e.Extra["from_route"]), To: text(e.Extra["to_route"]),
			Cause: text(e.Extra["cause"]), At: e.TS,
		}
		if e.EventType == "escalate" && h.Cause != "" && h.From != "" {
			out = append(out, h)
		}
	}
	return out
}

// editedModel reports whether a task_edited's fields hold model. The list is
// []any as the database returns it.
func editedModel(fields any) bool {
	switch list := fields.(type) {
	case []string:
		return slices.Contains(list, "model")
	case []any:
		return slices.Contains(list, any("model"))
	}
	return false
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// whole reads a number, which is a float64 as the database returns it.
func whole(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
