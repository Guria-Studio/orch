package state

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// firstCompatChecked is the first migration that D9 rule (3) of
// docs/arch/002-remote-workspace.md applies to. 001–017 are frozen: they
// already shipped, and some (015) rebuild tables.
const firstCompatChecked = 18

var (
	lineComment  = regexp.MustCompile(`(?m)--[^\n]*`)
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	dropTable    = regexp.MustCompile(`^DROP\s+TABLE\b`)
	alterRename  = regexp.MustCompile(`^ALTER\s+TABLE\s+\S+\s+RENAME\b`)
	alterDrop    = regexp.MustCompile(`^ALTER\s+TABLE\s+\S+\s+DROP\b`)
	alterAdd     = regexp.MustCompile(`^ALTER\s+TABLE\s+\S+\s+ADD\b`)
	notNull      = regexp.MustCompile(`\bNOT\s+NULL\b`)
	hasDefault   = regexp.MustCompile(`\bDEFAULT\b`)
)

// compatViolations returns one message per statement in sql that an older
// orch's statements could not survive: dropping or renaming a table or a
// column, or adding a NOT NULL column with no DEFAULT (an older INSERT does
// not name it and fails). Comments are ignored. It is a statement-level
// check, not a SQL parser: a ';' inside a string literal is not handled, and
// no migration has one.
func compatViolations(sql string) []string {
	sql = blockComment.ReplaceAllString(sql, " ")
	sql = lineComment.ReplaceAllString(sql, " ")
	var out []string
	for _, stmt := range strings.Split(sql, ";") {
		s := strings.ToUpper(strings.Join(strings.Fields(stmt), " "))
		switch {
		case s == "":
		case dropTable.MatchString(s):
			out = append(out, "drops a table: "+s)
		case alterRename.MatchString(s):
			out = append(out, "renames a table or column: "+s)
		case alterDrop.MatchString(s):
			out = append(out, "drops a column: "+s)
		case alterAdd.MatchString(s) && notNull.MatchString(s) && !hasDefault.MatchString(s):
			out = append(out, "adds a NOT NULL column without a DEFAULT: "+s)
		}
	}
	return out
}

func TestCompatFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "compat", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no compat fixtures found (err %v)", err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		body, err := os.ReadFile(f) // #nosec G304 -- our own testdata
		if err != nil {
			t.Fatal(err)
		}
		got := compatViolations(string(body))
		switch {
		case strings.HasPrefix(name, "reject_"):
			if len(got) == 0 {
				t.Errorf("%s must be rejected and was accepted", name)
			}
		case strings.HasPrefix(name, "accept_"):
			if len(got) != 0 {
				t.Errorf("%s must be accepted, got %v", name, got)
			}
		default:
			t.Errorf("fixture %s must start with reject_ or accept_", name)
		}
	}
}

// TestMigrationsStayForwardCompatible is rule (3) of decision D9: an older
// `orch run` keeps its statements working on a database a newer orch
// migrated, so migrations from 018 on only add.
func TestMigrationsStayForwardCompatible(t *testing.T) {
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < firstCompatChecked-1 {
		t.Fatalf("only %d migrations loaded", len(ms))
	}
	for _, m := range ms {
		if m.version < firstCompatChecked {
			continue
		}
		for _, v := range compatViolations(m.sql) {
			t.Errorf("%s %s (D9 rule 3: migrations stay forward-compatible; add a column or table instead, see .orch/knowledge)", m.name, v)
		}
	}
}
