package ocrtool

import (
	"path/filepath"
	"testing"
)

func TestHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, err := Home(); err != nil || got != filepath.Join(home, ".orch", "ocr") {
		t.Fatalf("got %q, %v", got, err)
	}
	// A folder wherever orch happens to be would be the project's to fill.
	t.Setenv("HOME", "relative")
	if got, err := Home(); err == nil {
		t.Fatalf("got %q", got)
	}
}
