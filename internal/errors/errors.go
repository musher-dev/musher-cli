// Package errors provides structured CLI error types for Musher.
package errors

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/env"
)

// Exit codes for CLI commands.
//
// These are part of the CLI's contract with scripts and CI: a value, once
// shipped, never changes meaning. Codes 0-6 and 64 predate the deployment CLI
// and are frozen.
//
// Exit code 7 is RETIRED. It meant ExitHarness in the bundle-and-harness era
// of this CLI, which no longer exists. It must never be reassigned: a script
// still branching on 7 would silently start treating an unrelated failure as a
// harness problem.
const (
	ExitSuccess   = 0
	ExitGeneral   = 1
	ExitAuth      = 2
	ExitNetwork   = 3
	ExitConfig    = 4
	ExitTimeout   = 5
	ExitExecution = 6
	// 7 is retired — see the note above.
	ExitDeployFailed = 8  // deployment reached a FAILED terminal state
	ExitPermission   = 9  // 403: the credential lacks the required permission
	ExitConflict     = 10 // 409: resource-conflict or revision-conflict
	ExitInvalidSpec  = 11 // 400/422: the request or spec failed validation
	ExitEntitlement  = 12 // 403 + entitlement-required: the plan does not include this
	ExitRateLimited  = 13 // 429 after retries were exhausted
	ExitNotFound     = 14 // what the command names does not exist, or this credential cannot see it
	ExitConfirmation = 15 // a change that destroys something was not confirmed
	ExitSuperseded   = 16 // `agent report`, `agent link` and `desk work sync`: another one took over, or the claim ended
	ExitUsage        = 64
	ExitInterrupted  = 130 // stopped with Ctrl-C
)

// Exit codes of `musher runner` (runner mode, inside an isolation guest). The
// host agent reads them; docs/engineering/runner-mode.md is their reference. A runner
// command exits 0 only when it reported a success outcome the API accepted.
const (
	// ExitRunnerFailureReported: a classified FAILED outcome was reported and
	// accepted. The attempt ended as designed; the report says why.
	ExitRunnerFailureReported = 20
	// ExitRunnerFenced: the API refused the attempt token (401: not the run's
	// current attempt, ended or expired) or said the resource is not this
	// attempt's (404). The runner stopped and reported nothing.
	ExitRunnerFenced = 21
	// ExitRunnerDeadline: the attempt's deadline arrived first. The runner
	// stopped before it and reported nothing; the platform times the attempt out.
	ExitRunnerDeadline = 22
	// ExitRunnerUnreported: an outcome was reached but the API could not be
	// told after retries (unreachable, or a refusal other than fencing).
	ExitRunnerUnreported = 23
)

// Mapping an API problem document to one of these codes lives in
// internal/client (Problem.ExitCode), not here: internal/client imports this
// package, so a dependency in the other direction would be an import cycle.
// cmd/ combines the two — it takes the code from the problem and builds the
// CLIError with it.

// ExitCode is one exit code of the public commands. Runner mode has more, which
// docs/engineering/runner-mode.md lists.
type ExitCode struct {
	Code int
	// Name is the stable code of an error that has none of its own. Like the exit
	// code, it never changes once it has shipped.
	Name    string
	Meaning string
}

var exitCodes = []ExitCode{
	{ExitSuccess, "", "The command did what it was asked"},
	{ExitGeneral, "ERR-GENERAL", "Something failed that no other code covers"},
	{ExitAuth, "ERR-AUTH", "Not signed in, or the sign-in or key is not accepted"},
	{ExitNetwork, "ERR-NETWORK", "Musher could not be reached"},
	{ExitConfig, "ERR-CONFIG", "A setting or a file that was named cannot be used"},
	{ExitTimeout, "ERR-TIMEOUT", "The time to wait ran out. A deployment goes on"},
	{ExitExecution, "ERR-EXECUTION", "The build failed, Docker or BuildKit could not be reached, or the registry refused the push"},
	{ExitDeployFailed, "ERR-DEPLOY-FAILED", "The deployment failed"},
	{ExitPermission, "ERR-PERMISSION", "The role or key does not allow it"},
	{ExitConflict, "ERR-CONFLICT", "It conflicts with what is there, such as a name in use or a change made at the same time"},
	{ExitInvalidSpec, "ERR-INVALID-SPEC", "A project file is invalid, or Musher refused the values"},
	{ExitEntitlement, "ERR-ENTITLEMENT", "The plan does not include it"},
	{ExitRateLimited, "ERR-RATE-LIMITED", "Too many requests. Wait, then try again"},
	{ExitNotFound, "ERR-NOT-FOUND", "What was named does not exist, or cannot be seen"},
	{ExitConfirmation, "ERR-CONFIRMATION-NEEDED", "The command asks first, and nobody confirmed. In a script, add --yes"},
	{ExitSuperseded, "ERR-SUPERSEDED", "Another reporter of the same agent took over, or this machine's claim to a desk's worklist ended"},
	{ExitUsage, "ERR-USAGE", "The command line is wrong"},
	{ExitInterrupted, "ERR-INTERRUPTED", "Stopped with Ctrl-C"},
}

// ExitCodes are the exit codes of the public commands, in order.
func ExitCodes() []ExitCode { return slices.Clone(exitCodes) }

// CLIError represents a user-facing CLI error with actionable guidance.
type CLIError struct {
	Message string
	Hint    string
	Cause   error
	// Details are the single findings behind the message, one line each.
	Details   []string
	Code      int
	ErrorCode string
	RequestID string
	TraceID   string
}

// Error implements the error interface.
func (e *CLIError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}

	return e.Message
}

// Unwrap returns the underlying cause.
func (e *CLIError) Unwrap() error {
	return e.Cause
}

// StableCode is what a script can compare: the error's own code, or else the one
// its exit code stands for.
func (e *CLIError) StableCode() string {
	if e.ErrorCode != "" {
		return e.ErrorCode
	}

	for _, exit := range exitCodes {
		if exit.Code == e.Code && exit.Name != "" {
			return exit.Name
		}
	}

	return "ERR-GENERAL"
}

// New creates a new CLIError.
func New(code int, message string) *CLIError {
	return enrichFromCause(&CLIError{
		Message: message,
		Code:    code,
	})
}

// Wrap wraps an existing error with a CLIError.
func Wrap(code int, message string, cause error) *CLIError {
	return enrichFromCause(&CLIError{
		Message: message,
		Cause:   cause,
		Code:    code,
	})
}

// WithHint adds a hint to the error.
func (e *CLIError) WithHint(hint string) *CLIError {
	e.Hint = hint
	return e
}

// WithErrorCode adds a stable machine-readable error code.
func (e *CLIError) WithErrorCode(code string) *CLIError {
	e.ErrorCode = strings.TrimSpace(code)
	return e
}

// WithTraceID attaches a trace ID.
func (e *CLIError) WithTraceID(traceID string) *CLIError {
	e.TraceID = strings.TrimSpace(traceID)
	return e
}

// WithRequestID attaches a request correlation ID.
func (e *CLIError) WithRequestID(requestID string) *CLIError {
	e.RequestID = strings.TrimSpace(requestID)
	return e
}

// As is a convenience function for errors.As with CLIError.
func As(err error, target **CLIError) bool {
	return errors.As(err, target)
}

// --- Common error constructors ---

// ExitsWith reports whether an error ends the program with the exit code.
func ExitsWith(err error, code int) bool {
	var cliErr *CLIError

	return As(err, &cliErr) && cliErr.Code == code
}

// UsageFailure is a command line that is wrong.
func UsageFailure(message, hint string) error {
	return &CLIError{Message: message, Hint: hint, Code: ExitUsage}
}

// NotAuthenticated returns an error indicating missing credentials.
func NotAuthenticated() *CLIError {
	hint := "Run 'musher auth login' or set MUSHER_API_KEY"
	if env.Get(env.SudoUser) != "" {
		hint = "Credentials from 'musher auth login' are not accessible under sudo. " +
			"Run without sudo, or pass --api-key, or set MUSHER_API_KEY"
	}

	return &CLIError{
		Message:   "Not authenticated",
		Hint:      hint,
		Code:      ExitAuth,
		ErrorCode: "ERR-AUTH-001",
	}
}

// AuthFailed returns an error for failed authentication.
func AuthFailed(cause error) *CLIError {
	hint := "Check your API key or run 'musher auth login'"

	switch {
	case containsAny(strings.ToLower(errorString(cause)), "certificate", "x509", "tls"):
		hint = "TLS trust failed. If behind a corporate proxy, set MUSHER_NETWORK_CA_CERT_FILE to your CA bundle"
	case containsAny(strings.ToLower(errorString(cause)), "not yet valid", "clock", "expired"):
		hint = "Your system clock may be skewed. Sync your clock and retry"
	}

	return enrichFromCause(&CLIError{
		Message:   "Authentication failed",
		Hint:      hint,
		Cause:     cause,
		Code:      ExitAuth,
		ErrorCode: "ERR-AUTH-001",
	})
}

// CredentialsInvalid returns an error for invalid stored credentials.
func CredentialsInvalid(cause error) *CLIError {
	hint := "Run 'musher auth login' to re-authenticate"

	switch {
	case containsAny(strings.ToLower(errorString(cause)), "certificate", "x509", "tls"):
		hint = "TLS trust failed. If behind a corporate proxy, set MUSHER_NETWORK_CA_CERT_FILE to your CA bundle"
	case containsAny(strings.ToLower(errorString(cause)), "not yet valid", "clock", "expired"):
		hint = "Your system clock may be skewed. Sync your clock and retry"
	}

	return enrichFromCause(&CLIError{
		Message:   "Credentials invalid",
		Hint:      hint,
		Cause:     cause,
		Code:      ExitAuth,
		ErrorCode: "ERR-AUTH-001",
	})
}

// CannotPrompt returns an error when interactive prompts are unavailable.
func CannotPrompt(envVar string) *CLIError {
	return &CLIError{
		Message: "Cannot prompt in non-interactive mode",
		Hint:    fmt.Sprintf("Set %s environment variable instead", envVar),
		Code:    ExitUsage,
	}
}

// APIKeyEmpty returns an error when the API key is empty.
func APIKeyEmpty() *CLIError {
	return &CLIError{
		Message: "API key cannot be empty",
		Hint:    "Enter a valid API key or set MUSHER_API_KEY environment variable",
		Code:    ExitAuth,
	}
}

// ConfigFailed returns an error for configuration save failures.
func ConfigFailed(operation string, cause error) *CLIError {
	return enrichFromCause(&CLIError{
		Message: "Failed to " + operation,
		Hint: buildinfo.ByEdition(
			"Check file permissions for your Musher config directory or run 'musher doctor'",
			"Check file permissions for your Musher config directory"),
		Cause: cause,
		Code:  ExitConfig,
	})
}

func containsAny(s string, substrings ...string) bool {
	lower := strings.ToLower(s)
	for _, sub := range substrings {
		if strings.Contains(lower, strings.ToLower(sub)) {
			return true
		}
	}

	return false
}

func errorString(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

type requestIDCause interface {
	RequestIDValue() string
}

type traceIDCause interface {
	TraceIDValue() string
}

type hintCause interface {
	HintValue() string
}

func enrichFromCause(err *CLIError) *CLIError {
	if err == nil || err.Cause == nil {
		return err
	}

	var reqCause requestIDCause
	if errors.As(err.Cause, &reqCause) {
		err.RequestID = strings.TrimSpace(reqCause.RequestIDValue())
	}

	var traceCause traceIDCause
	if errors.As(err.Cause, &traceCause) {
		err.TraceID = strings.TrimSpace(traceCause.TraceIDValue())
	}

	var hint hintCause
	if err.Hint == "" && errors.As(err.Cause, &hint) {
		err.Hint = hint.HintValue()
	}

	return err
}
