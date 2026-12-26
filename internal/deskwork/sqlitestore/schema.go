package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// migrations bring a file from one version to the next. The file's user_version
// is how many it has had. They only add: what is on the list outlives the binary
// that wrote it. Never edit one that has shipped; append another.
//
// An item's columns are what the store finds and orders it by. The rest of it is
// in document, as the contract writes it. Adding a field to an item also takes a
// migration, an empty one if need be: a binary that does not know the field
// would drop it when it saves the item, and the version is what stops that.
var migrations = []string{
	`CREATE TABLE worklists (
		desk           TEXT PRIMARY KEY,
		progress_limit INTEGER
	) STRICT;

	CREATE TABLE items (
		desk               TEXT NOT NULL REFERENCES worklists (desk),
		ref                TEXT NOT NULL,
		id                 TEXT NOT NULL UNIQUE,
		phase              TEXT NOT NULL,
		position           TEXT,
		closed_order       INTEGER,
		source_system      TEXT,
		source_external_id TEXT,
		document           TEXT NOT NULL,
		PRIMARY KEY (desk, ref)
	) STRICT;

	CREATE UNIQUE INDEX items_position ON items (desk, position) WHERE position IS NOT NULL;
	CREATE INDEX items_closed ON items (desk, closed_order) WHERE closed_order IS NOT NULL;
	CREATE UNIQUE INDEX items_source ON items (desk, source_system, source_external_id) WHERE source_system IS NOT NULL;

	CREATE TABLE operations (
		seq        INTEGER PRIMARY KEY AUTOINCREMENT,
		id         TEXT NOT NULL UNIQUE,
		desk       TEXT NOT NULL REFERENCES worklists (desk),
		ref        TEXT,
		action     TEXT NOT NULL,
		arguments  TEXT NOT NULL,
		actor_name TEXT NOT NULL,
		actor_role TEXT NOT NULL,
		at         INTEGER NOT NULL,
		generation INTEGER
	) STRICT;

	CREATE INDEX operations_item ON operations (desk, ref, seq);

	CREATE TRIGGER items_are_kept BEFORE DELETE ON items
		BEGIN SELECT RAISE(ABORT, 'work items are never deleted'); END;
	CREATE TRIGGER operations_are_kept BEFORE DELETE ON operations
		BEGIN SELECT RAISE(ABORT, 'the operation log is only added to'); END;
	CREATE TRIGGER operations_are_final BEFORE UPDATE ON operations
		BEGIN SELECT RAISE(ABORT, 'the operation log is only added to'); END;`,

	// An item's source has a title.
	`SELECT 1`,
}

// VersionError is a file that a newer musher has written.
type VersionError struct {
	Path        string
	Found, Know int
}

// Error implements error.
func (e *VersionError) Error() string {
	return fmt.Sprintf("%s has version %d of the worklist file, and this musher knows up to %d", e.Path, e.Found, e.Know)
}

// checkVersion refuses a file from a newer musher, and says whether an older one
// needs migrating. Every transaction asks: another process may have migrated the
// file since this one opened it.
func (s *Store) checkVersion(ctx context.Context, tx *sql.Tx) (version int, err error) {
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, repoerrors.Errorf("read the worklist file's version: %w", err)
	}

	if version > len(migrations) {
		return version, &VersionError{Path: s.path, Found: version, Know: len(migrations)}
	}

	return version, nil
}
