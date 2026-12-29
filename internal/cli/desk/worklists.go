package desk

import (
	"context"
	"errors"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
)

// openWorklists opens the file with this machine's worklists. It is made when mayMake
// says so, and otherwise the service is nil when there is none.
func openWorklists(ctx context.Context, mayMake bool) (service *deskwork.Service, closeFile func(), err error) {
	path, err := paths.WorklistFile()
	if err != nil {
		return nil, nil, clierrors.Wrap(clierrors.ExitConfig, "Cannot tell where the worklists are kept", err)
	}

	var store *sqlitestore.Store

	isThere := true

	if mayMake {
		store, err = sqlitestore.Open(ctx, path)
	} else {
		store, isThere, err = sqlitestore.OpenExisting(ctx, path)
	}

	switch {
	case err != nil:
		return nil, nil, worklistFailure(err)
	case !isThere:
		return nil, func() {}, nil
	}

	closeFile = func() {
		_ = store.Close() //nolint:errcheck // every change is saved when it is made
	}

	return deskwork.New(store, deskwork.Mint{}), closeFile, nil
}

func worklistFailure(err error) error {
	var version *sqlitestore.VersionError
	if errors.As(err, &version) {
		return clierrors.Wrap(clierrors.ExitGeneral, "A newer musher wrote the worklists on this machine", err).
			WithHint(buildinfo.ByEdition("Run 'musher update'", "Use a newer image, or install the version that wrote them"))
	}

	return clierrors.Wrap(clierrors.ExitGeneral, "Cannot use the worklists on this machine", err).
		WithHint("Try again. If it goes on, check that your user can read and write the file")
}
