package main

import (
	"context"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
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
	return kit.Answer(out, item, text)
}

// runAgainst runs a whole command line against a scripted API, without what the
// root sets up for a real one.
func runAgainst(t *testing.T, api platform.API, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := testWriter(false, slices.Contains(args, "--json"))

	root := newRootCmd()
	root.PersistentPreRunE, root.PersistentPostRunE = nil, nil
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetArgs(args)

	service := platform.New(api, platform.Scope{})
	err = root.ExecuteContext(context.WithValue(out.WithContext(t.Context()), serviceKey{}, service))

	return stdoutBuf.String(), stderrBuf.String(), err
}
