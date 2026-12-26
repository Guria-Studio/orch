package providers

import "testing"

func TestModelOutput(t *testing.T) {
	for line, want := range map[string]bool{
		`{"type":"system","subtype":"init"}`: false,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"}]}}`: true,
		`{"type":"session","id":"x"}`: false,
		`{"type":"message_start","message":{"role":"user","content":[{"type":"text","text":"TASK_ID=F0"}]}}`: false,
		`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"TASK_ID=F0"}]}}`:   false,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`:                               false,
		`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error"}}`:            false,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta"}}`:                        true,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`:    true,
		`{"type":"tool_execution_start","toolName":"bash","args":{"command":"make"}}`:                        true,
		`{"type":"thread.started","thread_id":"x"}`:                                                          false,
		`{"type":"turn.started"}`: false,
		`{"type":"item.completed","item":{"type":"reasoning","text":"hm"}}`: true,
		`{"type":"item.completed","item":{"type":"error","message":"no"}}`:  false,
		`{"type":"step_start"}`:                                                            false,
		`{"type":"text","part":{"text":"hello"}}`:                                          true,
		`{"type":"init","model":"x"}`:                                                      false,
		`{"type":"message","role":"user","content":"Count"}`:                               false,
		`{"type":"message","role":"assistant","content":"1","delta":true}`:                 true,
		`{"type":"session_update","update":{"sessionUpdate":"available_commands_update"}}`: false,
		`{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk"}}`:       true,
		`Warning: no key`: false,
	} {
		if got := ModelOutput([]byte(line)); got != want {
			t.Errorf("ModelOutput(%s) = %v, want %v", line, got, want)
		}
	}
}
