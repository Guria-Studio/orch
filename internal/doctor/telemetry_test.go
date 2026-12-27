package doctor_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
)

func TestCheckTelemetry(t *testing.T) {
	for _, quiet := range []config.Telemetry{{}, {Off: true}} {
		if c, ok := doctor.CheckTelemetry(quiet, nil); ok {
			t.Errorf("%+v: unexpected check %+v", quiet, c)
		}
	}
	for _, old := range []config.Telemetry{{Enabled: true}, {Endpoint: "https://collector.example"}} {
		c, ok := doctor.CheckTelemetry(old, nil)
		if !ok || c.Status != doctor.StatusWarn || !strings.Contains(c.Remediation, "~/.orch/telemetry.json") {
			t.Errorf("%+v: %+v, %v; want a warning that says where the choice is", old, c, ok)
		}
	}
	c, ok := doctor.CheckTelemetry(config.Telemetry{}, errors.New("telemetry.json is writable by group or others"))
	if !ok || c.Status != doctor.StatusWarn || !strings.Contains(c.Detail, "writable") {
		t.Errorf("unreadable choice: %+v, %v", c, ok)
	}
}
