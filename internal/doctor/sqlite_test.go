package doctor

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

func TestCheckSQLiteOpensFreshDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orch.db")
	c := CheckSQLite(context.Background(), path)
	if c.Status != StatusOK {
		t.Errorf("c = %+v, want ok", c)
	}
}

func TestCheckSQLiteErrorsOnUnwritablePath(t *testing.T) {
	// A path whose parent is a file (not a directory) can never be created.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := CheckSQLite(context.Background(), filepath.Join(blocker, "orch.db"))
	if c.Status != StatusError {
		t.Errorf("c = %+v, want error", c)
	}
}

// orch.db is the only copy of a project's runtime state, so no remedy may cost
// the reader that file. `orch migrate` is no way out either: it opens the same
// database first and fails with the same error.
func assertKeepsTheDatabase(t *testing.T, remedy string) {
	t.Helper()
	for _, bad := range []string{"delete", "remove", "re-create", "recreate", "orch migrate"} {
		if strings.Contains(strings.ToLower(remedy), bad) {
			t.Errorf("remediation = %q, must not say %q", remedy, bad)
		}
	}
}

func TestCheckSQLiteSaysToUpgradeForANewerDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "orch.db")
	db, _, err := state.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 9999"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	c := CheckSQLite(ctx, path)
	if c.Status != StatusError {
		t.Errorf("status = %v, want error", c.Status)
	}
	assertKeepsTheDatabase(t, c.Remediation)
	if want := "Upgrade orch (`orch upgrade`)."; c.Remediation != want {
		t.Errorf("remediation = %q, want %q and nothing else", c.Remediation, want)
	}
}

func TestCheckSQLiteKeepsAFileThatIsNotADatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orch.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database\n", 512)), 0o600); err != nil {
		t.Fatal(err)
	}
	c := CheckSQLite(context.Background(), path)
	if c.Status != StatusError {
		t.Errorf("status = %v, want error", c.Status)
	}
	assertKeepsTheDatabase(t, c.Remediation)
	for _, want := range []string{path, "permissions", "free disk space", "copy it", "-wal"} {
		if !strings.Contains(c.Remediation, want) {
			t.Errorf("remediation = %q, want it to mention %q", c.Remediation, want)
		}
	}
	if strings.Contains(c.Remediation, "pgrade") {
		t.Errorf("remediation = %q, an upgrade does not repair this file", c.Remediation)
	}
}
