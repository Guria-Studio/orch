package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

func loadTelemetry(t *testing.T, body string) config.Result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := config.Load(path, filepath.Dir(path))
	if err != nil {
		t.Fatalf("Load(%q): %v", body, err)
	}
	return res
}

// Only a project that wrote enabled: false is off: one that says nothing
// leaves the person's choice as it is.
func TestTelemetryProjectOff(t *testing.T) {
	for body, off := range map[string]bool{
		"":                                 false,
		"telemetry:\n":                     false,
		"telemetry:\n  enabled:\n":         false,
		"telemetry:\n  enabled: true\n":    false,
		"telemetry:\n  enabled: false\n":   true,
		"telemetry: {enabled: false}\n":    true,
		"telemetry:\n  endpoint: http://x": false,
	} {
		if got := loadTelemetry(t, body).Config.Telemetry.Off; got != off {
			t.Errorf("%q: Off = %v, want %v", body, got, off)
		}
	}
}

// An old config that turned telemetry on or named a collector still loads, and
// is told that neither does anything.
func TestTelemetryOldKeysWarn(t *testing.T) {
	res := loadTelemetry(t, "telemetry:\n  enabled: true\n  endpoint: https://collector.example\n")
	got := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"telemetry.enabled", "telemetry.endpoint", "~/.orch/telemetry.json"} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings %q do not mention %s", got, want)
		}
	}
	if strings.Contains(got, "collector.example") {
		t.Errorf("warnings repeat the project's endpoint: %q", got)
	}
	if res := loadTelemetry(t, "telemetry:\n  enabled: false\n  endpoint: \"\"\n"); len(res.Warnings) != 0 {
		t.Errorf("a project that is off warns: %v", res.Warnings)
	}
}

// `orch config set` and the Settings page do not write what would be ignored.
func TestTelemetrySetRefusesThePersonsChoices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for key, value := range map[string]string{"telemetry.enabled": "true", "telemetry.endpoint": "https://collector.example"} {
		err := config.Set(path, "", map[string]string{key: value})
		if err == nil || !strings.Contains(err.Error(), "~/.orch/telemetry.json") {
			t.Errorf("Set(%s=%s) = %v, want a refusal naming the personal file", key, value, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a refused save wrote the file: %v", err)
	}
	if err := config.Set(path, "", map[string]string{"telemetry.enabled": "false", "telemetry.endpoint": ""}); err != nil {
		t.Errorf("turning a project off: %v", err)
	}
}

// A project's enabled: false holds in its subfolders and in the subfolders of
// its task worktrees, whatever a project nested in it says.
func TestTelemetryOffInSubfolders(t *testing.T) {
	base := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		full := filepath.Join(base, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const off = "telemetry:\n  enabled: false\n"
	write("off/.orchestrator/config.yaml", off)
	write("off/nested/.orchestrator/config.yaml", "spec_root: specs\n")
	write("off.worktrees/T1/pkg/main.go", "")
	write("dash/dashboard.yaml", off)
	write("on/.orchestrator/config.yaml", "spec_root: specs\n")
	write("broken/.orchestrator/config.yaml", "telemetry: [\n")
	for dir, want := range map[string]struct{ off, err bool }{
		"off":                  {off: true},
		"off/a/b":              {off: true},
		"off/nested":           {off: true},
		"off.worktrees/T1/pkg": {off: true},
		"dash/a":               {off: true},
		"on/a":                 {},
		"none":                 {},
		"broken/a":             {err: true},
	} {
		full := filepath.Join(base, dir)
		if err := os.MkdirAll(full, 0o750); err != nil {
			t.Fatal(err)
		}
		paths, err := config.ResolvePaths(full, "", "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := config.TelemetryOff(paths)
		if got != want.off || (err != nil) != want.err {
			t.Errorf("%s: off=%v err=%v, want off=%v err=%v", dir, got, err, want.off, want.err)
		}
	}
}
