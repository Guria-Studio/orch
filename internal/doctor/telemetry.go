package doctor

import "github.com/Guria-Studio/orch/internal/config"

// CheckTelemetry warns about a project that still tries to turn telemetry on
// or to name its collector, and about a personal choice that cannot be read
// (choiceErr). Nothing to say is no check.
func CheckTelemetry(project config.Telemetry, choiceErr error) (Check, bool) {
	const name = "telemetry.choice"
	switch {
	case choiceErr != nil:
		return Check{Name: name, Status: StatusWarn, Detail: "your telemetry choice cannot be read, so nothing is sent: " + choiceErr.Error(),
			Remediation: "Fix or delete ~/.orch/telemetry.json."}, true
	case project.Enabled || project.Endpoint != "":
		return Check{Name: name, Status: StatusWarn,
			Detail:      "this project's config.yaml sets telemetry.enabled: true or telemetry.endpoint, which are ignored",
			Remediation: "Remove them from config.yaml. To send telemetry from this computer, set enabled and endpoint in ~/.orch/telemetry.json (docs/TELEMETRY.md)."}, true
	}
	return Check{}, false
}
