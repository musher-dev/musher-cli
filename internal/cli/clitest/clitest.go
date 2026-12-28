// Package clitest has what the tests of the commands share: running one, reading
// what it wrote, and checking how it failed.
package clitest

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

// The first writer without color turns color off for the whole process. That
// happens here, before any test runs, so that parallel tests only read it.
var _ = DiscardWriter()

// Writer builds an output.Writer over buffers with a chosen TTY mode.
func Writer(isTTY, asJSON bool) (writer *output.Writer, stdoutBuf, stderrBuf *bytes.Buffer) {
	stdoutBuf = &bytes.Buffer{}
	stderrBuf = &bytes.Buffer{}
	writer = output.NewWriter(
		stdoutBuf, stderrBuf,
		&terminal.Info{IsTTY: isTTY, NoColor: !isTTY, Width: 80, Height: 24},
	)
	writer.JSON = asJSON

	return writer, stdoutBuf, stderrBuf
}

// DiscardWriter is a non-interactive writer whose output is thrown away.
func DiscardWriter() *output.Writer {
	writer, _, _ := Writer(false, false)

	return writer
}

// Execute runs one command without the root, and returns what it wrote.
func Execute(t *testing.T, cmd *cobra.Command, asJSON bool, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := Writer(false, asJSON)

	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs(args)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(out.WithContext(t.Context()))

	err = cmd.Execute()

	return stdoutBuf.String(), stderrBuf.String(), err
}

// ExecuteOnline runs a command line that signs in by itself: with the configuration of
// the environment, and nobody at the terminal. What it says goes to stderr, where a test
// can have a person read it.
func ExecuteOnline(t *testing.T, cmd *cobra.Command, stderr io.Writer, args ...string) (stdout string, err error) {
	t.Helper()

	var answer bytes.Buffer

	out := output.NewWriter(&answer, stderr, &terminal.Info{})
	out.JSON, out.NoInput = slices.Contains(args, "--json"), true

	root := newRoot(cmd)
	root.SetArgs(args)

	err = root.ExecuteContext(config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{})))

	return answer.String(), err
}

// newRoot is as much of the program's own root as the tests of a noun need.
func newRoot(commands ...*cobra.Command) *cobra.Command {
	root := &cobra.Command{Use: "musher", SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().Bool("json", false, "")
	// The program's own root also answers a flag it does not know with a usage error.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return clierrors.UsageFailure(err.Error(), "") })
	root.AddCommand(commands...)

	return root
}

// ExitError checks that err exits with code, and returns it.
func ExitError(t *testing.T, err error, code int) *clierrors.CLIError {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != code {
		t.Fatalf("err = %v, want exit code %d", err, code)
	}

	return cliErr
}

// WantExit checks that err exits with code and that its message has a part.
func WantExit(t *testing.T, err error, code int, message string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("err = %v, want a CLIError", err)
	}

	if cliErr.Code != code || !strings.Contains(cliErr.Message, message) {
		t.Errorf("err = %d %q, want %d and %q", cliErr.Code, cliErr.Message, code, message)
	}
}

// WantCLIError checks that err exits with code and that its message or hint has
// every text.
func WantCLIError(t *testing.T, err error, code int, texts ...string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != code {
		t.Fatalf("error = %#v, want exit code %d", err, code)
	}

	for _, text := range texts {
		if !strings.Contains(cliErr.Message+"\n"+cliErr.Hint, text) {
			t.Errorf("error = %q (%q), want it to say %q", cliErr.Message, cliErr.Hint, text)
		}
	}
}

// WantAll checks that a text has every part.
func WantAll(t *testing.T, text string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("text = %q, want %q", text, part)
		}
	}
}
