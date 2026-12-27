package choice_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// A HOME inside the project being worked on supplies neither the choice nor
// the collector: those files are the project's, not the person's.
func TestLoadRefusesAFileInsideTheProject(t *testing.T) {
	project := t.TempDir()
	put(t, filepath.Join(project, "tasks.json"), "{}", 0o600)
	t.Setenv("HOME", project)
	put(t, filepath.Join(project, ".orch", "telemetry.json"), `{"noticeVersion":1,"endpoint":"https://k@host.example/1"}`, 0o600)
	sub := filepath.Join(project, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, sub} {
		t.Chdir(dir)
		if c, err := choice.Load(); err == nil || c.Endpoint != "" || c.NoticeVersion != 0 {
			t.Errorf("from %s: %+v, %v", dir, c, err)
		}
	}
	t.Chdir(t.TempDir())
	if _, err := choice.Load(); err != nil {
		t.Errorf("from elsewhere: %v", err)
	}
}
