package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// noticeRun is one `orch status` in a project whose config.yaml holds block, as
// far as the telemetry notice sees it.
func noticeRun(t *testing.T, block string, terminal bool, args ...string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(block), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, flags := newRootCmd("test")
	flags.root = root
	matched, rest, err := cmd.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := matched.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writeTelemetryNotice(matched, flags, "test", &out, terminal)
	return out.String()
}

const projectOn = "telemetry:\n  enabled: true\n  endpoint: https://project.example/in\n"

// A person whose project had telemetry on is told once, where to turn it on
// now, and only when someone is there to read it.
func TestTelemetryNoticeOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CI", "")
	if got := noticeRun(t, projectOn, false, "status"); got != "" {
		t.Fatalf("with no terminal: %q", got)
	}
	for _, args := range [][]string{{"status", "--json"}, {"task-status"}} {
		if got := noticeRun(t, projectOn, true, args...); got != "" {
			t.Fatalf("%v is read by a program, got %q", args, got)
		}
	}
	got := noticeRun(t, projectOn, true, "status")
	if !strings.Contains(got, "~/.orch/telemetry.json") || !strings.Contains(got, "only turn it off") || !strings.Contains(got, `"usageEndpoint"`) {
		t.Fatalf("notice = %q", got)
	}
	if strings.Contains(got, "project.example") {
		t.Errorf("the notice repeats the project's endpoint: %q", got)
	}
	if again := noticeRun(t, projectOn, true, "status"); again != "" {
		t.Errorf("told twice: %q", again)
	}
}

func TestTelemetryNoticeNotNeeded(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("HOME", t.TempDir())
	for _, block := range []string{"", "telemetry:\n  enabled: false\n"} {
		if got := noticeRun(t, block, true, "status"); got != "" {
			t.Errorf("%q: %q", block, got)
		}
	}

	// The person has already chosen.
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".orch", "telemetry.json"), []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := noticeRun(t, projectOn, true, "status"); got != "" {
		t.Errorf("after a choice: %q", got)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("DO_NOT_TRACK", "1")
	if got := noticeRun(t, projectOn, true, "status"); got != "" {
		t.Errorf("under DO_NOT_TRACK: %q", got)
	}
}
