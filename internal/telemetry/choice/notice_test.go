package choice_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

const collector = "https://key@collector.example/1"

// released is the conditions of a published build that has a collector, which
// no test binary is.
func released() telemetry.Conditions {
	c := choice.Current(true, false, nil)
	c.Testing, c.CI, c.DoNotTrack, c.Destination = false, false, false, collector
	return c
}

func TestMarkNoticeShownKeepsTheRest(t *testing.T) {
	dir := home(t)
	file := filepath.Join(dir, telemetry.ChoiceFile)
	put(t, file, `{"usage": true, "later": "kept"}`, 0o600)
	if err := choice.MarkNoticeShown(); err != nil {
		t.Fatal(err)
	}
	m := fields(t, file)
	if m["noticeVersion"] != float64(telemetry.NoticeVersion) || m["noticeShownAt"] == "" || m["noticeShownAt"] == nil || m["usage"] != true || m["later"] != "kept" {
		t.Errorf("file = %v", m)
	}
	if _, set := m["enabled"]; set {
		t.Errorf("showing the notice is no choice: %v", m)
	}
}

// The notice is due only where it is all that holds a report back: a build
// with somewhere to send it.
func TestNoticeDueOnlyWithADestination(t *testing.T) {
	home(t)
	if s := choice.Describe(released()); !s.Notice || !s.On || !s.Destination || s.Reason != telemetry.ReasonNoNotice {
		t.Errorf("released, untouched: %+v", s)
	}
	none := released()
	none.Destination = ""
	if s := choice.Describe(none); s.Notice || s.Destination || s.Reason != telemetry.ReasonNoDestination {
		t.Errorf("no destination: %+v", s)
	}
	for name, change := range map[string]func(*telemetry.Conditions){
		"development build": func(c *telemetry.Conditions) { c.Release = false },
		"CI":                func(c *telemetry.Conditions) { c.CI = true },
		"DO_NOT_TRACK":      func(c *telemetry.Conditions) { c.DoNotTrack = true },
	} {
		c := released()
		change(&c)
		if s := choice.Describe(c); s.Notice {
			t.Errorf("%s: the notice is due: %+v", name, s)
		}
	}
}

func TestCloseNotice(t *testing.T) {
	home(t)
	if err := choice.CloseNotice(false); err != nil {
		t.Fatal(err)
	}
	if s := choice.Describe(released()); s.Notice || !s.On || s.Reason != telemetry.ReasonNone {
		t.Errorf("got it: %+v", s)
	}
}

func TestCloseNoticeTurningOff(t *testing.T) {
	dir := home(t)
	put(t, filepath.Join(dir, "install_id"), "1f2e3d4c5b6a79880716253443526170\n", 0o600)
	if err := choice.CloseNotice(true); err != nil {
		t.Fatal(err)
	}
	if s := choice.Describe(released()); s.Notice || s.On || s.Reason != telemetry.ReasonOff || s.InstallID != "" {
		t.Errorf("turn off: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "install_id")); !os.IsNotExist(err) {
		t.Errorf("install_id is still there: %v", err)
	}
	if err := choice.TurnOn(); err != nil {
		t.Fatal(err)
	}
	if s := choice.Describe(released()); s.Notice {
		t.Errorf("the notice comes back after being closed: %+v", s)
	}
}

func TestDescribeCarriesTheLastReport(t *testing.T) {
	dir := home(t)
	if s := choice.Describe(released()); s.LastSent != "" || s.InstallID != "" {
		t.Errorf("nothing yet: %+v", s)
	}
	put(t, filepath.Join(dir, telemetry.DataDir, telemetry.LastSentFile), "the body\n", 0o600)
	put(t, filepath.Join(dir, "install_id"), "1f2e3d4c5b6a79880716253443526170\n", 0o600)
	if s := choice.Describe(released()); s.LastSent != "the body\n" || s.InstallID != "1f2e3d4c5b6a79880716253443526170" {
		t.Errorf("after one: %+v", s)
	}
}
