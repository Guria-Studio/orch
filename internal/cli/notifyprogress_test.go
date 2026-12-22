package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/config"
)

// `orch notify progress on|off|status` (#625): the switch is the config key,
// written with config.Set so the operator's comments stay; with no webhook
// it still writes and says the report goes to the run's output only.
func TestNotifyProgressOnOff(t *testing.T) {
	root, common := newTestProject(t)
	writeConfig(t, root, "# my notes\nnotifications:\n  timeout_s: 5 # keep this\n")
	path := filepath.Join(root, ".orchestrator", "config.yaml")
	progress := func() config.ProgressReport {
		t.Helper()
		res, err := config.Load(path, root)
		if err != nil {
			t.Fatal(err)
		}
		return res.Config.Notifications.Progress
	}
	run := func(args ...string) string {
		t.Helper()
		return captureStdout(t, func() {
			if got := cli.Run("v-test", append(append([]string{"notify", "progress"}, args...), common...)); got != 0 {
				t.Errorf("notify progress %v: exit %d, want 0", args, got)
			}
		})
	}

	if out := run("status"); !strings.Contains(out, "off (never asked)") {
		t.Errorf("status before any answer = %q, want it to say off (never asked)", out)
	}
	out := run("on")
	if p := progress(); !p.Enabled || !p.Asked {
		t.Errorf("after on: %+v, want enabled", p)
	}
	if !strings.Contains(out, "no webhook is configured") || !strings.Contains(out, "every 3 min") {
		t.Errorf("on without a webhook said %q; want the interval and that nothing goes to a channel", out)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "# my notes") || !strings.Contains(string(body), "# keep this") {
		t.Errorf("the operator's comments were lost:\n%s", body)
	}
	if out := run("status"); !strings.Contains(out, "on, every 3 min") {
		t.Errorf("status after on = %q", out)
	}
	if out := run("off"); !strings.Contains(out, "off") {
		t.Errorf("off said %q", out)
	}
	if p := progress(); p.Enabled || !p.Asked {
		t.Errorf("after off: %+v, want off and answered", p)
	}
}

func TestNotifyProgressOnNamesTheChannel(t *testing.T) {
	root, common := newTestProject(t)
	writeConfig(t, root, "notifications:\n  discord_webhook: http://127.0.0.1:1/hook\n")
	out := captureStdout(t, func() {
		if got := cli.Run("v-test", append([]string{"notify", "progress", "on"}, common...)); got != 0 {
			t.Errorf("exit %d, want 0", got)
		}
	})
	if !strings.Contains(out, "to Discord and the output of `orch run`") || strings.Contains(out, "no webhook") {
		t.Errorf("on with a Discord webhook said %q", out)
	}
}

func TestNotifyProgressRefusesAnotherWord(t *testing.T) {
	_, common := newTestProject(t)
	if got := cli.Run("v-test", append([]string{"notify", "progress", "maybe"}, common...)); got == 0 {
		t.Error("notify progress maybe exited 0")
	}
}
