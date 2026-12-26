package providers

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// What a failed run says is read as its model server's only where it is the
// CLI's own structured error: a line of output may be a test of the project's
// (F29).
func TestOnlyAStructuredErrorSaysSo(t *testing.T) {
	const line = "FAIL: expected 200, got 401"
	for _, tc := range []struct {
		backend          model.Backend
		structured, text string // two failed runs' outputs; "" when it has no structured one
	}{
		{model.BackendClaude, `{"type":"result","subtype":"error","is_error":true,"terminal_reason":"boom"}`, line},
		{model.BackendCodex, `{"type":"error","message":"boom"}`, line},
		{model.BackendOpencode, `{"type":"error","error":{"name":"APIError","data":{"message":"boom"}}}`, line},
		{model.BackendGemini, `{"type":"result","status":"error","error":{"message":"boom"}}`, line},
		{model.BackendAgy, "", line},
		{model.BackendMuse, `{"payload_type":"run.terminal.failed","payload":{"terminal":"failed","reason":"boom"}}`, line},
		{model.BackendPi, `{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"boom"}}`, line},
		{model.BackendACP, `{"type":"orch_acp_result","error":"boom"}`, line},
	} {
		t.Run(string(tc.backend), func(t *testing.T) {
			p, err := Get(tc.backend)
			if err != nil {
				t.Fatal(err)
			}
			if tc.structured != "" {
				if r := p.Parse(1, []byte(tc.structured+"\n")); !r.ErrorStructured {
					t.Errorf("structured error %q: ErrorStructured = false", r.ErrorMessage)
				}
			}
			if r := p.Parse(1, []byte(tc.text+"\n")); r.ErrorStructured {
				t.Errorf("output line %q: ErrorStructured = true", r.ErrorMessage)
			}
		})
	}
	if len(model.Backends) != 8 {
		t.Errorf("%d backends: add the new one to this table", len(model.Backends))
	}
}
