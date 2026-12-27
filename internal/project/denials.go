package project

// attemptEvents open (dispatch) or close an attempt; an outcome carries the
// calls the CLI refused in extra.permission_denials (engine/record.go).
var attemptEvents = map[string]bool{"dispatch": true, "success": true, "fail": true, "timeout": true, "operator_stop": true}

// RefusedCalls are the calls an event records as refused.
func RefusedCalls(e Event) []string {
	var calls []string
	switch v := e.Extra["permission_denials"].(type) {
	case []string:
		calls = v
	case []any:
		for _, c := range v {
			if s, ok := c.(string); ok && s != "" {
				calls = append(calls, s)
			}
		}
	}
	return calls
}

// LatestDenials is, per task, the attempt event that records what its latest
// attempt was refused: read off the last of its attempt events, so a new
// dispatch, or an outcome with nothing refused, clears an earlier one. events
// come oldest first.
func LatestDenials(events []Event) map[string]Event {
	last := map[string]Event{}
	for _, e := range events {
		if attemptEvents[e.EventType] {
			last[e.TaskID] = e
		}
	}
	for id, e := range last {
		if len(RefusedCalls(e)) == 0 {
			delete(last, id)
		}
	}
	return last
}

// ClaudeDenials are every call a claude attempt of the project was ever
// refused, oldest first.
func ClaudeDenials(events []Event) []string {
	var out []string
	for _, e := range events {
		if attemptEvents[e.EventType] && (e.Backend == "" || e.Backend == "claude") {
			out = append(out, RefusedCalls(e)...)
		}
	}
	return out
}
