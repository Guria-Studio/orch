// Package capturetest makes a test's computer one where error reports may be
// queued, with a home of its own and no collector.
package capturetest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// Permit returns the new home. A release version may then report from it.
func Permit(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"CI", "DO_NOT_TRACK", "ORCH_IN_RUN", "ORCH_TASK_ID", "ORCH_HOOK_EVENT"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".orch", "telemetry.json"), []byte(`{"noticeVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	capture.Current = func(release, off bool, err error) telemetry.Conditions {
		c := choice.Current(release, off, err)
		c.Testing, c.Destination = false, "https://k@127.0.0.1:1/1"
		return c
	}
	t.Cleanup(func() { capture.Current = choice.Current })
	return home
}

// Queued is each report waiting under home, as "component type code function",
// the function being the last of its stack and short of the module's path.
func Queued(t testing.TB, home string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(home, ".orch", "telemetry", "queue", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f) // #nosec G304 -- a file of the test's home
		if err != nil {
			t.Fatal(err)
		}
		var rec struct {
			Event struct {
				Tags      map[string]string
				Exception struct {
					Values []struct {
						Type       string
						Stacktrace struct{ Frames []struct{ Function string } }
					}
				}
			}
		}
		if err := json.Unmarshal(b, &rec); err != nil {
			t.Fatal(err)
		}
		v, function := rec.Event.Exception.Values[0], ""
		if n := len(v.Stacktrace.Frames); n > 0 {
			function = strings.TrimPrefix(v.Stacktrace.Frames[n-1].Function, "github.com/Guria-Studio/orch/internal/")
		}
		out = append(out, strings.TrimSpace(strings.Join([]string{rec.Event.Tags["component"], v.Type, rec.Event.Tags["code"], function}, " ")))
	}
	slices.Sort(out)
	return out
}
