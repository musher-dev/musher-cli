package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
)

// errorPayload is the one object a failed command writes to stderr with --json.
type errorPayload struct {
	Error errorObject `json:"error"`
}

type errorObject struct {
	// Code is stable: a script can compare it. The other texts may change.
	Code      string   `json:"code"`
	ExitCode  int      `json:"exitCode"`
	Message   string   `json:"message"`
	Cause     string   `json:"cause,omitempty"`
	Details   []string `json:"details,omitempty"`
	Hint      string   `json:"hint,omitempty"`
	RequestID string   `json:"requestId,omitempty"`
	TraceID   string   `json:"traceId,omitempty"`
}

// HandleError shows an error and returns the exit code.
func HandleError(out *output.Writer, err error) int {
	cliErr := asCLIError(err)

	if out.JSON {
		writeErrorObject(out, cliErr)

		return cliErr.Code
	}

	for _, detail := range cliErr.Details {
		out.Failure("  %s", detail)
	}

	out.Failure("%s", cliErr.Message)

	if cliErr.Cause != nil {
		out.Muted("  Cause: %s", cliErr.Cause)
	}

	if shouldProbeHealth(cliErr, out) {
		renderHealthProbe(out, cliErr)
	} else if cliErr.Hint != "" {
		out.Info("%s", cliErr.Hint)
	}

	if cliErr.ErrorCode != "" {
		out.Muted("Error code: %s", cliErr.ErrorCode)
	}

	if cliErr.RequestID != "" {
		out.Muted("Request ID: %s", cliErr.RequestID)
	}

	if cliErr.TraceID != "" {
		out.Muted("Trace ID: %s", cliErr.TraceID)
	}

	return cliErr.Code
}

// writeErrorObject writes the error as one line of JSON to stderr.
func writeErrorObject(out *output.Writer, cliErr *clierrors.CLIError) {
	object := errorObject{
		Code:      cliErr.StableCode(),
		ExitCode:  cliErr.Code,
		Message:   cliErr.Message,
		Details:   cliErr.Details,
		Hint:      cliErr.Hint,
		RequestID: cliErr.RequestID,
		TraceID:   cliErr.TraceID,
	}

	if cliErr.Cause != nil {
		object.Cause = cliErr.Cause.Error()
	}

	toStderr := *out
	toStderr.Out = out.Err

	_ = toStderr.PrintJSON(errorPayload{Error: object}) //nolint:errcheck // strings always encode, and there is nowhere left to report to
}

// cobraUsageErrors are how the errors begin that Cobra returns for a wrong
// command line without asking anybody. It has no type for them.
var cobraUsageErrors = []string{
	"unknown command", "unknown flag", "unknown shorthand flag", "required flag",
	"if any flags in the group", "at least one of the flags in the group", "invalid argument", "accepts ", "requires at",
}

// asCLIError returns the error with what a person and a script need to know.
func asCLIError(err error) *clierrors.CLIError {
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && cliErr != nil {
		return cliErr
	}

	message := err.Error()
	isUsage := slices.ContainsFunc(cobraUsageErrors, func(start string) bool { return strings.HasPrefix(message, start) })

	if !isUsage {
		return clierrors.New(clierrors.ExitGeneral, message)
	}

	cliErr = clierrors.New(clierrors.ExitUsage, message)
	if strings.Contains(message, "--help") {
		return cliErr
	}

	return cliErr.WithHint("Run 'musher --help' for usage")
}

// AsksForJSON reports whether a command line asks for JSON. A wrong command line
// fails before its flags are read, and that error too has to be an object.
func AsksForJSON(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--json", "--json=true", "--json=1":
			return true
		case "--":
			return meta.PickBoolFlagOrEnv(false, env.JSON)
		}
	}

	return meta.PickBoolFlagOrEnv(false, env.JSON)
}

// shouldProbeHealth returns true if a health probe should be shown for this error.
func shouldProbeHealth(cliErr *clierrors.CLIError, out *output.Writer) bool {
	if cliErr.Cause == nil {
		return false
	}

	if cliErr.Code != clierrors.ExitAuth && cliErr.Code != clierrors.ExitNetwork {
		return false
	}

	if out.Quiet || out.JSON {
		return false
	}

	return true
}

// renderHealthProbe runs a connectivity check against the API and renders the result.
func renderHealthProbe(out *output.Writer, cliErr *clierrors.CLIError) {
	cfg := config.Load() // No command context available in error handler; load fresh.
	result := client.ProbeHealth(context.Background(), cfg.APIURL(), cfg.CACertFile())

	// What the command itself advises counts most when Musher is away.
	if cliErr.Hint != "" {
		out.Info("%s", cliErr.Hint)
	}

	if result.Reachable {
		out.Print("\n")
		out.Muted("  API Status")
		out.Success("  %s is reachable (%dms)", result.Host, result.Latency.Milliseconds())

		return
	}

	out.Print("\n")
	out.Muted("  API Status")
	out.Failure("  %s is not reachable", result.Host)
	out.Muted("    %s", result.Error)
	out.Print("\n")
	out.Info("%s", buildinfo.ByEdition(
		"The API may be down — try again later or run 'musher doctor'",
		"The API may be down — try again later"))
}
