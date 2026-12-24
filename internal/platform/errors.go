package platform

import (
	"errors"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// statusNotFound is HTTP 404. HTTP is internal/client's business, and this is
// the one status a use case turns into better advice than "request failed".
const statusNotFound = 404

// Failure is what an API call's error means to the person: message, with the exit
// code and the stable error code of the problem the platform sent. An error that
// already says so is returned as it is.
func Failure(message string, err error) error {
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) {
		return cliErr
	}

	var statusErr *client.HTTPStatusError
	if errors.As(err, &statusErr) {
		cliErr = clierrors.Wrap(statusErr.ExitCode(), message, err)
		if slug := statusErr.Problem.Slug(); slug != "" {
			cliErr = cliErr.WithErrorCode("ERR-API-" + strings.ToUpper(slug))
		}

		return cliErr
	}

	return clierrors.Wrap(clierrors.ExitGeneral, message, err)
}

// IsNotFound reports whether the platform answered 404.
func IsNotFound(err error) bool {
	var statusErr *client.HTTPStatusError

	return errors.As(err, &statusErr) && statusErr.Status == statusNotFound
}
