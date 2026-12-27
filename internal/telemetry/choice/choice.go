// Package choice reads and changes the person's telemetry files in ~/.orch,
// and gathers what telemetry.MaySend decides from.
package choice

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
)

// destination is the collector a published release is built with (-X, from
// ORCH_REPORTS_DSN; docs/RELEASING.md). Every other build has none. The
// release files name this variable: renaming it breaks them.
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
	if data != nil {
		if err := persons(); err != nil {
			return telemetry.Choice{}, err
		}
	}
	c, _, err := parse(data)
	return c, err
}

// ownHome is the operating system user's home, "" when it cannot be told. By
// id: os/user.Current may fall back to $HOME, which is what is being checked.
// Tests replace it.
var ownHome = func() string {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return ""
	}
	return u.HomeDir
}

// persons refuses a choice file inside the project being worked in: a HOME set
// to a repository makes the file the repository's, which may not say whether
// reports leave or where they go.
func persons() error {
	p, err := path(telemetry.ChoiceFile)
	if err != nil {
		return err
	}
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	dir, err := approvals.Enclosing(wd)
	// The person's own home is no project of another's, whatever it holds.
	if err == nil && (dir == "" || sameDir(dir, ownHome())) {
		return nil
	}
	if err != nil || approvals.Outside(p, dir) != nil {
		return fmt.Errorf("~/.orch/%s is inside the project you are in, or that cannot be told, so it is not read", telemetry.ChoiceFile)
	}
	return nil
}

func sameDir(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// set writes the person's choice.
func set(enabled bool) error {
	return change(func(raw map[string]any) { raw["enabled"] = enabled })
}

// change writes 0600 and in one rename, keeping every field edit leaves
// alone. A file Load refuses is not written over.
func change(edit func(map[string]any)) error {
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
		edit(raw)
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
	dir, derr := approvals.Dir()
	return errors.Join(err, derr, report.Delete(dir, installIDFile))
}

// Reset changes the install number and drops the queued reports, which carry
// the old one. It returns the new number, or none while telemetry is off.
func Reset() (string, error) {
	if err := remove(filepath.Join(telemetry.DataDir, telemetry.QueueDir), installIDFile); err != nil {
		return "", err
	}
	if c, err := Load(); err != nil || c.Off() {
		return "", err
	}
	return telemetry.InstallID()
}

func remove(names ...string) error {
	dir, err := approvals.Dir()
	if err != nil {
		return err
	}
	return report.Remove(dir, names...)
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

// MarkNoticeShown records that the person has been shown the notice about
// error reports. It is no choice either way.
func MarkNoticeShown() error {
	return change(func(raw map[string]any) {
		raw["noticeVersion"] = telemetry.NoticeVersion
		raw["noticeShownAt"] = time.Now().UTC().Format(time.RFC3339)
	})
}

// CloseNotice records that the person closed the notice, turning telemetry off
// first when that is what they pressed.
func CloseNotice(off bool) error {
	if off {
		if err := TurnOff(); err != nil {
			return err
		}
	}
	return MarkNoticeShown()
}

// Setting is what a screen shows of the person's telemetry.
type Setting struct {
	// On is whether the person leaves error reports on.
	On bool `json:"on"`
	// Destination is whether there is anywhere to send them.
	Destination bool `json:"destination"`
	// Reason is why none may leave now, empty when one may.
	Reason telemetry.Reason `json:"reason"`
	// Notice is whether the notice is due: it is all that holds a report back.
	Notice    bool   `json:"notice"`
	InstallID string `json:"installId"`
	// LastSent is the exact body of the last report sent, empty when none was.
	LastSent string `json:"lastSent"`
}

// Describe is the setting under the conditions c.
func Describe(c telemetry.Conditions) Setting {
	_, why := telemetry.MaySend(c)
	last, err := LastSent()
	if err != nil {
		last = nil
	}
	return Setting{
		On:          c.ChoiceErr == nil && !c.Choice.Off() && !c.DoNotTrack,
		Destination: c.Endpoint() != "",
		Reason:      why,
		Notice:      why == telemetry.ReasonNoNotice,
		InstallID:   InstallID(),
		LastSent:    string(last),
	}
}

// DropWaiting deletes what is waiting to be sent from here and the crash
// files. The choice, the install number and the last report sent stay.
func DropWaiting() error {
	return remove(filepath.Join(telemetry.DataDir, telemetry.QueueDir), filepath.Join(telemetry.DataDir, telemetry.CrashDir))
}
