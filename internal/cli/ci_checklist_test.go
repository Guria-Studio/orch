package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/guard"
)

// The checklist of a checkout is the pull request's to write.
func TestCIReviewChecklistStaysInTheCheckout(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secrets")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(wd, "review.md")); err != nil {
		t.Fatal(err)
	}
	var no *guard.Refused
	if got, err := readChecklist(wd, "review.md"); !errors.As(err, &no) {
		t.Errorf("a link out: %q, %v", got, err)
	}
	// What the workflow names outside is its own choice.
	if got, err := readChecklist(wd, outside); err != nil || string(got) != "private" {
		t.Errorf("a named path: %q, %v", got, err)
	}
}
