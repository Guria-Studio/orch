package dashboard

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
)

// TestMain quiets slog.Default, which every test server logs to (none sets
// Options.Logger). The error-path tests inject `database is locked` fakes on
// purpose, and their ERROR lines used to fill the output of any failing run
// and read like real SQLite contention (#611). `go test -v` keeps them.
func TestMain(m *testing.M) {
	flag.Parse()
	if !testing.Verbose() {
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	// The skills page reads CODEX_HOME, or ~/.codex without it: not this
	// machine's.
	codex, err := os.MkdirTemp("", "orch-test-codex-")
	if err == nil {
		err = os.Setenv("CODEX_HOME", codex)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tests: no codex home:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(codex)
	os.Exit(code)
}
