package state

import "encoding/json"

// ResetSince reports whether comments hold a person's reset of the task made
// at ts or later (timestamps have whole seconds).
func ResetSince(comments []json.RawMessage, ts string) bool {
	return markedSince(comments, ts, func(m marks) bool { return m.Reset })
}

// ReopenedSince reports whether comments hold, at ts or later, a move of the
// task out of done by someone else than orch or its agent: what it had done
// by then was delivered.
func ReopenedSince(comments []json.RawMessage, ts string) bool {
	return markedSince(comments, ts, func(m marks) bool { return m.Reopened })
}

// marks are what TransitionWith notes on a comment about its move.
type marks struct {
	At       string `json:"at"`
	Reset    bool   `json:"reset"`
	Reopened bool   `json:"reopened"`
}

func markedSince(comments []json.RawMessage, ts string, marked func(marks) bool) bool {
	since, ok := ParseTS(ts)
	if !ok {
		return false
	}
	for _, raw := range comments {
		var c marks
		if json.Unmarshal(raw, &c) != nil || !marked(c) {
			continue
		}
		if at, ok := ParseTS(c.At); ok && !at.Before(since) {
			return true
		}
	}
	return false
}
