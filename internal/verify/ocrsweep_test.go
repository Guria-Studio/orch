package verify_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/verify"
)

func TestSweepOCRLeftovers(t *testing.T) {
	home, tmp, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", tmp)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	old, fresh := now.Add(-25*time.Hour), now.Add(-time.Hour)
	sessions := filepath.Join(home, ".orch", "ocr", "sessions")

	dir := func(path string, at time.Time) string {
		t.Helper()
		write(t, filepath.Join(path, "file"), "x")
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	gone := []string{
		dir(filepath.Join(tmp, "orch-ocr-123"), old),
		dir(filepath.Join(sessions, "tmp-orch-ocr-123-repo"), old),
	}
	kept := []string{
		dir(filepath.Join(tmp, "orch-ocr-456"), fresh),
		dir(filepath.Join(tmp, "orch-ocr-notes"), old),
		dir(filepath.Join(tmp, "my-orch-ocr-123"), old),
		dir(filepath.Join(sessions, "tmp-orch-ocr-456-repo"), fresh),
		dir(filepath.Join(sessions, "home-my-repo"), old),
		dir(filepath.Join(elsewhere, "kept"), old),
	}
	link := filepath.Join(tmp, "orch-ocr-789")
	if err := os.Symlink(kept[len(kept)-1], link); err != nil {
		t.Fatal(err)
	}

	verify.SweepOCRLeftovers(now)

	for _, path := range gone {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", path, err)
		}
	}
	for _, path := range append(kept, link) {
		if _, err := os.Stat(filepath.Join(path, "file")); err != nil {
			t.Errorf("%s was removed: %v", path, err)
		}
	}
}
