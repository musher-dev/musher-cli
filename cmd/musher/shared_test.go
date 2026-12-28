package main

import (
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/output"
)

// What the tests of every command use, under the names it has here.
var (
	testWriter    = clitest.Writer
	discardWriter = clitest.DiscardWriter
	execute       = clitest.Execute
	exitError     = clitest.ExitError
	wantExit      = clitest.WantExit
	wantCLIError  = clitest.WantCLIError
	wantAll       = clitest.WantAll
)

func answer[T any](out *output.Writer, item T, text func(*output.Writer, T)) error {
	return kit.Answer(out, item, text) //nolint:wrapcheck // the kit says what is wrong
}
