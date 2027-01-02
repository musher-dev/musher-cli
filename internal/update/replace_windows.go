package update

import (
	"errors"

	"golang.org/x/sys/windows"
)

// inUse reports whether another program has the file open. It is false for a program that
// could not be put back, which does not unwrap: trying again would not help.
func inUse(err error) bool { return errors.Is(err, windows.ERROR_SHARING_VIOLATION) }
