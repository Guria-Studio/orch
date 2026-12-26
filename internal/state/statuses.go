package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// ReadStatuses reads the runtime status of projectID's tasks from the database
// at path, by task id. It does not create the database, migrate it or change
// what it holds. It is for a reader that must work on any project, also one
// that never ran, and that has no business upgrading its database. Everything
// else opens it with Open.
//
// With no -wal next to the file, it leaves the folder as it was. With one,
// SQLite may write or make the -shm, as after a run that was killed, and both
// can stay behind when the run that had them closes during the read. Neither
// matters to the next reader or writer.
//
// A missing file is no statuses and no error. A file that cannot be read, or
// that has no tasks_runtime table, is an error. The table and the columns are
// those of migration 001, so any schema version is read.
func ReadStatuses(ctx context.Context, path, projectID string) (map[string]model.Status, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", path, err)
	}
	address, err := readOnlyDSN(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find %q: %w", abs, err)
	}
	db, err := sql.Open("sqlite", address)
	if err != nil {
		return nil, fmt.Errorf("open %q read only: %w", abs, err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(ctx, `SELECT task_id, status FROM tasks_runtime WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the statuses in %q: %w", abs, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]model.Status{}
	for rows.Next() {
		var id string
		var status model.Status
		if err := rows.Scan(&id, &status); err != nil {
			return nil, fmt.Errorf("read the statuses in %q: %w", abs, err)
		}
		out[id] = status
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the statuses in %q: %w", abs, err)
	}
	return out, nil
}

// readOnlyDSN is the address that opens the database at abs without creating or
// changing it. The error is fs.ErrNotExist when there is none.
//
// mode=ro alone leaves files behind: on a WAL database that nobody has open,
// SQLite still makes an empty -wal and -shm, and a read-only connection leaves
// them behind. With no -wal there is nothing to read but the file itself, and
// immutable=1 says so: no side files and no locks. A writer that opens the
// database in the middle of the read is the one case it does not cover, for
// the milliseconds of one SELECT. With a -wal the last writes may be only
// there, so it is read, next to whoever is writing.
func readOnlyDSN(abs string) (string, error) {
	// The same file as Open, whatever it takes the path for: SQLite decodes
	// %XX in the address, and ends the path at the first "?" or "#".
	address := dsn(abs, false)
	address = address[:strings.IndexAny(address, "?#")]
	file := strings.TrimPrefix(address, "file:")
	if decoded, err := url.PathUnescape(file); err == nil {
		file = decoded
	}
	// SQLite puts the -wal next to the real file, not next to a link to it.
	file, err := filepath.EvalSymlinks(file)
	if err != nil {
		return "", err
	}

	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(1000)")
	if _, err := os.Stat(file + "-wal"); errors.Is(err, fs.ErrNotExist) {
		q.Set("immutable", "1")
	}
	return address + "?" + q.Encode(), nil
}
