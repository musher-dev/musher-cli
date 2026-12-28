package main

import "github.com/musher-dev/musher-cli/internal/cli/clitest"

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
