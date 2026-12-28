package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// withCollector is a published build that has somewhere to send reports.
func withCollector(t *testing.T) {
	t.Helper()
	old := telemetryConditions
	t.Cleanup(func() { telemetryConditions = old })
	telemetryConditions = func(release, projectOff bool, projectErr error) telemetry.Conditions {
		c := choice.Current(release, projectOff, projectErr)
		c.Release, c.Testing, c.CI, c.DoNotTrack = true, false, false, telemetry.DoNotTrack()
		c.Destination = "https://key@collector.example/1"
		return c
	}
}

func allowTracking(t *testing.T) {
	t.Helper()
	t.Setenv("DO_NOT_TRACK", "")
	if err := os.Unsetenv("DO_NOT_TRACK"); err != nil {
		t.Fatal(err)
	}
}

const reportNoticeStart = "Anonymous error reports."

func TestReportNoticeOnce(t *testing.T) {
	personHome(t)
	t.Setenv("CI", "")
	allowTracking(t)
	withCollector(t)

	if got := noticeRun(t, "", false, "status"); got != "" {
		t.Fatalf("with no terminal: %q", got)
	}
	if got := noticeRun(t, "", true, "status", "--json"); got != "" {
		t.Fatalf("read by a program: %q", got)
	}
	t.Setenv("ORCH_TASK_ID", "T1")
	if got := noticeRun(t, "", true, "status"); got != "" {
		t.Fatalf("from an agent: %q", got)
	}
	if err := os.Unsetenv("ORCH_TASK_ID"); err != nil {
		t.Fatal(err)
	}
	if s := choice.Describe(telemetryConditions(true, false, nil)); !s.Notice {
		t.Fatalf("nobody read it, so it is still due: %+v", s)
	}

	got := noticeRun(t, "", true, "status")
	for _, want := range []string{reportNoticeStart, "Never your code, prompts, names or paths.", "`orch telemetry off`"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notice = %q, want %q", got, want)
		}
	}
	if strings.Count(strings.TrimSpace(got), "\n") != 0 {
		t.Errorf("the notice is one line: %q", got)
	}
	if again := noticeRun(t, "", true, "status"); again != "" {
		t.Errorf("told twice: %q", again)
	}
}

func TestReportNoticeNeedsADestination(t *testing.T) {
	personHome(t)
	t.Setenv("CI", "")
	if got := noticeRun(t, "", true, "status"); got != "" {
		t.Errorf("a test build has no collector: %q", got)
	}
}

// Both notes due: one now, the other on a later run.
func TestOneTelemetryNoteInARun(t *testing.T) {
	personHome(t)
	t.Setenv("CI", "")
	allowTracking(t)
	withCollector(t)

	const older = "usageEndpoint"
	// This project turns nothing off: enabled: true is the old usage setting.
	first := noticeRun(t, projectOn, true, "status")
	if !strings.Contains(first, reportNoticeStart) || strings.Contains(first, older) {
		t.Fatalf("first run: %q", first)
	}
	second := noticeRun(t, projectOn, true, "status")
	if strings.Contains(second, reportNoticeStart) || !strings.Contains(second, older) {
		t.Fatalf("second run: %q", second)
	}
}

// `on` shows the notice itself and counts as having shown it.
func TestTelemetryOnShowsTheNotice(t *testing.T) {
	personHome(t)
	t.Setenv("CI", "")
	allowTracking(t)
	t.Chdir(t.TempDir())
	withCollector(t)

	out, err := telemetryCmd(t, true, "on")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, reportNoticeStart) || !strings.Contains(out, "Sent from here: yes") {
		t.Errorf("on: %q", out)
	}
	if got := noticeRun(t, projectOn, true, "telemetry", "on"); got != "" {
		t.Errorf("after `on`, the same run says nothing more: %q", got)
	}
}

func TestTelemetryOnWithNowhereToSend(t *testing.T) {
	personHome(t)
	t.Chdir(t.TempDir())
	out, err := telemetryCmd(t, true, "on")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, reportNoticeStart) {
		t.Errorf("nothing can be sent, so nothing is promised: %q", out)
	}
}
