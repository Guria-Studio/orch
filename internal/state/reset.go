package state

import "encoding/json"

// ResetSince reports whether comments hold a person's reset of the task made
// at ts or later (timestamps have whole seconds).
func ResetSince(comments []json.RawMessage, ts string) bool {
	since, ok := ParseTS(ts)
	if !ok {
		return false
	}
	for _, raw := range comments {
		var c struct {
			At    string `json:"at"`
			Reset bool   `json:"reset"`
		}
		if json.Unmarshal(raw, &c) != nil || !c.Reset {
			continue
		}
		if at, ok := ParseTS(c.At); ok && !at.Before(since) {
			return true
		}
	}
	return false
}
