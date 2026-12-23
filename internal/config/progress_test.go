package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// notifications.progress (#625): off and never asked in a config without the
// block, so an upgrade never starts posting to a channel; an explicit false is
// an answer, which the consent prompt must tell apart from no answer.
func TestProgressReportKeys(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want ProgressReport
	}{
		{"absent: off, three minutes, never asked", "budgets_preset: conservative\n",
			ProgressReport{EveryMin: 3}},
		{"an explicit no is an answer", "notifications:\n  progress:\n    enabled: false\n",
			ProgressReport{EveryMin: 3, Asked: true}},
		{"a yes, at the floor, only on change", "notifications:\n  progress:\n    enabled: true\n    every_min: 1\n    only_on_change: true\n",
			ProgressReport{Enabled: true, EveryMin: 1, OnlyOnChange: true, Asked: true}},
		{"an interval without an answer is not one", "notifications:\n  progress:\n    every_min: 10\n",
			ProgressReport{EveryMin: 10}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			write(t, path, tt.yaml)
			res, err := Load(path, dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := res.Config.Notifications.Progress; got != tt.want {
				t.Errorf("notifications.progress = %+v, want %+v", got, tt.want)
			}
			for _, w := range res.Warnings {
				t.Errorf("unexpected warning: %s", w)
			}
		})
	}
}

// Below the floor is refused on load rather than clamped: a 0 would post on
// every tick of the loop.
func TestProgressReportIntervalHasAFloor(t *testing.T) {
	for _, every := range []string{"0", "-3"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		write(t, path, "notifications:\n  progress:\n    enabled: true\n    every_min: "+every+"\n")
		_, err := Load(path, dir)
		if err == nil || !strings.Contains(err.Error(), "notifications.progress.every_min") {
			t.Errorf("every_min %s: err = %v, want a notifications.progress.every_min error", every, err)
		}
	}
}

// A day is the ceiling: 200000000 minutes overflowed time.Duration, and every
// tick was due.
func TestProgressReportIntervalHasACeiling(t *testing.T) {
	for every, ok := range map[string]bool{"1440": true, "1441": false, "200000000": false} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		write(t, path, "notifications:\n  progress:\n    every_min: "+every+"\n")
		_, err := Load(path, dir)
		if ok != (err == nil) || err != nil && !strings.Contains(err.Error(), "notifications.progress.every_min") {
			t.Errorf("every_min %s: err = %v, want accepted = %v", every, err, ok)
		}
	}
}

// `orch notify progress on|off` writes the key with Set: it must be settable,
// and what it writes must read back as an answer.
func TestProgressReportIsSettable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	write(t, path, "# mine\nnotifications:\n  timeout_s: 5 # keep\n")
	if err := Set(path, dir, map[string]string{"notifications.progress.enabled": "true"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	res, err := Load(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if p := res.Config.Notifications.Progress; !p.Enabled || !p.Asked {
		t.Errorf("after Set: %+v, want enabled and asked", p)
	}
}
