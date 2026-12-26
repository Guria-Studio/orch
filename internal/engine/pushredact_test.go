package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/vcs"
)

// The reason a task is blocked with is stored and shown: a push URL's token
// must not be part of it.
func TestAPushErrorsReasonHidesURLCredentials(t *testing.T) {
	f := newCrashFixture(t, nil)
	f.s.Opts.AutoPR = true
	f.s.VCS = &fakeVCS{status: map[string]vcs.CIState{}}
	// Nothing listens on port 1: git is refused at once.
	gitRun(t, f.s.Opts.Cwd, "remote", "set-url", "--push", "origin",
		"https://someone:invented-token-123@127.0.0.1:1/o/r.git")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'new\\n' > feature.txt\n")

	f.runOnce(t)

	row, err := f.db.Task(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(context.Background(), "C-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]any{row, events})
	if err != nil {
		t.Fatal(err)
	}
	stored := string(raw)
	if !strings.Contains(stored, "its work was not pushed") {
		t.Fatalf("the task was not blocked for the push: %s", stored)
	}
	if strings.Contains(stored, "invented-token-123") {
		t.Errorf("the token is stored: %s", stored)
	}
}
