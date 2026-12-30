package update

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"

	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// Wanted says who wants the program replaced, and so what its receipt says afterwards.
type Wanted int

const (
	// TheLatest is what a person asked for. The copy keeps itself up to date from then on.
	TheLatest Wanted = iota
	// ThisVersion is one that a person chose. It stays until they ask for the latest.
	ThisVersion
	// InBackground is an update nobody asked for. Only a copy that has a receipt gets it.
	InBackground
)

// ErrNotWanted is that the copy no longer updates itself: somebody chose its version since
// the update was started.
var ErrNotWanted = errors.New("this copy does not update itself any more")

// ReceiptError is that the program was replaced, and its receipt does not say what it should.
type ReceiptError struct{ cause error }

func (e *ReceiptError) Error() string { return e.cause.Error() }

// Unwrap gives what went wrong.
func (e *ReceiptError) Unwrap() error { return e.cause }

func (w Wanted) receipt(execPath string) error {
	change := WriteReceipt
	if w == ThisVersion {
		change = RemoveReceipt
	}

	if err := change(execPath); err != nil {
		return &ReceiptError{cause: err}
	}

	return nil
}

const (
	replaceLockName = "update-replace.lock"
	// Whoever holds it puts a file in place, so waiting long means that something is wrong.
	replacePatience = 10 * time.Second
	replaceInterval = 20 * time.Millisecond
)

// alone replaces the program while no other process of this user does. A person's update goes
// on where there can be no lock. One in the background does not: it can try again another day.
func alone(ctx context.Context, wanted Wanted, replace func() error) error {
	unlock, err := lockReplacing(ctx)
	if err != nil && (wanted == InBackground || ctx.Err() != nil) {
		return err
	}

	defer unlock()

	return replace()
}

func lockReplacing(ctx context.Context) (unlock func(), err error) {
	unlock = func() {}

	// The file would be root's in a folder that may be the user's, who could then not lock it.
	if env.Get(env.SudoUser) != "" {
		return unlock, nil
	}

	root, err := paths.StateRoot()
	if err != nil {
		return unlock, repoerrors.Errorf("resolve the folder of the update lock: %w", err)
	}

	if err = safeio.MkdirAll(root, 0o700); err != nil {
		return unlock, repoerrors.Errorf("make the folder of the update lock: %w", err)
	}

	waiting, cancel := context.WithTimeout(ctx, replacePatience)
	defer cancel()

	lock := flock.New(filepath.Join(root, replaceLockName))
	if _, err = lock.TryLockContext(waiting, replaceInterval); err != nil {
		return unlock, repoerrors.Errorf("wait for another update: %w", err)
	}

	return func() { _ = lock.Unlock() }, nil //nolint:errcheck // the lock ends with the process
}
