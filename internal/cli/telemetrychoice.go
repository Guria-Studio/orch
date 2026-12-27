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

// writeTelemetryNotice tells a person whose project had telemetry on where it
// is turned on now: once per computer, at a terminal, and not once they have
// chosen.
func writeTelemetryNotice(matched *cobra.Command, flags *projectFlags, stderr io.Writer, stderrIsTerminal bool) {
	if !personIsReading(matched, stderrIsTerminal) || telemetry.DoNotTrack() {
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
