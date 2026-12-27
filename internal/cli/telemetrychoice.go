package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/telemetry"
)

// telemetryChoice reads ~/.orch/telemetry.json. No file is no choice and no
// error; a file somebody else could have written is refused.
func telemetryChoice() (telemetry.Choice, error) {
	var c telemetry.Choice
	dir, err := approvals.Dir()
	if err != nil {
		return c, err
	}
	path := filepath.Join(dir, telemetry.ChoiceFile)
	data, err := approvals.ReadPrivate(path, 0o022)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return telemetry.Choice{}, fmt.Errorf("%s cannot be read: %w", approvals.Printable(path), err)
	}
	return c, nil
}

// telemetryNoticeMarker, in ~/.orch, records that the notice was shown.
const telemetryNoticeMarker = "telemetry-notice"

const telemetryNotice = `orch: telemetry.enabled in this project's config.yaml no longer turns telemetry on; a project can only turn it off.
It is now your choice on this computer. To turn it on, write this to ~/.orch/telemetry.json, with your collector's address:
  {"enabled": true, "endpoint": "https://your-collector.example/collect"}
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
	if c, err := telemetryChoice(); err == nil && c.Enabled != nil {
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
