package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Guria-Studio/orch/internal/cli"
)

// appendTelemetryConfig writes a telemetry block into the fixture project's
// config.yaml, as a project that has one carries it.
func appendTelemetryConfig(t *testing.T, root string, enabled bool, endpoint string) {
	t.Helper()
	path := filepath.Join(root, ".orchestrator", "config.yaml")
	existing, err := os.ReadFile(path) // #nosec G304 -- t.TempDir()-rooted fixture copy
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	block := "\ntelemetry:\n  enabled: " + boolYAML(enabled) + "\n  endpoint: " + endpoint + "\n"
	// #nosec G703 -- path is t.TempDir()-rooted (newTestProject's fixture copy), not caller input.
	if err := os.WriteFile(path, append(existing, []byte(block)...), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func boolYAML(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// writeChoice gives the test its own HOME holding the person's choice on this
// computer, ~/.orch/telemetry.json.
func writeChoice(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".orch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "telemetry.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // past the umask
		t.Fatal(err)
	}
	return home
}

func choiceOn(endpoint string) string {
	return `{"version":1,"usage":true,"usageEndpoint":"` + endpoint + `"}`
}

// collectorServer counts what reaches one collector.
func collectorServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	hits := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	return srv, hits
}

// Whether anything is sent, and where, is the person's choice on this
// computer. A project's config can only turn it off.
func TestTelemetryWhoDecides(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name    string
		project *bool  // telemetry.enabled in the project, nil when unset
		choice  string // "none", "on", "off", "no-endpoint"
		mode    os.FileMode
		sends   bool
		// subfolder runs the command in a folder inside the project.
		subfolder bool
	}{
		{name: "project on, no choice", project: &yes, choice: "none"},
		{name: "project on, choice off", project: &yes, choice: "off", mode: 0o600},
		{name: "project on, choice without endpoint", project: &yes, choice: "no-endpoint", mode: 0o600},
		{name: "project silent, choice on", choice: "on", mode: 0o600, sends: true},
		{name: "project on, choice on", project: &yes, choice: "on", mode: 0o644, sends: true},
		{name: "project off, choice on", project: &no, choice: "on", mode: 0o600},
		{name: "error reports on, usage not asked for", choice: "errors-only", mode: 0o600},
		{name: "project off, run in a subfolder", project: &no, choice: "on", mode: 0o600, subfolder: true},
		{name: "choice others can write", choice: "on", mode: 0o666},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			theirs, theirHits := collectorServer(t)
			mine, myHits := collectorServer(t)
			root, common := newTestProject(t)
			switch tc.choice {
			case "none":
				t.Setenv("HOME", t.TempDir())
			case "on":
				writeChoice(t, choiceOn(mine.URL), tc.mode)
			case "off":
				writeChoice(t, `{"enabled":false,"usage":true,"usageEndpoint":"`+mine.URL+`"}`, tc.mode)
			case "errors-only":
				// Error reports on, with a collector: not the usage ping's.
				writeChoice(t, `{"enabled":true,"endpoint":"`+mine.URL+`"}`, tc.mode)
			case "no-endpoint":
				writeChoice(t, `{"usage":true}`, tc.mode)
			}
			if tc.project != nil {
				appendTelemetryConfig(t, root, *tc.project, theirs.URL)
			}

			args := append([]string{"status"}, common...)
			if tc.subfolder {
				sub := filepath.Join(root, "pkg")
				if err := os.MkdirAll(sub, 0o750); err != nil {
					t.Fatal(err)
				}
				t.Chdir(sub)
				args = []string{"validate"}
			}
			if rc := cli.Run("test", args); rc != 0 && !tc.subfolder {
				t.Fatalf("orch status exit = %d, want 0", rc)
			}
			if got := theirHits.Load(); got != 0 {
				t.Errorf("the project's endpoint saw %d request(s), want none", got)
			}
			if got := myHits.Load(); (got > 0) != tc.sends {
				t.Errorf("the person's endpoint saw %d request(s), want sent=%v", got, tc.sends)
			}
		})
	}
}

// With the choice on, a command run outside any project reports the command
// and no project milestone, and leaves nothing in that directory.
func TestTelemetryOutsideAProject(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
	}))
	defer srv.Close()
	writeChoice(t, choiceOn(srv.URL), 0o600)
	dir := t.TempDir()

	cli.Run("test", []string{"validate", "--project-root", dir})

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || strings.Contains(bodies[0], `"event"`) {
		t.Errorf("collector saw %v, want one command event", bodies)
	}
	if _, err := os.Stat(filepath.Join(dir, ".orchestrator")); !os.IsNotExist(err) {
		t.Errorf("a directory that is no project was written to: %v", err)
	}
}

// The test G8.6 exists to pass: with telemetry off, no request ever
// reaches the collector, whatever else is configured. transport, not
// handler, is what fails the test — a RoundTripper that fires means
// Reporter.Report attempted a send at all, before any question of what
// the collector does with it.
func TestTelemetryDoesNotFireWhenDisabled(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer srv.Close()

	root, common := newTestProject(t)
	t.Setenv("HOME", t.TempDir())
	appendTelemetryConfig(t, root, false, srv.URL)

	if rc := cli.Run("test", append([]string{"status"}, common...)); rc != 0 {
		t.Fatalf("orch status exit = %d, want 0", rc)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("telemetry.enabled: false but the collector saw %d request(s)", got)
	}
}

// DO_NOT_TRACK overrides telemetry.enabled: true unconditionally — the
// standard's whole point, and the one config value a project's own
// config.yaml is not allowed to win against.
func TestTelemetryDoesNotFireUnderDoNotTrack(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer srv.Close()

	_, common := newTestProject(t)
	writeChoice(t, choiceOn(srv.URL), 0o600)
	t.Setenv("DO_NOT_TRACK", "1")

	if rc := cli.Run("test", append([]string{"status"}, common...)); rc != 0 {
		t.Fatalf("orch status exit = %d, want 0", rc)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("DO_NOT_TRACK=1 but the collector saw %d request(s)", got)
	}
}

// The other half: enabled sends exactly one event, and with the fields
// the package doc promises — nothing more (no path, no project id).
func TestTelemetrySendsExactlyOneEventWhenEnabled(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies [][]byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_, common := newTestProject(t)
	writeChoice(t, choiceOn(srv.URL), 0o600)

	for range 2 {
		if rc := cli.Run("test", append([]string{"status"}, common...)); rc != 0 {
			t.Fatalf("orch status exit = %d, want 0", rc)
		}
	}

	// Two commands: two usage events, plus the project's onboarding
	// milestones (#378) on the first only — this fixture has no dispatch, so
	// just project_init.
	mu.Lock()
	defer mu.Unlock()
	var commands []map[string]any
	var milestones []string
	for _, b := range bodies {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("decode %s: %v", b, err)
		}
		if ev, ok := m["event"].(string); ok {
			milestones = append(milestones, ev)
			continue
		}
		commands = append(commands, m)
	}
	if len(commands) != 2 || len(milestones) != 1 || milestones[0] != "project_init" {
		t.Fatalf("collector saw %d usage event(s) and milestones %v, want 2 and [project_init]", len(commands), milestones)
	}
	event := commands[0]

	if event["command"] != "status" {
		t.Errorf("command = %v, want %q", event["command"], "status")
	}
	if success, ok := event["success"].(bool); !ok || !success {
		t.Errorf("success = %v, want true", event["success"])
	}
	if id, ok := event["install_id"].(string); !ok || id == "" {
		t.Errorf("install_id = %q, want a non-empty string", event["install_id"])
	}
	if v, ok := event["version"].(string); !ok || v != "test" {
		t.Errorf("version = %v, want %q (Run's own arg)", event["version"], "test")
	}
	if _, ok := event["os"].(string); !ok {
		t.Errorf("os missing: %v", event)
	}
	if _, ok := event["arch"].(string); !ok {
		t.Errorf("arch missing: %v", event)
	}
	if _, ok := event["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms missing or not a number: %v", event["duration_ms"])
	}

	// The list IS the contract: a path, a project id, or a task id showing
	// up here would be exactly the leak this package's doc comment
	// promises never happens.
	allowed := map[string]bool{
		"install_id": true, "version": true, "os": true, "arch": true,
		"command": true, "duration_ms": true, "success": true,
	}
	for k := range event {
		if !allowed[k] {
			t.Errorf("event carries unexpected field %q: %v", k, event[k])
		}
	}
}
