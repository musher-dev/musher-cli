package sqlitestore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deskwork"
)

const desk = "support"

var d2 = deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}

func openStore(t *testing.T, path string) *Store {
	t.Helper()

	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	return store
}

func TestOpenKeepsTheFilePrivate(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no modes")
	}

	// A path may hold what an SQLite URI gives a meaning to.
	dir := filepath.Join(t.TempDir(), "a?b #c%20 é")
	path := filepath.Join(dir, "worklists.db")

	openStore(t, path)

	for name, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}

		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", name, got, want)
		}
	}
}

func TestOpenExistingMakesNothing(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "work", "worklists.db")

	if _, found, err := OpenExisting(t.Context(), path); found || err != nil {
		t.Errorf("OpenExisting() = %v, %v", found, err)
	}

	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("looking made the directory: %v", err)
	}
}

func TestReopenedFileHasTheWork(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "worklists.db")
	first := openStore(t, path)

	added, err := deskwork.New(first, deskwork.Mint{}).Apply(t.Context(), desk, d2, &deskwork.Add{Title: "One"})
	if err != nil {
		t.Fatal(err)
	}

	if err = first.Close(); err != nil {
		t.Fatal(err)
	}

	again, found, err := OpenExisting(t.Context(), path)
	if err != nil || !found {
		t.Fatalf("OpenExisting() = %v, %v", found, err)
	}

	defer again.Close()

	if _, err := deskwork.New(again, deskwork.Mint{}).Get(t.Context(), desk, added.Item.Ref); err != nil {
		t.Error(err)
	}
}

func TestNewerFileIsRefused(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "worklists.db")
	store := openStore(t, path)

	if _, err := store.db.ExecContext(t.Context(), "PRAGMA user_version = "+strconv.Itoa(len(migrations)+1)); err != nil {
		t.Fatal(err)
	}

	var version *VersionError

	_, err := deskwork.New(store, deskwork.Mint{}).Apply(t.Context(), desk, d2, &deskwork.Add{Title: "One"})
	if !errors.As(err, &version) {
		t.Errorf("an open store writes to a newer file: %v", err)
	}

	if _, err := Open(t.Context(), path); !errors.As(err, &version) {
		t.Errorf("Open() = %v, want a VersionError", err)
	}
}

func TestNothingIsDeleted(t *testing.T) {
	t.Parallel()

	store := openStore(t, filepath.Join(t.TempDir(), "worklists.db"))

	if _, err := deskwork.New(store, deskwork.Mint{}).Apply(t.Context(), desk, d2, &deskwork.Add{Title: "One"}); err != nil {
		t.Fatal(err)
	}

	for _, statement := range []string{
		"DELETE FROM items", "DELETE FROM operations", "UPDATE operations SET actor_name = 'somebody else'",
	} {
		if _, err := store.db.ExecContext(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded", statement)
		}
	}
}
