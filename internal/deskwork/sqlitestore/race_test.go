package sqlitestore

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	racers     = 6
	raceItems  = 18
	raceLines  = 8
	raceReport = "moving"
)

// TestProcessesRace has real processes work on one file at once, and kills one of
// them again and again while it writes. Goroutines would share a connection and
// prove nothing about the file's locks.
func TestProcessesRace(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "worklists.db")
	store := openStore(t, path)
	service := deskwork.New(store, deskwork.Mint{})

	shared := raceSetUp(t, service)

	killed := make(chan error, 1)
	go func() { killed <- killMovers(t.Context(), path, shared) }()

	var racing []*exec.Cmd

	outputs := make([]bytes.Buffer, racers)

	for i := range racers {
		child := raceChild(t.Context(), path, "work", "racer-"+strconv.Itoa(i), shared)
		child.Stdout, child.Stderr = &outputs[i], &outputs[i]

		if err := child.Start(); err != nil {
			t.Fatal(err)
		}

		racing = append(racing, child)
	}

	for i, child := range racing {
		if err := child.Wait(); err != nil {
			t.Errorf("racer %d: %v\n%s", i, err, outputs[i].String())
		}
	}

	if err := <-killed; err != nil {
		t.Error(err)
	}

	raceCheck(t, store, service, shared)
}

// TestAWaitingStoreGetsATurn has one store write again and again, and another beside it
// that wants to write now and then. How many changes the first makes meanwhile says how
// fair the wait is, on a slow machine too.
func TestAWaitingStoreGetsATurn(t *testing.T) {
	t.Parallel()

	const (
		turns = 5
		most  = 50
	)

	path := filepath.Join(t.TempDir(), "worklists.db")
	busy, waiting := openStore(t, path), openStore(t, path)

	var changes atomic.Int64

	ctx, cancel := context.WithCancel(t.Context())
	writing, ended := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(ended)

		for ctx.Err() == nil {
			err := busy.Write(ctx, desk, func(deskwork.Writer) error {
				if changes.Add(1) == 1 {
					close(writing)
				}

				time.Sleep(20 * time.Millisecond) // a slow disk

				return nil
			})
			if err != nil && ctx.Err() == nil {
				t.Error(err)

				return
			}
		}
	}()

	defer func() {
		cancel()
		<-ended
	}()

	<-writing

	for range turns {
		before := changes.Load()

		if err := waiting.Write(t.Context(), desk, func(deskwork.Writer) error { return nil }); err != nil {
			t.Fatal(err)
		}

		if passed := changes.Load() - before; passed > most {
			t.Fatalf("%d changes went first", passed)
		}
	}
}

func raceSetUp(t *testing.T, service *deskwork.Service) (shared string) {
	t.Helper()

	for i := range raceItems {
		added, err := service.Apply(t.Context(), desk, d2, &deskwork.Add{
			Title: "Item " + strconv.Itoa(i), Summary: "Why", Checks: []deskwork.NewCheck{{Sentence: "It works."}},
		})
		if err != nil {
			t.Fatal(err)
		}

		if _, err := service.Apply(t.Context(), desk, d2, &deskwork.Shape{Ref: added.Item.Ref}); err != nil {
			t.Fatal(err)
		}
	}

	added, err := service.Apply(t.Context(), desk, d2, &deskwork.Add{Title: "Written by all"})
	if err != nil {
		t.Fatal(err)
	}

	return added.Item.Ref
}

func raceCheck(t *testing.T, store *Store, service *deskwork.Service, shared string) {
	t.Helper()

	list, err := service.List(t.Context(), desk, 0)
	if err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != raceItems+1 || list.Count(deskwork.PhaseInProgress) != raceItems {
		t.Errorf("%d items, %d in progress", len(list.Items), list.Count(deskwork.PhaseInProgress))
	}

	for i := range list.Items {
		record, err := service.Get(t.Context(), desk, list.Items[i].Ref)
		if err != nil {
			t.Fatal(err)
		}

		takes, changes := 0, 0

		for j := range record.History {
			switch record.History[j].Action {
			case "take":
				takes++
				changes++
			case "move":
			default:
				changes++
			}
		}

		if record.Item.Ref != shared && takes != 1 {
			t.Errorf("%s was taken %d times", record.Item.Ref, takes)
		}

		if record.Item.Generation != changes {
			t.Errorf("%s has generation %d after %d changes", record.Item.Ref, record.Item.Generation, changes)
		}

		if lines := strings.Fields(record.Item.Notes); record.Item.Ref == shared && len(lines) != racers*raceLines {
			t.Errorf("%d of %d edits are left: %v", len(lines), racers*raceLines, lines)
		}
	}

	var verdict string
	if err := store.db.QueryRowContext(t.Context(), "PRAGMA integrity_check").Scan(&verdict); err != nil || verdict != "ok" {
		t.Errorf("integrity_check = %q, %v", verdict, err)
	}
}

// killMovers starts a process that only writes and kills it while it does, a few
// times.
func killMovers(ctx context.Context, path, shared string) error {
	const times = 4

	for range times {
		mover := raceChild(ctx, path, "move", "mover", shared)

		output, err := mover.StdoutPipe()
		if err != nil {
			return repoerrors.Errorf("mover: %w", err)
		}

		if err = mover.Start(); err != nil {
			return repoerrors.Errorf("mover: %w", err)
		}

		reader := bufio.NewReader(output)

		line, err := reader.ReadString('\n')
		if err != nil || strings.TrimSpace(line) != raceReport {
			return repoerrors.Errorf("mover said %q: %w", line, err)
		}

		time.Sleep(20 * time.Millisecond) // into its writing

		if err := mover.Process.Kill(); err != nil {
			return repoerrors.Errorf("kill: %w", err)
		}

		_, _ = io.Copy(io.Discard, reader)
		_ = mover.Wait() // it was killed
	}

	return nil
}

func raceChild(ctx context.Context, path string, arguments ...string) *exec.Cmd {
	return exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestRaceChild$", "--", path}, arguments...)...)
}

// TestRaceChild is what the other processes of these tests run.
func TestRaceChild(t *testing.T) {
	if flag.NArg() == 0 {
		t.Skip("run by other tests")
	}

	path, job, name, shared := flag.Arg(0), flag.Arg(1), flag.Arg(2), flag.Arg(3)
	store := openStore(t, path)
	service := deskwork.New(store, deskwork.Mint{})
	caller := deskwork.Caller{Name: name, Role: deskwork.RoleCoordinator}

	if job == "connect" {
		connectAndHang(t, store)

		return
	}

	if job == "move" {
		moveForever(t, service, caller, shared)
	}

	for {
		_, err := service.Apply(t.Context(), desk, caller, &deskwork.Take{Next: true})
		if deskwork.CodeOf(err) == deskwork.CodeNothingReady {
			break
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	for line := 0; line < raceLines; {
		record, err := service.Get(t.Context(), desk, shared)
		if err != nil {
			t.Fatal(err)
		}

		notes := record.Item.Notes + name + "." + strconv.Itoa(line) + "\n"

		_, err = service.Apply(t.Context(), desk, caller,
			&deskwork.Describe{Ref: shared, Generation: &record.Item.Generation, Notes: &notes})

		switch {
		case err == nil:
			line++
		case deskwork.CodeOf(err) != deskwork.CodeConflict:
			t.Fatal(err)
		}
	}
}

func moveForever(t *testing.T, service *deskwork.Service, caller deskwork.Caller, ref string) {
	t.Helper()

	for i := 0; ; i++ {
		to := deskwork.PositionTop
		if i%2 == 1 {
			to = deskwork.PositionBottom
		}

		if _, err := service.Apply(t.Context(), desk, caller, &deskwork.Move{Ref: ref, To: to}); err != nil {
			t.Fatal(err)
		}

		if i == 0 {
			_, _ = os.Stdout.WriteString(raceReport + "\n")
		}
	}
}
