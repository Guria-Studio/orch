package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// telemetryCmd runs `orch telemetry <args>` with a person at the terminal or
// not.
func telemetryCmd(t *testing.T, atTerminal bool, args ...string) (string, error) {
	t.Helper()
	old := approveAtTerminal
	approveAtTerminal = func(io.Reader, io.Writer) bool { return atTerminal }
	defer func() { approveAtTerminal = old }()
	cmd, _ := newRootCmd("test")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"telemetry"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func personHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"ORCH_TASK_ID", "ORCH_HOOK_EVENT", inRunEnv} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(home, ".orch")
}

// on, off and reset are a person's: an agent, or no terminal, changes nothing.
func TestTelemetryChangesNeedAPerson(t *testing.T) {
	for _, sub := range []string{"on", "off", "reset"} {
		for _, mark := range []string{"ORCH_TASK_ID", "ORCH_HOOK_EVENT", inRunEnv, "no terminal"} {
			dir := personHome(t)
			if mark != "no terminal" {
				t.Setenv(mark, "1")
			}
			if _, err := telemetryCmd(t, mark != "no terminal", sub); err == nil {
				t.Errorf("%s with %s: no error", sub, mark)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("%s with %s wrote %s", sub, mark, dir)
			}
		}
	}
}

func TestTelemetryOnOffStatusShow(t *testing.T) {
	dir := personHome(t)
	root := t.TempDir()
	t.Chdir(root)

	status := func() map[string]any {
		t.Helper()
		out, err := telemetryCmd(t, false, "status", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		return m
	}

	if m := status(); m["errorReports"] != true || m["maySend"] != false || m["reason"] != "dev-build" || m["usage"] != false {
		t.Errorf("untouched: %v", m)
	}
	if _, err := telemetryCmd(t, true, "off"); err != nil {
		t.Fatal(err)
	}
	if m := status(); m["errorReports"] != false || m["reason"] != "off" {
		t.Errorf("off: %v", m)
	}
	if _, err := telemetryCmd(t, true, "on"); err != nil {
		t.Fatal(err)
	}
	if m := status(); m["errorReports"] != true || m["usage"] != false {
		t.Errorf("on: %v", m)
	}

	// A collector that is no DSN is named as the problem, without repeating it.
	path := filepath.Join(dir, "telemetry.json")
	if err := os.WriteFile(path, []byte(`{"enabled":true,"endpoint":"https://old.example/collect"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := telemetryCmd(t, false, "status")
	if err != nil || !strings.Contains(out, "not a DSN") || strings.Contains(out, "old.example") {
		t.Errorf("status = %q, %v", out, err)
	}

	if out, err := telemetryCmd(t, false, "show"); err != nil || !strings.Contains(out, "No error report") {
		t.Errorf("show = %q, %v", out, err)
	}
	const envelope = "{\"event_id\":\"1\"}\n{\"type\":\"event\"}\n{}\n"
	if err := os.MkdirAll(filepath.Join(dir, "telemetry"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "telemetry", "last.envelope"), []byte(envelope), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := telemetryCmd(t, false, "show"); err != nil || out != envelope {
		t.Errorf("show = %q, %v", out, err)
	}
}
