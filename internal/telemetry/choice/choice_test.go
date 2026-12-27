package choice_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// home is a HOME of the test's own, and the ~/.orch in it.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	return filepath.Join(dir, ".orch")
}

func put(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // past the umask
		t.Fatal(err)
	}
}

func fields(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Turning error reports on or off keeps what the person wrote, never sets the
// usage ping, and leaves the file 0600.
func TestTurnOnAndOff(t *testing.T) {
	dir := home(t)
	path := filepath.Join(dir, "telemetry.json")
	if err := choice.TurnOn(); err != nil {
		t.Fatal(err)
	}
	m := fields(t, path)
	if m["enabled"] != true || m["version"] != float64(1) {
		t.Errorf("after on: %v", m)
	}
	for _, k := range []string{"usage", "usageEndpoint", "noticeVersion", "noticeShownAt"} {
		if _, ok := m[k]; ok {
			t.Errorf("on set %s: %v", k, m)
		}
	}

	put(t, path, `{"usage":true,"usageEndpoint":"https://u.example","noticeVersion":1,"noticeShownAt":"2026-12-01T00:00:00Z","later":{"a":1}}`, 0o644)
	if err := choice.TurnOff(); err != nil {
		t.Fatal(err)
	}
	m = fields(t, path)
	if m["enabled"] != false || m["usage"] != true || m["noticeVersion"] != float64(1) || m["later"] == nil {
		t.Errorf("after off: %v", m)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want 0600", info.Mode(), err)
	}
}

// off deletes what was waiting, the crash files and the install number.
func TestTurnOffDeletes(t *testing.T) {
	dir := home(t)
	gone := []string{
		filepath.Join(dir, telemetry.DataDir, telemetry.QueueDir, "a.json"),
		filepath.Join(dir, telemetry.DataDir, telemetry.CrashDir, "p1"),
		filepath.Join(dir, telemetry.DataDir, telemetry.LastSentFile),
		filepath.Join(dir, "install_id"),
	}
	for _, p := range gone {
		put(t, p, "x", 0o600)
	}
	keep := filepath.Join(dir, "judge.json")
	put(t, keep, "{}", 0o600)
	if err := choice.TurnOff(); err != nil {
		t.Fatal(err)
	}
	for _, p := range gone {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", p, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("off removed %s: %v", keep, err)
	}
}

// reset changes the number and drops what is queued with the old one.
func TestReset(t *testing.T) {
	dir := home(t)
	old, err := telemetry.InstallID()
	if err != nil {
		t.Fatal(err)
	}
	queued := filepath.Join(dir, telemetry.DataDir, telemetry.QueueDir, "a.json")
	sent := filepath.Join(dir, telemetry.DataDir, telemetry.LastSentFile)
	put(t, queued, "x", 0o600)
	put(t, sent, "x", 0o600)
	id, err := choice.Reset()
	if err != nil {
		t.Fatal(err)
	}
	if id == "" || id == old || choice.InstallID() != id {
		t.Errorf("number = %q then %q (%q on disk)", old, id, choice.InstallID())
	}
	if _, err := os.Stat(queued); !os.IsNotExist(err) {
		t.Errorf("the queue survived reset: %v", err)
	}
	if _, err := os.Stat(sent); err != nil {
		t.Errorf("reset removed the last report sent: %v", err)
	}

	if err := choice.TurnOff(); err != nil {
		t.Fatal(err)
	}
	if id, err := choice.Reset(); err != nil || id != "" || choice.InstallID() != "" {
		t.Errorf("reset while off made a number: %q, %v", id, err)
	}
}

// A file somebody else could have written is neither obeyed nor overwritten,
// and off still deletes.
func TestRefusedFile(t *testing.T) {
	dir := home(t)
	path := filepath.Join(dir, "telemetry.json")
	put(t, path, `{"enabled":true}`, 0o666)
	put(t, filepath.Join(dir, "install_id"), "1f2e3d4c5b6a79880716253443526170", 0o600)
	if _, err := choice.Load(); err == nil {
		t.Error("Load accepted it")
	}
	if err := choice.TurnOn(); err == nil {
		t.Error("TurnOn wrote over it")
	}
	if err := choice.TurnOff(); err == nil {
		t.Error("TurnOff wrote over it")
	}
	if _, err := os.Stat(filepath.Join(dir, "install_id")); !os.IsNotExist(err) {
		t.Errorf("off left the number: %v", err)
	}
}

func TestCurrent(t *testing.T) {
	home(t)
	t.Setenv("CI", "1")
	t.Setenv("DO_NOT_TRACK", "1")
	c := choice.Current(true, true, nil)
	if !c.CI || !c.DoNotTrack || !c.Testing || !c.Release || !c.ProjectOff || c.Destination != "" || c.ChoiceErr != nil {
		t.Errorf("Current = %+v", c)
	}
}
