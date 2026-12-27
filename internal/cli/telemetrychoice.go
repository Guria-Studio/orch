package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// telemetryNoticeMarker, in ~/.orch, records that the notice was shown.
const telemetryNoticeMarker = "telemetry-notice"

const telemetryNotice = `orch: telemetry.enabled in this project's config.yaml no longer turns the usage ping on; a project can only turn it off.
It is now your choice on this computer. To turn it on, write this to ~/.orch/telemetry.json, with your collector's address:
  {"usage": true, "usageEndpoint": "https://your-collector.example/collect"}
Details: docs/TELEMETRY.md
`

// reportNotice is the notice about error reports, shown before any is sent.
const reportNotice = "Anonymous error reports. When orch fails, it sends what failed and where inside orch. Never your code, prompts, names or paths. You can turn this off any time in Settings. `orch telemetry off` turns it off."

// showReportNotice writes the notice and records it as shown, when it is all
// that holds a report back. A notice that cannot be recorded is not shown:
// nothing is sent without the record.
func showReportNotice(w io.Writer, flags *projectFlags, version string) (bool, error) {
	c, _ := conditionsHere(flags, version)
	if _, why := telemetry.MaySend(c); why != telemetry.ReasonNoNotice {
		return false, nil
	}
	if err := choice.MarkNoticeShown(); err != nil {
		return false, err
	}
	_, err := fmt.Fprintln(w, reportNotice)
	return true, err
}

// writeTelemetryNotice is what a person at a terminal is told about telemetry
// after a command, one thing per run: the notice about error reports, else,
// for a project that had telemetry on, where the usage ping is turned on now.
// It runs after the command, so nothing leaves in the run that shows it.
func writeTelemetryNotice(matched *cobra.Command, flags *projectFlags, version string, stderr io.Writer, stderrIsTerminal bool) {
	if !personIsReading(matched, stderrIsTerminal) {
		return
	}
	if !startedByOrch() {
		if shown, _ := showReportNotice(stderr, flags, version); shown {
			return
		}
	}
	// orch telemetry's own commands say their piece.
	for c := matched; c != nil; c = c.Parent() {
		if c.Name() == "telemetry" {
			return
		}
	}
	writeUsageNotice(flags, stderr)
}

// writeUsageNotice tells a person whose project had telemetry on where the
// usage ping is turned on now: once per computer and not once they have chosen.
func writeUsageNotice(flags *projectFlags, stderr io.Writer) {
	if telemetry.DoNotTrack() {
		return
	}
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil || !res.Config.Telemetry.Enabled {
		return
	}
	if c, err := choice.Load(); err == nil && (c.Usage || c.Off()) {
		return
	}
	dir, err := approvals.Dir()
	if err != nil {
		return
	}
	marker := filepath.Join(dir, telemetryNoticeMarker)
	if _, err := os.Stat(marker); err == nil {
		return
	}
	_, _ = fmt.Fprint(stderr, "\n"+telemetryNotice)
	// Best effort: a marker that cannot be written shows the notice again.
	if os.MkdirAll(dir, 0o700) == nil {
		_ = os.WriteFile(marker, nil, 0o600)
	}
}
