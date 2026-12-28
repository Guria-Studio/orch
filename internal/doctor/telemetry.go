package doctor

import (
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/telemetry"
)

// CheckTelemetry warns about a project that still tries to turn telemetry on
// or to name its collector, and about a personal choice that cannot be read
// (choiceErr) or names a collector that is no DSN. Nothing to say is no check.
func CheckTelemetry(project config.Telemetry, own telemetry.Choice, choiceErr error) (Check, bool) {
	const name = "telemetry.choice"
	switch {
	case choiceErr != nil:
		return Check{Name: name, Status: StatusWarn, Detail: "your telemetry choice cannot be read, so nothing is sent: " + choiceErr.Error(),
			Remediation: "Fix or delete ~/.orch/telemetry.json."}, true
	case own.Endpoint != "" && !own.Off() && !telemetry.ValidDSN(own.Endpoint):
		return Check{Name: name, Status: StatusWarn, Detail: telemetry.BadEndpointText + ", so no error report is sent",
			Remediation: "`endpoint` is for error reports. For the usage ping, move the address to `usageEndpoint` and set `usage: true` (docs/TELEMETRY.md)."}, true
	case project.Enabled || project.Endpoint != "":
		return Check{Name: name, Status: StatusWarn,
			Detail:      "this project's config.yaml sets telemetry.enabled: true or telemetry.endpoint, which are ignored",
			Remediation: "Remove them from config.yaml. To send the usage ping from this computer, set usage and usageEndpoint in ~/.orch/telemetry.json (docs/TELEMETRY.md)."}, true
	}
	return Check{}, false
}
