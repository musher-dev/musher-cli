package main

import (
	"context"
	"sync"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
)

// serverStore is the worklist file as a server uses it: opened when it can be,
// and tried again at each call until then. A server that ended because of the
// file would leave its agent without the tools and without a word about why.
type serverStore struct {
	// ready does what has to be done once with the open file. The file is not
	// used before it succeeded.
	ready func(ctx context.Context, store deskwork.Store) error

	mu   sync.Mutex
	file *sqlitestore.Store
}

var _ deskwork.Store = (*serverStore)(nil)

func (s *serverStore) open(ctx context.Context) (*sqlitestore.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.file != nil {
		return s.file, nil
	}

	path, err := paths.WorklistFile()
	if err != nil {
		return nil, repoerrors.Errorf("tell where the worklist is kept: %w", err)
	}

	file, err := sqlitestore.Open(ctx, path)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	if err := s.ready(ctx, file); err != nil {
		_ = file.Close() //nolint:errcheck // ready's error says what is wrong

		return nil, err
	}

	s.file = file

	return file, nil
}

// Close closes the file, if it was opened.
func (s *serverStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.file != nil {
		_ = s.file.Close() //nolint:errcheck // every change is saved when it is made
	}
}

// Desks implements deskwork.Store.
func (s *serverStore) Desks(ctx context.Context) ([]string, error) {
	file, err := s.open(ctx)
	if err != nil {
		return nil, err
	}

	return file.Desks(ctx) //nolint:wrapcheck // it says what failed
}

// Read implements deskwork.Store.
func (s *serverStore) Read(ctx context.Context, desk string, view func(deskwork.Reader) error) error {
	file, err := s.open(ctx)
	if err != nil {
		return err
	}

	return file.Read(ctx, desk, view) //nolint:wrapcheck // it says what failed
}

// Write implements deskwork.Store.
func (s *serverStore) Write(ctx context.Context, desk string, change func(deskwork.Writer) error) error {
	file, err := s.open(ctx)
	if err != nil {
		return err
	}

	return file.Write(ctx, desk, change) //nolint:wrapcheck // it says what failed
}
