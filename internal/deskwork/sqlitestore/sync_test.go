package sqlitestore

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

type deskAtMusher struct{ *platform.DeskCopy }

func (d deskAtMusher) Place(context.Context) (worksync.Place, error) {
	place := worksync.Place{Handle: d.Handle}
	place.API, place.Organization, place.Desk = desktest.URL, d.OrganizationID, d.DeskID

	return place, nil
}

// syncOf makes a sync of a file, as a new process does. Without agrees, nobody can be
// asked.
func syncOf(t *testing.T, store *Store, musher *desktest.Platform, agrees bool) *worksync.Syncer {
	t.Helper()

	desk, err := platform.New(musher.Client(desktest.Agent), platform.Scope{}).DeskCopy(t.Context(), desktest.Handle)
	if err != nil {
		t.Fatal(err)
	}

	return worksync.New(deskwork.New(store, deskwork.Mint{}), deskAtMusher{desk}, worksync.Options{
		MayAsk: agrees, Say: func(string) {}, Consent: func(string) error {
			if agrees {
				return nil
			}

			return clierrors.New(clierrors.ExitConfirmation, "nobody to ask")
		},
	})
}

// wantOldListThere wants Musher to have what musher 0.8.9 wrote, once, from one claim.
func wantOldListThere(t *testing.T, musher *desktest.Platform, writer int, more ...string) {
	t.Helper()

	if got := musher.Open(); !slices.Equal(got, append([]string{"Two", "One"}, more...)) {
		t.Errorf("Musher has %q open", got)
	}

	lines := []string{"add", "add", "shape", "block", "move"}
	for range more {
		lines = append(lines, "add")
	}

	if got := musher.Lines(); !slices.Equal(got, lines) {
		t.Errorf("Musher has the lines %q", got)
	}

	if writer != 1 {
		t.Errorf("it was claimed %d times", writer)
	}
}

func writerOf(t *testing.T, store *Store) int {
	t.Helper()

	state, err := deskwork.New(store, deskwork.Mint{}).CopyState(t.Context(), desktest.Handle)
	if err != nil {
		t.Fatal(err)
	}

	if state.Copy == nil {
		return 0
	}

	return state.Copy.Writer
}

// TestOldListIsSent sends a list that musher 0.8.9 wrote. The platform holds what
// it gets to its contract, with every field an older version may have left out.
func TestOldListIsSent(t *testing.T) {
	t.Parallel()

	store, musher := openStore(t, version2(t)), desktest.New(t)

	outcome, err := syncOf(t, store, musher, true).Once(t.Context())
	if err != nil || outcome.Refused != 0 {
		t.Fatalf("Once() = %+v, %v", outcome, err)
	}

	wantOldListThere(t, musher, writerOf(t, store))
}

// TestRefusedClaimLeavesTheFile to an older musher, which goes on with it until Musher
// agrees.
func TestRefusedClaimLeavesTheFile(t *testing.T) {
	t.Parallel()

	for _, status := range []int{403, 404, 409, 422, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()

			path := version2(t)
			store, musher := openStore(t, path), desktest.New(t)
			schema := schemaOf(t, store)

			musher.SetFault(func(operation string, _ int) desktest.Fault {
				if operation != desktest.Claim {
					return desktest.Fault{}
				}

				return desktest.Fault{Status: status}
			})

			// However often it is tried.
			for range 2 {
				if _, err := syncOf(t, store, musher, true).Once(t.Context()); err == nil {
					t.Fatal("the claim was not refused")
				}
			}

			if version := versionOf(t, store); version != known089 || !slices.Equal(schemaOf(t, store), schema) {
				t.Fatalf("the refusal left a file of version %d", version)
			}

			older := deskwork.New(openStore(t, path), deskwork.Mint{})
			checkOldWork(t, older)

			if _, err := older.Apply(t.Context(), desk, d2, &deskwork.Add{Title: "Meanwhile"}); err != nil {
				t.Fatal(err)
			}

			musher.SetFault(nil)

			// It was agreed to, and Musher was not: whoever claims now is asked again.
			if _, err := syncOf(t, store, musher, false).Once(t.Context()); err == nil {
				t.Fatal("it claimed without being told to")
			}

			if _, err := syncOf(t, store, musher, true).Once(t.Context()); err != nil {
				t.Fatal(err)
			}

			wantOldListThere(t, musher, writerOf(t, store), "Meanwhile")
		})
	}
}

// TestClaimStoppedAtAnyStep stops a first claim before and after each request to
// Musher, as a process that is killed there does. TestFailedSettleLeavesNothing and
// TestFailedConnectLeavesTheVersion stop it in the middle of writing. The next process
// makes the same claim, and asks nobody when Musher has agreed already.
func TestClaimStoppedAtAnyStep(t *testing.T) {
	t.Parallel()

	for name, fault := range map[string]desktest.Fault{
		"before Musher has the request": {Status: 503}, "before the answer is here": {IsLost: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			steps := 1
			for claimStopped(t, steps, fault) {
				steps++
			}

			// Look, look for what is open, claim, look, look again, send.
			if steps != 7 {
				t.Errorf("a first claim has %d requests, so there are steps this does not know", steps-1)
			}
		})
	}
}

// claimStopped stops the first claim at a request, and has the next process go on. It
// reports whether there was such a request.
func claimStopped(t *testing.T, stopAt int, fault desktest.Fault) (stopped bool) {
	t.Helper()

	path := version2(t)
	store, musher := openStore(t, path), desktest.New(t)
	requests := 0

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	musher.SetFault(func(string, int) desktest.Fault {
		requests++

		switch {
		case requests < stopAt:
			return desktest.Fault{}
		case requests == stopAt:
			stopped = true

			return fault
		default: // a process that is gone does not try again
			return desktest.Fault{Before: stop}
		}
	})

	if _, err := syncOf(t, store, musher, true).Once(ctx); (err != nil) != stopped {
		t.Fatalf("stopped at request %d: %v", stopAt, err)
	}

	// An older musher is kept out from the moment an answer is written down, and not
	// before.
	if version := versionOf(t, store); (version == known089) != (writerOf(t, store) == 0) {
		t.Errorf("stopped at request %d, the file has version %d and writer %d", stopAt, version, writerOf(t, store))
	}

	musher.SetFault(nil)

	// A new process, which also opens the file again.
	again := openStore(t, path)
	hasAgreed := musher.HasWriter()

	if _, err := syncOf(t, again, musher, !hasAgreed).Once(t.Context()); err != nil {
		t.Errorf("after it was stopped at request %d: %v", stopAt, err)
	}

	wantOldListThere(t, musher, writerOf(t, again))

	return stopped
}
