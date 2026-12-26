package providers

import "strings"

// ModelOutput says whether a dispatch log line holds something the model
// itself produced: text, thought or a tool call. A CLI's own start-up lines,
// the echo of the prompt and an empty message do not count.
func ModelOutput(line []byte) bool {
	for _, st := range FullActivityOf(line) {
		if st.Kind == StepText || st.Kind == StepTool {
			return true
		}
	}
	obj, ok := decodeObject([]byte(strings.TrimSpace(string(line))))
	if !ok {
		return false
	}
	switch asString(obj["type"]) {
	case "assistant", "message_update", "reasoning", "tool_use": // claude, pi, opencode, gemini
		return true
	case "message_end", "message": // pi, gemini
		msg, ok := asObject(obj["message"])
		if !ok {
			msg = obj
		}
		if asString(msg["role"]) != "assistant" {
			return false
		}
		switch content := msg["content"].(type) {
		case string:
			return content != ""
		case []any:
			return len(content) > 0
		}
	case "item.started", "item.completed": // codex
		item, ok := asObject(obj["item"])
		return ok && asString(item["type"]) != "error"
	case "session_update": // acp
		// orch writes the whole notification: {"sessionId", "update"}.
		params, _ := asObject(obj["update"])
		update, _ := asObject(params["update"])
		switch asString(update["sessionUpdate"]) {
		case "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update":
			return true
		}
	}
	return false
}
