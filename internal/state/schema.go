package state

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
)

// SchemaAt is the schema version of the database at path and the one this orch
// writes, read the way ReadStatuses reads: nothing is created, migrated or
// changed. A missing file is an fs.ErrNotExist.
//
// It is for a reader that must not write (`orch wait`): Open migrates a
// database whose version is below known.
func SchemaAt(ctx context.Context, path string) (version, known int, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, 0, fmt.Errorf("resolve %q: %w", path, err)
	}
	address, err := readOnlyDSN(abs)
	if err != nil {
		return 0, 0, fmt.Errorf("find %q: %w", abs, err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		return 0, 0, err
	}
	db, err := sql.Open("sqlite", address)
	if err != nil {
		return 0, 0, fmt.Errorf("open %q read only: %w", abs, err)
	}
	defer func() { _ = db.Close() }()
	if version, err = schemaVersion(ctx, db); err != nil {
		return 0, 0, fmt.Errorf("%q: %w", abs, err)
	}
	return version, len(migrations), nil
}
