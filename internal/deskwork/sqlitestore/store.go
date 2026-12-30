// Package sqlitestore keeps worklists in one SQLite file, which any number of
// musher processes on this machine use at once.
//
// There is no daemon and no lock of our own. Each change is one transaction that
// takes SQLite's write lock before it reads (BEGIN IMMEDIATE), so what it read is
// still true when it writes. A process that is killed halfway leaves a journal,
// and the next one to open the file rolls it back. The default rollback journal
// is used and not WAL, which keeps a second file that has to be shared memory. Store.begin
// says how a process waits for the lock.
package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	// The driver, in pure Go: the CLI is built without cgo.
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

const (
	dirMode  = 0o700
	fileMode = 0o600

	// patience is how long a transaction waits for others to finish. A change
	// takes milliseconds, so only a machine in trouble gets near it.
	patience = 15 * time.Second

	// pause is how long it waits on average from one try to the next, and is at most
	// half as long again.
	pause = 5 * time.Millisecond

	// turn is how long a store that has written leaves the file to others before it
	// writes again. It is longer than any pause, so whoever waits has a try in it.
	turn = 2 * pause
)

// Store implements deskwork.Store.
type Store struct {
	path string
	db   *sql.DB

	// wrote is when the last change here was over. Only who has the connection may use it.
	wrote time.Time
}

var _ deskwork.Store = (*Store)(nil)

// Open opens the file at path, and makes it when there is none. Only this user
// can read it.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := prepare(path); err != nil {
		return nil, err
	}

	return open(ctx, path)
}

// OpenExisting opens the file at path for somebody who only looks. With no file
// there is nothing to see: found is false, and none is made.
func OpenExisting(ctx context.Context, path string) (store *Store, found bool, err error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil, false, nil
		}

		return nil, false, repoerrors.Errorf("look for the worklist file: %w", statErr)
	}

	store, err = open(ctx, path)

	return store, err == nil, err
}

func open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", dataSource(path))
	if err != nil {
		return nil, repoerrors.Errorf("open the worklist file: %w", err)
	}

	// One connection: a process does one thing at a time to its worklist.
	db.SetMaxOpenConns(1)

	store := &Store{path: path, db: db}

	if err := store.migrate(ctx); err != nil {
		_ = db.Close() //nolint:errcheck // the migration's error says what is wrong

		return nil, err
	}

	return store, nil
}

// dataSource names the file as an SQLite URI, in which a path may hold any
// character. foreign_keys is off by default for each connection.
func dataSource(path string) string {
	location := filepath.ToSlash(path)
	if !strings.HasPrefix(location, "/") {
		location = "/" + location // C:/Users/... is file:///C:/Users/...
	}

	uri := url.URL{Scheme: "file", Path: location, RawQuery: strings.Join([]string{
		"mode=rw",
		"_txlock=immediate",
		"_pragma=" + wait(patience),
		"_pragma=foreign_keys(1)",
	}, "&")}

	return uri.String()
}

// wait is the pragma for how long SQLite itself waits for a lock.
func wait(most time.Duration) string {
	return "busy_timeout(" + strconv.FormatInt(most.Milliseconds(), 10) + ")"
}

// prepare makes the directory and an empty file with their modes, before SQLite
// would make the file with the modes of the umask. SQLite gives its journal the
// file's mode.
func prepare(path string) error {
	dir := filepath.Dir(path)

	if err := safeio.MkdirAll(dir, dirMode); err != nil {
		return repoerrors.Errorf("make the worklist directory: %w", err)
	}

	file, err := safeio.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return repoerrors.Errorf("make the worklist file: %w", err)
	}

	if err := file.Close(); err != nil {
		return repoerrors.Errorf("make the worklist file: %w", err)
	}

	if runtime.GOOS == "windows" {
		return nil // a user's own directories are private there, and modes mean nothing
	}

	// A directory that was there may be a mount somebody else owns. The file's
	// own mode is what keeps the work private.
	_ = os.Chmod(dir, dirMode) //nolint:errcheck,gosec // see above; a directory needs its x bit

	if err := os.Chmod(path, fileMode); err != nil {
		return repoerrors.Errorf("make the worklist file private: %w", err)
	}

	return nil
}

// Close closes the file.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return repoerrors.Errorf("close the worklist file: %w", err)
	}

	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	// Looking first keeps readers from queueing for the write lock.
	version := 0

	if err := s.transact(ctx, true, func(_ *sql.Tx, found int) error {
		version = found

		return nil
	}); err != nil || version >= unconnected {
		return err
	}

	return s.transact(ctx, false, func(tx *sql.Tx, done int) error { // another process may have been first
		return raise(ctx, tx, done, unconnected)
	})
}

// raise brings the file from one version to another. A file that has it already,
// or a later one, stays as it is.
func raise(ctx context.Context, tx *sql.Tx, from, target int) error {
	if from >= target {
		return nil
	}

	for _, migration := range migrations[from:target] {
		if _, err := tx.ExecContext(ctx, migration); err != nil {
			return repoerrors.Errorf("prepare the worklist file: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(target)); err != nil {
		return repoerrors.Errorf("prepare the worklist file: %w", err)
	}

	return nil
}

// transact runs work in a transaction, and tells it the file's version. One that only
// reads does not take the write lock.
func (s *Store) transact(ctx context.Context, readOnly bool, work func(tx *sql.Tx, version int) error) error {
	// There is one, so nothing else here uses the file until this is over.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return repoerrors.Errorf("open the worklist: %w", err)
	}
	defer conn.Close() //nolint:errcheck // it goes back to the pool

	tx, version, err := s.begin(ctx, conn, readOnly)
	if err != nil {
		return err
	}

	if !readOnly {
		defer func() { s.wrote = time.Now() }()
	}

	if err := work(tx, version); err != nil {
		_ = tx.Rollback() //nolint:errcheck // work's error says what is wrong

		return err
	}

	if err := tx.Commit(); err != nil {
		return repoerrors.Errorf("save the worklist: %w", err)
	}

	return nil
}

// begin starts a transaction as soon as no other process is in its way.
//
// SQLite could wait for that itself, but not fairly. After a quarter of a second it looks
// only every 100 ms, while one that came later looks after 1 ms, and one that has just
// written takes the lock again before anybody looks. Beside processes that kept writing, one
// could wait until its patience ran out. Here all look equally often, however long they
// have waited, and one that has just written lets them look first.
func (s *Store) begin(ctx context.Context, conn *sql.Conn, readOnly bool) (tx *sql.Tx, version int, err error) {
	if _, err = conn.ExecContext(ctx, "PRAGMA "+wait(0)); err != nil {
		return nil, 0, repoerrors.Errorf("open the worklist: %w", err)
	}

	var rest time.Duration
	if !readOnly {
		rest = turn - time.Since(s.wrote)
	}

	for until := time.Now().Add(patience); ; {
		if err = backoff.Sleep(ctx, rest); err != nil {
			return nil, 0, repoerrors.Errorf("open the worklist: %w", err)
		}

		tx, version, err = s.try(ctx, conn, readOnly)
		if !isBusy(err) || time.Now().After(until) {
			return tx, version, err
		}

		// Chance keeps it from always looking just when the same other one is writing.
		rest = time.Duration(float64(pause) * (0.5 + backoff.Random()))
	}
}

// try is begin, once.
func (s *Store) try(ctx context.Context, conn *sql.Conn, readOnly bool) (tx *sql.Tx, version int, err error) {
	tx, err = conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return nil, 0, repoerrors.Errorf("open the worklist: %w", err)
	}

	// One that only reads takes its lock here, with the first thing it reads.
	version, err = s.checkVersion(ctx, tx)

	// The commit waits for those who still read. Nobody can start to meanwhile, so there
	// SQLite's own wait is fair. It cannot be tried again: one that fails is rolled back.
	if err == nil {
		if _, err = tx.ExecContext(ctx, "PRAGMA "+wait(patience)); err != nil {
			err = repoerrors.Errorf("open the worklist: %w", err)
		}
	}

	if err != nil {
		_ = tx.Rollback() //nolint:errcheck // err says what is wrong

		return nil, 0, err
	}

	return tx, version, nil
}

// isBusy reports whether another process has the lock that was asked for.
func isBusy(err error) bool {
	const primary = 0xff // the rest of the code says more precisely why

	var failed *sqlite.Error

	return errors.As(err, &failed) && failed.Code()&primary == sqlite3.SQLITE_BUSY
}

// Desks implements deskwork.Store.
func (s *Store) Desks(ctx context.Context) ([]string, error) {
	var desks []string

	err := s.transact(ctx, true, func(tx *sql.Tx, _ int) error {
		rows, err := tx.QueryContext(ctx, "SELECT desk FROM worklists ORDER BY desk")
		if err != nil {
			return repoerrors.Errorf("list the worklists: %w", err)
		}

		desks, err = collect(rows, func(rows *sql.Rows) (desk string, err error) {
			err = rows.Scan(&desk)

			return desk, err //nolint:wrapcheck // collect says what failed
		})

		return err
	})

	return desks, err
}

// Read implements deskwork.Store.
func (s *Store) Read(ctx context.Context, desk string, view func(deskwork.Reader) error) error {
	return s.transact(ctx, true, func(tx *sql.Tx, version int) error {
		return view(&worklist{tx: tx, desk: desk, version: version})
	})
}

// Write implements deskwork.Store.
func (s *Store) Write(ctx context.Context, desk string, change func(deskwork.Writer) error) error {
	return s.transact(ctx, false, func(tx *sql.Tx, version int) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO worklists (desk) VALUES (?) ON CONFLICT DO NOTHING", desk); err != nil {
			return repoerrors.Errorf("open the worklist: %w", err)
		}

		return change(&worklist{tx: tx, desk: desk, version: version})
	})
}

// collect reads every row, and closes them.
func collect[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) ([]T, error) {
	defer rows.Close() //nolint:errcheck // rows.Err has what went wrong

	var found []T

	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, repoerrors.Errorf("read the worklist: %w", err)
		}

		found = append(found, value)
	}

	if err := rows.Err(); err != nil {
		return nil, repoerrors.Errorf("read the worklist: %w", err)
	}

	return found, nil
}
