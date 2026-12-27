package choice_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

func gone(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err != nil
}

// Dropping what waits takes the queue and the crash files, and nothing else.
func TestDropWaiting(t *testing.T) {
	dir := home(t)
	queued := filepath.Join(dir, telemetry.DataDir, telemetry.QueueDir, "a.json")
	crash := filepath.Join(dir, telemetry.DataDir, telemetry.CrashDir, "p1")
	keep := []string{
		filepath.Join(dir, telemetry.DataDir, telemetry.LastSentFile),
		filepath.Join(dir, telemetry.ChoiceFile),
		filepath.Join(dir, "install_id"),
	}
	for _, p := range append([]string{queued, crash}, keep...) {
		put(t, p, "x", 0o600)
	}
	if err := choice.DropWaiting(); err != nil {
		t.Fatal(err)
	}
	if !gone(t, queued) || !gone(t, crash) {
		t.Error("something is still waiting")
	}
	for _, p := range keep {
		if gone(t, p) {
			t.Errorf("%s was removed", p)
		}
	}
}
