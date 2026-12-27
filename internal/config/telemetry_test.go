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
