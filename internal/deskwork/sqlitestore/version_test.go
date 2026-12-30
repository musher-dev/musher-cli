package sqlitestore

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
)

// known089 is the version of the file that musher 0.8.9 knows up to. It compares
// in each transaction, so one that is running stops too when a file is later.
const known089 = 2

var (
	address   = deskwork.Address{API: "https://api.example", Organization: "org-1", Desk: "desk-1"}
	errBroken = errors.New("it broke halfway")
)

// version2 makes a file as musher 0.8.9 wrote it: with items, a block, history
// and a closed item.
func version2(t *testing.T) string {
	t.Helper()

	dump, err := os.ReadFile(filepath.Join("testdata", "version2.sql"))
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "worklists.db")
	if err = prepare(path); err != nil {
		t.Fatal(err)
	}

	old, err := sql.Open("sqlite", strings.Replace(dataSource(path), "foreign_keys(1)", "foreign_keys(0)", 1))
	if err != nil {
		t.Fatal(err)
	}

	if _, err = old.ExecContext(t.Context(), string(dump)); err != nil {
		t.Fatal(err)
	}

	if err = old.Close(); err != nil {
		t.Fatal(err)
	}

	return path
}

func versionOf(t *testing.T, store *Store) int {
	t.Helper()

	var version int
	if err := store.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}

	return version
}

// texts reads the one column of a query.
func texts(t *testing.T, store *Store, query string) []string {
	t.Helper()

	rows, err := store.db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}

	found, err := collect(rows, func(rows *sql.Rows) (text string, err error) {
		err = rows.Scan(&text)

		return text, err //nolint:wrapcheck // collect says what failed
	})
	if err != nil {
		t.Fatal(err)
	}

	return found
}

// schemaOf is what makes each part of a file, in one order.
func schemaOf(t *testing.T, store *Store) []string {
	t.Helper()

	return texts(t, store, "SELECT sql FROM sqlite_schema WHERE sql IS NOT NULL ORDER BY name")
}

// rowsOf is all that a file holds.
func rowsOf(t *testing.T, store *Store) []string {
	t.Helper()

	var rows []string

	for _, table := range texts(t, store, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite%' ORDER BY name") {
		columns := texts(t, store, "SELECT name FROM pragma_table_info('"+table+"')")
		rows = append(rows, texts(t, store, "SELECT json_array("+strings.Join(columns, ", ")+") FROM "+table+" ORDER BY 1")...)
	}

	return rows
}

func checkOldWork(t *testing.T, service *deskwork.Service) {
	t.Helper()

	list, err := service.List(t.Context(), desk, 0)
	if err != nil {
		t.Fatal(err)
	}

	var refs []string
	for i := range list.Items {
		refs = append(refs, list.Items[i].Ref)
	}

	if got := strings.Join(refs, " "); got != "w-9m2q w-7k3f w-2b6c" || list.Limit != 3 || len(list.NotApplied) != 0 {
		t.Errorf("the list is %s with limit %d and %v not applied", got, list.Limit, list.NotApplied)
	}

	for ref, lines := range map[string]int{"w-7k3f": 3, "w-9m2q": 2, "w-2b6c": 3} {
		record, err := service.Get(t.Context(), desk, ref)
		if err != nil {
			t.Fatal(err)
		}

		if len(record.History) != lines {
			t.Errorf("%s has %d lines of history, not %d", ref, len(record.History), lines)
		}

		if ref == "w-7k3f" && (len(record.Item.Blocks) != 1 || record.Item.Blocks[0].Item != "w-9m2q") {
			t.Errorf("its blocks are %+v", record.Item.Blocks)
		}
	}
}

// TestFileStaysReadableToOlderVersions holds everything but the answer to a claim to the
// version that musher 0.8.9 works with, for an old file and for a new one.
func TestFileStaysReadableToOlderVersions(t *testing.T) {
	t.Parallel()

	want := schemaOf(t, openStore(t, version2(t)))

	for name, path := range map[string]string{
		"an old file": version2(t), "a new file": filepath.Join(t.TempDir(), "worklists.db"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := openStore(t, path)
			service := deskwork.New(store, deskwork.Mint{})

			added, err := service.Apply(t.Context(), desk, d2, &deskwork.Add{Title: "New"})
			if err != nil {
				t.Fatal(err)
			}

			if _, err = service.Apply(t.Context(), desk, d2, &deskwork.Take{Ref: added.Item.Ref}); err != nil {
				t.Fatal(err)
			}

			if _, err = service.List(t.Context(), desk, 0); err != nil {
				t.Fatal(err)
			}

			if _, err = service.Get(t.Context(), desk, added.Item.Ref); err != nil {
				t.Fatal(err)
			}

			if _, err = service.Unsent(t.Context(), desk); deskwork.CodeOf(err) != deskwork.CodeConflict {
				t.Errorf("a list that was never connected has something to send: %v", err)
			}

			if err = service.Settle(t.Context(), desk, &deskwork.Answer{Writer: 1}); deskwork.CodeOf(err) != deskwork.CodeConflict {
				t.Errorf("a list that was never connected has an answer: %v", err)
			}

			// What a claim needs before it is sent, and is left with when it is refused.
			if _, err = service.Connect(t.Context(), desk, address); err != nil {
				t.Fatal(err)
			}

			if version := versionOf(t, store); version != known089 {
				t.Errorf("the file has version %d", version)
			}

			if got := schemaOf(t, store); !slices.Equal(got, want) {
				t.Errorf("its schema is\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestConnectingKeepsTheWork(t *testing.T) {
	t.Parallel()

	path := version2(t)
	store := openStore(t, path)
	service := deskwork.New(store, deskwork.Mint{})

	checkOldWork(t, service)

	// It opened the file before that was connected, as a running server has.
	other := deskwork.New(openStore(t, path), deskwork.Mint{})
	checkOldWork(t, other)

	known, err := service.Connect(t.Context(), desk, address)
	if err != nil {
		t.Fatal(err)
	}

	checkOldWork(t, service)
	checkOldWork(t, other)

	if err = service.Settle(t.Context(), desk, &deskwork.Answer{ListID: known.ListID, Writer: 1}); err != nil {
		t.Fatal(err)
	}

	if version := versionOf(t, store); version <= known089 {
		t.Errorf("musher 0.8.9 would go on with a claimed file of version %d", version)
	}

	checkOldWork(t, service)
	checkOldWork(t, other)

	// The old work can be sent: what is open, and nothing of what was closed.
	outgoing, err := other.Unsent(t.Context(), desk)
	if err != nil {
		t.Fatal(err)
	}

	var sent []string
	for i := range outgoing.Lines {
		sent = append(sent, outgoing.Lines[i].Ref+" "+outgoing.Lines[i].Action)
	}

	if got := strings.Join(sent, ", "); got != "w-7k3f add, w-9m2q add, w-7k3f shape, w-7k3f block, w-9m2q move" {
		t.Errorf("the lines to send are %s", got)
	}

	if broken := texts(t, store, "SELECT \"table\" FROM pragma_foreign_key_check"); len(broken) > 0 {
		t.Errorf("rows of %v name what is not there", broken)
	}
}

func TestFailedConnectLeavesTheVersion(t *testing.T) {
	t.Parallel()

	path := version2(t)
	store := openStore(t, path)
	want := schemaOf(t, store)

	err := store.Write(t.Context(), desk, func(writer deskwork.Writer) error {
		if err := writer.SaveCopy(t.Context(), &deskwork.Copy{Address: address, ListID: "one"}); err != nil {
			return err //nolint:wrapcheck // the test shows it
		}

		return errBroken
	})
	if !errors.Is(err, errBroken) {
		t.Fatal(err)
	}

	// And a process that is killed between the change and its commit.
	child := raceChild(t.Context(), path, "connect", "x", "x")

	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err = child.Start(); err != nil {
		t.Fatal(err)
	}

	if line, readErr := bufio.NewReader(output).ReadString('\n'); strings.TrimSpace(line) != raceReport {
		t.Errorf("the child said %q, %v", line, readErr)
	}

	if err = child.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = child.Wait() // it was killed

	if version := versionOf(t, store); version != known089 || !slices.Equal(schemaOf(t, store), want) {
		t.Errorf("the file has version %d", version)
	}

	checkOldWork(t, deskwork.New(store, deskwork.Mint{}))
}

// connectAndHang is what the child of TestFailedConnectLeavesTheVersion runs.
func connectAndHang(t *testing.T, store *Store) {
	t.Helper()

	_ = store.Write(t.Context(), desk, func(writer deskwork.Writer) error {
		if err := writer.SaveCopy(t.Context(), &deskwork.Copy{Address: address, ListID: "one"}); err != nil {
			return err //nolint:wrapcheck // the test shows it
		}

		_, _ = os.Stdout.WriteString(raceReport + "\n")

		// Killed long before, and the child of a test that failed ends by itself.
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()

		<-ctx.Done()

		return ctx.Err()
	})
}

// TestFailedSettleLeavesNothing breaks Settle at each place where it mints, which
// is before, between and after its writes.
func TestFailedSettleLeavesNothing(t *testing.T) {
	t.Parallel()

	store := openStore(t, version2(t))
	left := -1 // how many ids are made before it breaks

	service := deskwork.New(store, deskwork.Mint{ID: func() (string, error) {
		if left == 0 {
			return "", errBroken
		}

		left--

		return "0195f2a0-0000-7000-8000-" + strconv.Itoa(200000000000-left), nil
	}})

	connected, err := service.Connect(t.Context(), desk, address)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	answer := &deskwork.Answer{ListID: connected.ListID, Writer: 1, Cursor: "c"}

	for i := range 3 {
		answer.Changes = append(answer.Changes, deskwork.Item{
			ID: "0195f2a0-0000-7000-8000-00000000000" + strconv.Itoa(i), Ref: "w-000" + strconv.Itoa(i), Title: "Theirs",
			Phase: deskwork.PhaseBacklog, AddedBy: d2.Actor, AddedAt: at, UpdatedAt: at, Generation: 1,
		})
	}

	before := rowsOf(t, store)

	for broken := range len(answer.Changes) {
		left = broken

		if err := service.Settle(t.Context(), desk, answer); !errors.Is(err, errBroken) {
			t.Fatalf("Settle() = %v", err)
		}

		if after := rowsOf(t, store); !slices.Equal(after, before) || versionOf(t, store) != known089 {
			t.Errorf("breaking after %d changes left\n%s", broken, strings.Join(after, "\n"))
		}
	}

	left = -100 // ids that nothing has yet

	if err := service.Settle(t.Context(), desk, answer); err != nil || len(rowsOf(t, store)) <= len(before) {
		t.Errorf("Settle() = %v in the end", err)
	}
}
