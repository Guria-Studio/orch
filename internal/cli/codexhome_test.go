package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `install-skills --target codex` writes under CODEX_HOME, or ~/.codex without
// it, so the tests of this package run with one of their own (TestMain).
func TestCodexHomeIsNotThisMachines(t *testing.T) {
	if dir := os.Getenv("CODEX_HOME"); !strings.HasPrefix(filepath.Base(dir), "orch-test-codex-") {
		t.Errorf("CODEX_HOME = %q, want the tests' own temporary folder", dir)
	}
}
