package update

import (
	"bytes"
	"context"

	"github.com/creativeprojects/go-selfupdate/update"

	"github.com/musher-dev/musher-cli/internal/backoff"
)

// replace puts a program in the place of the one at path. Windows renames no file that
// another program has open, and a virus scanner or an indexer opens one that is new. So it
// is tried again for a few seconds while that is what is wrong (#303). A try that failed
// has left the installed program where it was.
func replace(ctx context.Context, path string, program []byte) error {
	for failures := 1; ; failures++ {
		err := update.Apply(bytes.NewReader(program), update.Options{TargetPath: path})
		if err == nil || !inUse(err) || failures >= backoff.FileInUse.Tries {
			return err //nolint:wrapcheck // the caller says what it was for
		}

		if backoff.Sleep(ctx, backoff.FileInUse.Delay(failures, 0)) != nil {
			return err //nolint:wrapcheck // what kept it from the file says more than that it was stopped
		}
	}
}
