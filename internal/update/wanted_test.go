package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReplacingAlone has another process of the same user replace the program.
func TestReplacingAlone(t *testing.T) {
	installed(t)

	unlock, err := lockReplacing(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	replaced := make(chan struct{})

	go func() {
		defer close(replaced)

		if err := alone(t.Context(), InBackground, func() error { return nil }); err != nil {
			t.Errorf("it did not wait for its turn: %v", err)
		}
	}()

	select {
	case <-replaced:
		t.Error("two processes replace the program at once")
	case <-time.After(5 * replaceInterval):
	}

	// Somebody who gives up while waiting gets nothing replaced.
	stopped, stop := context.WithCancel(t.Context())
	stop()

	for _, wanted := range []Wanted{TheLatest, ThisVersion, InBackground} {
		err := alone(stopped, wanted, func() error {
			t.Errorf("%d: the program was replaced after it was stopped", wanted)

			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%d: alone() = %v", wanted, err)
		}
	}

	unlock()
	<-replaced
}

// TestReplacingWithoutALock goes on for a person, and not in the background.
func TestReplacingWithoutALock(t *testing.T) {
	binary := installed(t)
	t.Setenv("MUSHER_STATE_HOME", binary) // a file

	for wanted, want := range map[Wanted]bool{TheLatest: true, ThisVersion: true, InBackground: false} {
		replaced := false

		err := alone(t.Context(), wanted, func() error {
			replaced = true

			return nil
		})
		if replaced != want || (err == nil) != want {
			t.Errorf("%d: replaced is %v, and alone() = %v", wanted, replaced, err)
		}
	}
}

// TestSudoLeavesNoLock that the person behind it could not take later.
func TestSudoLeavesNoLock(t *testing.T) {
	installed(t)
	t.Setenv("SUDO_USER", "somebody")

	if err := alone(t.Context(), ThisVersion, func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(os.Getenv("MUSHER_STATE_HOME"), replaceLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sudo left a lock: %v", err)
	}
}
