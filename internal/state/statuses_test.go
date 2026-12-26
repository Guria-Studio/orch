package state

import (
	"bytes"
	"context"
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// addStatuses writes one runtime row per pair, straight into the table: these
// tests are about reading a file, whoever wrote it.
func addStatuses(t *testing.T, db *sql.DB, project string, idStatus ...string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO projects (project_id, project_root, created_at) VALUES (?, '/p', '2026-01-01T00:00:00Z')`, project); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(idStatus); i += 2 {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO tasks_runtime (project_id, task_id, status, updated_at) VALUES (?, ?, ?, '2026-01-01T00:00:00Z')`,
			project, idStatus[i], idStatus[i+1]); err != nil {
			t.Fatal(err)
		}
	}
}

// folder is what is in dir: each entry's name and content.
func folder(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = nil
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = body
	}
	return out
}

// sameFolder fails when dir is not as it was: a file more, one less, or one
// with another content.
func sameFolder(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	after := folder(t, dir)
	if !maps.EqualFunc(before, after, bytes.Equal) {
		t.Errorf("the folder changed: had %v, has %v (or a file's content is another)",
			slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
	}
}

func wantStatuses(t *testing.T, path, project string, want map[string]model.Status) {
	t.Helper()
	got, err := ReadStatuses(context.Background(), path, project)
	if err != nil {
		t.Fatalf("ReadStatuses: %v", err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("ReadStatuses = %v, want %v", got, want)
	}
}

// A database nobody has open. SQLite's mode=ro alone leaves an orch.db-wal and
// an orch.db-shm next to it.
func TestReadStatusesLeavesTheFolderAsItWas(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orch.db")
	db, _, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	addStatuses(t, db.write, "p", "A", "done", "B", "in-progress")
	addStatuses(t, db.write, "other", "A", "blocked", "C", "todo")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	before := folder(t, dir)
	wantStatuses(t, path, "p", map[string]model.Status{"A": model.StatusDone, "B": model.StatusInProgress})
	wantStatuses(t, path, "nobody", map[string]model.Status{})
	sameFolder(t, dir, before)
}

// While a run has the database open, what it wrote last is only in the -wal.
func TestReadStatusesSeesALiveRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orch.db")
	db, _, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	addStatuses(t, db.write, "p", "A", "done")

	wantStatuses(t, path, "p", map[string]model.Status{"A": model.StatusDone})

	// And the run goes on.
	if _, err := db.write.ExecContext(context.Background(), `UPDATE tasks_runtime SET status = 'todo'`); err != nil {
		t.Fatalf("the run cannot write after the read: %v", err)
	}
	wantStatuses(t, path, "p", map[string]model.Status{"A": model.StatusTodo})
}

// SQLite puts the -wal next to the file a link points to. Looked for next to
// the link, there would seem to be none, and the last writes would be missed.
func TestReadStatusesFollowsALinkToALiveDatabase(t *testing.T) {
	target := filepath.Join(t.TempDir(), "orch.db")
	db, _, err := Open(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	link := filepath.Join(t.TempDir(), "orch.db")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	addStatuses(t, db.write, "p", "A", "done")

	wantStatuses(t, link, "p", map[string]model.Status{"A": model.StatusDone})
}

func TestReadStatusesWithNoDatabase(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{filepath.Join(dir, "orch.db"), filepath.Join(dir, "state", "p", "orch.db")} {
		got, err := ReadStatuses(context.Background(), path, "p")
		if err != nil || len(got) != 0 {
			t.Errorf("ReadStatuses(%s) = %v, %v; want no statuses and no error", path, got, err)
		}
	}
	sameFolder(t, dir, map[string][]byte{})
}

// Open would migrate it.
func TestReadStatusesOfAnOldSchemaLeavesItOld(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "orch.db")
	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyMigrations(ctx, old, all[:1]); err != nil {
		t.Fatal(err)
	}
	if v, err := schemaVersion(ctx, old); err != nil || v != 1 {
		t.Fatalf("the fixture is at version %d (%v), want 1", v, err)
	}
	addStatuses(t, old, "p", "A", "done")
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	before := folder(t, dir)
	wantStatuses(t, path, "p", map[string]model.Status{"A": model.StatusDone})
	sameFolder(t, dir, before)

	again, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if v, err := schemaVersion(ctx, again); err != nil || v != 1 {
		t.Errorf("the database is at version %d (%v) after the read, want 1", v, err)
	}
}

func TestReadStatusesReportsWhatItCannotRead(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		make func(t *testing.T, path string)
	}{
		{"not a database", func(t *testing.T, path string) {
			if err := os.WriteFile(path, bytes.Repeat([]byte("not a database\n"), 100), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"an empty file", func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"the database of something else", func(t *testing.T, path string) {
			db, err := sql.Open("sqlite", dsn(path, true))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `CREATE TABLE notes (body TEXT)`); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "orch.db")
			c.make(t, path)
			before := folder(t, dir)
			if got, err := ReadStatuses(ctx, path, "p"); err == nil {
				t.Errorf("ReadStatuses = %v and no error", got)
			}
			sameFolder(t, dir, before)
		})
	}
}

// A folder's name goes into SQLite's file: address, where "%", "?" and "#"
// mean something. Whatever file Open takes such a path for, this reads it.
func TestReadStatusesReadsTheFileOpenWrote(t *testing.T) {
	// Not each subtest's own: its name, "#" included, would be part of the path.
	root := t.TempDir()
	for i, name := range []string{"plain", "with space", "50%20off", "what?", "a#b"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, strconv.Itoa(i))
			// "50 off" is the folder that "50%20off" decodes to.
			if err := os.MkdirAll(filepath.Join(dir, "50 off"), 0o750); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name, "orch.db")
			before := folder(t, dir)
			if got, err := ReadStatuses(context.Background(), path, "p"); err != nil || len(got) != 0 {
				t.Errorf("before there is a database: %v, %v; want no statuses and no error", got, err)
			}
			sameFolder(t, dir, before)

			db, _, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			id := "T" + strconv.Itoa(i)
			addStatuses(t, db.write, "p", id, "done")
			want := map[string]model.Status{id: model.StatusDone}
			wantStatuses(t, path, "p", want)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			wantStatuses(t, path, "p", want)
		})
	}
}
