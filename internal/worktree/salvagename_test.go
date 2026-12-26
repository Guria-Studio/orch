package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Two salvages of a task within one second keep two branches.
func TestASalvageNameAlreadyTakenGetsASuffix(t *testing.T) {
	m := NewManager(newTestRepo(t), false)
	m.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	var kept []string
	for _, file := range []string{"one", "two", "three", "four"} {
		wt, salvaged, err := m.Create("T-1", "main")
		if err != nil {
			t.Fatal(err)
		}
		if salvaged != "" {
			kept = append(kept, salvaged)
		}
		if err := os.WriteFile(filepath.Join(wt, file), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, wt, "add", "-A")
		runGit(t, wt, "commit", "-q", "-m", file)
		if err := m.Remove("T-1"); err != nil {
			t.Fatal(err)
		}
	}
	const name = "orch/T-1-salvage-20260102T030405Z"
	if got, want := strings.Join(kept, " "), name+" "+name+"-02 "+name+"-03"; got != want {
		t.Fatalf("kept on %s, want %s", got, want)
	}
	for i, file := range []string{"one", "two", "three"} {
		if got := strings.TrimSpace(runGit(t, m.root, "log", "-1", "--format=%s", kept[i])); got != file {
			t.Errorf("%s holds %q, want %q", kept[i], got, file)
		}
		if id, ok := SalvageTaskID(kept[i]); !ok || id != "T-1" {
			t.Errorf("SalvageTaskID(%s) = %q, %v", kept[i], id, ok)
		}
	}
}
