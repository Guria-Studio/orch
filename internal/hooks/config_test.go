package hooks

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func file(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hooks.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

const one = "hooks:\n  - events: [needs_attention, run_ended]\n    command: [/usr/local/bin/my-notify, --quiet]\n"

func TestLoadNoFile(t *testing.T) {
	got, warnings := Load(filepath.Join(t.TempDir(), "hooks.yaml"))
	if got != nil || warnings != nil {
		t.Errorf("Load = %v, %q", got, warnings)
	}
}

func TestLoadAHook(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o644} {
		got, warnings := Load(file(t, one, mode))
		want := []Hook{{
			Events:   []string{NeedsAttention, RunEnded},
			Command:  []string{"/usr/local/bin/my-notify", "--quiet"},
			TimeoutS: 30,
		}}
		if !reflect.DeepEqual(got, want) || warnings != nil {
			t.Errorf("mode %v: Load = %+v, %q", mode, got, warnings)
		}
	}
}

func TestLoadAnEmptyFile(t *testing.T) {
	for _, body := range []string{"", "# nothing yet\n", "hooks: []\n"} {
		if got, warnings := Load(file(t, body, 0o600)); got != nil || warnings != nil {
			t.Errorf("%q: Load = %v, %q", body, got, warnings)
		}
	}
}

func TestLoadIgnoresTheFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		path func(t *testing.T) string
		why  string
	}{
		{"writable by group", func(t *testing.T) string { return file(t, one, 0o620) }, "writable by group or others"},
		{"writable by others", func(t *testing.T) string { return file(t, one, 0o602) }, "writable by group or others"},
		{"a symlink", func(t *testing.T) string {
			link := filepath.Join(t.TempDir(), "hooks.yaml")
			if err := os.Symlink(file(t, one, 0o600), link); err != nil {
				t.Fatal(err)
			}
			return link
		}, "not a regular file"},
		{"a directory", func(t *testing.T) string { return t.TempDir() }, "not a regular file"},
		{"a pipe", func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "hooks.yaml")
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		}, "not a regular file"},
		{"not yaml", func(t *testing.T) string { return file(t, "hooks: [", 0o600) }, "does not parse"},
		{"an unknown key", func(t *testing.T) string { return file(t, one+"    timeout: 5\n", 0o600) }, "does not parse"},
		{"a second document", func(t *testing.T) string { return file(t, one+"---\n"+one, 0o600) }, "does not parse"},
		{"another owner", func(t *testing.T) string {
			if os.Geteuid() == 0 {
				t.Skip("root owns /etc/hosts")
			}
			return "/etc/hosts"
		}, "another user"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, warnings := Load(tc.path(t))
			if got != nil || len(warnings) != 1 || !strings.Contains(warnings[0], tc.why) {
				t.Errorf("Load = %v, %q; want no hooks and one warning saying %q", got, warnings, tc.why)
			}
		})
	}
}

func TestLoadSkipsAnEntry(t *testing.T) {
	for _, tc := range []struct{ name, entry, why string }{
		{"relative program", "events: [run_ended]\n    command: [notify]", "absolute path"},
		{"dot program", "events: [run_ended]\n    command: [./notify]", "absolute path"},
		{"no command", "events: [run_ended]", "absolute path"},
		{"unknown event", "events: [run_ended, done]\n    command: [/bin/true]", `unknown event "done"`},
		{"no event", "command: [/bin/true]", "no event"},
		{"an escape in an event", "events: [\"\\e[2J\"]\n    command: [/bin/true]", `unknown event "\x1b[2J"`},
	} {
		body := "hooks:\n  - " + tc.entry + "\n  - events: [agent_cut]\n    command: [/bin/true]\n"
		got, warnings := Load(file(t, body, 0o600))
		if len(got) != 1 || got[0].Events[0] != AgentCut {
			t.Errorf("%s: hooks = %+v, want only the good one", tc.name, got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], tc.why) || strings.ContainsRune(warnings[0], 0x1b) {
			t.Errorf("%s: warnings = %q, want one saying %q", tc.name, warnings, tc.why)
		}
	}
}

func TestLoadTimeout(t *testing.T) {
	for set, want := range map[string]time.Duration{
		"":                   30 * time.Second,
		"timeout_s: 0":       30 * time.Second,
		"timeout_s: -4":      30 * time.Second,
		"timeout_s: 5":       5 * time.Second,
		"timeout_s: 300":     300 * time.Second,
		"timeout_s: 1000000": 300 * time.Second,
	} {
		got, warnings := Load(file(t, one+"    "+set+"\n", 0o600))
		if len(got) != 1 || got[0].Timeout() != want {
			t.Errorf("%q: Load = %+v, %q; want %v", set, got, warnings, want)
		}
	}
}

func TestEveryEventOfTheTableIsKnown(t *testing.T) {
	want := []string{"needs_attention", "agent_cut", "task_handed_over", "server_down", "server_back", "run_ended"}
	if !reflect.DeepEqual(Events, want) {
		t.Errorf("Events = %v", Events)
	}
}

func TestPathIsUnderHome(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	if p, err := Path(); err != nil || p != "/home/u/.orch/hooks.yaml" {
		t.Errorf("Path = %q, %v", p, err)
	}
}
