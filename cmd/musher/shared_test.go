package main

import (
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
)

// What the tests of every command use, under the names it has here.
var (
	testWriter   = clitest.Writer
	wantExit     = clitest.WantExit
	wantCLIError = clitest.WantCLIError
	wantAll      = clitest.WantAll
)
