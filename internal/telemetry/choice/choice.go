// Package choice reads and changes the person's telemetry files in ~/.orch,
// and gathers what telemetry.MaySend decides from.
package choice

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/telemetry"
)

// destination is the collector a published release is built with (-X). No
// build sets it today.
var destination string

// installIDFile is telemetry.InstallID's, in ~/.orch.
const installIDFile = "install_id"

// path is name in ~/.orch.
func path(name ...string) (string, error) {
	dir, err := approvals.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{dir}, name...)...), nil
}

// read is name in ~/.orch when nobody else can have written it; nil and no
// error when there is none.
func read(name ...string) ([]byte, error) {
	p, err := path(name...)
	if err != nil {
		return nil, err
	}
	data, err := approvals.ReadPrivate(p, 0o022)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// parse is the file's content, as the choice and as every field it holds. No
// error holds what is in it.
func parse(data []byte) (telemetry.Choice, map[string]any, error) {
	var c telemetry.Choice
	raw := map[string]any{}
	if data == nil {
		return c, raw, nil
	}
	if json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &c) != nil || raw == nil {
		return telemetry.Choice{}, nil, fmt.Errorf("~/.orch/%s is not the JSON orch reads", telemetry.ChoiceFile)
	}
	return c, raw, nil
}

// Load reads the person's choice. No file is no choice and no error; a file
// somebody else could have written is refused.
func Load() (telemetry.Choice, error) {
	data, err := read(telemetry.ChoiceFile)
	if err != nil {
		return telemetry.Choice{}, err
	}
	c, _, err := parse(data)
	return c, err
}

// set writes enabled, 0600 and in one rename, keeping every other field. A
// file Load refuses is not written over.
func set(enabled bool) error {
	p, err := path(telemetry.ChoiceFile)
	if err != nil {
		return err
	}
	return approvals.Replace(p, func() ([]byte, error) {
		data, err := read(telemetry.ChoiceFile)
		if err != nil {
			return nil, err
		}
		_, raw, err := parse(data)
		if err != nil {
			return nil, err
		}
		raw["version"] = 1
		raw["enabled"] = enabled
		return json.MarshalIndent(raw, "", "  ")
	})
}

// TurnOn records that the person wants error reports.
func TurnOn() error { return set(true) }

// TurnOff records that they want none, then deletes what was waiting to be
// sent, the crash files and the install number. It deletes even when the
// choice cannot be written, and says that it could not.
func TurnOff() error {
	err := set(false)
	return errors.Join(err, remove(telemetry.DataDir), remove(installIDFile))
}

// Reset changes the install number and drops the queued reports, which carry
// the old one. It returns the new number, or none while telemetry is off.
func Reset() (string, error) {
	if err := errors.Join(remove(telemetry.DataDir, telemetry.QueueDir), remove(installIDFile)); err != nil {
		return "", err
	}
	if c, err := Load(); err != nil || c.Off() {
		return "", err
	}
	return telemetry.InstallID()
}

func remove(name ...string) error {
	p, err := path(name...)
	if err != nil {
		return err
	}
	return os.RemoveAll(p)
}

// InstallID is the install number there is, without making one.
func InstallID() string {
	data, err := read(installIDFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// LastSent is the exact body of the last error report sent, nil when none was.
func LastSent() ([]byte, error) { return read(telemetry.DataDir, telemetry.LastSentFile) }

// Current is the conditions now: release says whether this binary is one, and
// projectOff and projectErr what config.TelemetryOff says of where it runs.
func Current(release, projectOff bool, projectErr error) telemetry.Conditions {
	c, err := Load()
	return telemetry.Conditions{
		Choice: c, ChoiceErr: err,
		Destination: destination,
		Release:     release, Testing: testing.Testing(),
		CI: os.Getenv("CI") != "", DoNotTrack: telemetry.DoNotTrack(),
		ProjectOff: projectOff, ProjectErr: projectErr,
	}
}
