package main

import (
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/appcapture"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/update"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Telemetry is bound: the notice about error reports and their setting. It
// reads and writes the files `orch telemetry` does, so both always agree. It
// is the person's choice on this computer, which the servers the app connects
// to are told (Servers.shareChoice).
type Telemetry struct {
	conditions func() telemetry.Conditions
	window     *appcapture.Window
	// changed, when set, tells the connected servers at once.
	changed func()
}

// consentNow is what this computer tells a server.
func consentNow() wire.Consent {
	c := choice.Current(update.IsRelease(version), false, nil)
	return wire.Consent{Answer: string(c.Answer()), NoticeVersion: c.Choice.NoticeVersion}
}

// newTelemetry is the app's: no project is asked, since the choice and the
// notice are about the app itself. main() gives it the window's build.
func newTelemetry() *Telemetry {
	return &Telemetry{conditions: func() telemetry.Conditions {
		return choice.Current(update.IsRelease(version), false, nil)
	}}
}

// Setting is what the card and Settings show.
func (t *Telemetry) Setting() choice.Setting { return choice.Describe(t.conditions()) }

// SetOn turns error reports on or everything off.
func (t *Telemetry) SetOn(on bool) (choice.Setting, error) {
	set := choice.TurnOff
	if on {
		set = choice.TurnOn
	}
	err := set()
	t.tell()
	return t.Setting(), err
}

// CloseNotice is the card's "Got it" (off false) and "Turn off".
func (t *Telemetry) CloseNotice(off bool) (choice.Setting, error) {
	err := choice.CloseNotice(off)
	t.tell()
	return t.Setting(), err
}

// tell passes a changed choice on: the app's own crash file follows it at once,
// and the connected servers hear of it.
func (t *Telemetry) tell() {
	appcapture.ChoiceChanged()
	if t.changed != nil {
		t.changed()
	}
}

// Reset changes the install number and drops the queued reports.
func (t *Telemetry) Reset() (choice.Setting, error) {
	_, err := choice.Reset()
	return t.Setting(), err
}

// WindowError is how the window tells of an error of its own: it is trusted
// with nothing (appcapture.Window).
func (t *Telemetry) WindowError(kind string, at []appcapture.Position) {
	if t.window != nil {
		t.window.Report(kind, at)
	}
}
