package workflow

import (
	"errors"
	"path/filepath"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// deployErrorCodePrefix namespaces platform deployment codes in CLI output.
const deployErrorCodePrefix = "ERR-DEPLOY-"

// ExplainBuild maps a workflow build error onto the CLI's error contract. It
// returns nil when err is not a build error. command names the verb for the
// usage hint.
func ExplainBuild(err error, command string) error {
	var usageErr *UsageError
	if errors.As(err, &usageErr) {
		return &repoerrors.CLIError{
			Message: usageErr.Error(),
			Hint:    "Run 'musher " + command + " --help' for the accepted forms",
			Code:    repoerrors.ExitUsage,
		}
	}

	var buildErr *BuildError
	if !errors.As(err, &buildErr) {
		return repoerrors.Wrap(repoerrors.ExitExecution, "Build failed", err)
	}

	switch buildErr.Reason {
	case BuildCanceled:
		return &repoerrors.CLIError{Message: "Build canceled", Code: repoerrors.ExitInterrupted}
	case BuildUnreachable:
		return repoerrors.Wrap(repoerrors.ExitExecution, "Cannot reach the image builder", buildErr.Err).
			WithHint("Run 'musher doctor' to check Docker and BuildKit")
	case BuildPushDenied:
		return repoerrors.Wrap(repoerrors.ExitExecution, "The registry refused the push", buildErr.Err).
			WithHint("Run 'docker login " + buildErr.Host + "', then try again")
	default:
		return repoerrors.Wrap(repoerrors.ExitExecution, "Build failed", buildErr.Err)
	}
}

// ExplainInit maps an error about the directory or the flags onto the CLI's
// error contract.
func ExplainInit(err error) error {
	var invalid *InvalidAppError
	if errors.As(err, &invalid) {
		return repoerrors.Wrap(repoerrors.ExitInvalidSpec, "Cannot convert "+shown(invalid.Path), invalid.Err).
			WithHint("Fix the file and run 'musher init' again, or move it away to start afresh")
	}

	var unusable *project.PathError
	if errors.As(err, &unusable) {
		return &repoerrors.CLIError{
			Message: shown(unusable.Path) + " " + unusable.Reason,
			Hint:    "Nothing was written. Mend it, or move it away, and run 'musher init' again",
			Code:    repoerrors.ExitUsage,
		}
	}

	var usage *UsageError
	if errors.As(err, &usage) {
		return &repoerrors.CLIError{
			Message: "Cannot write the project: " + usage.Error(),
			Hint:    "Nothing was written. Run 'musher init --help' for what the flags accept",
			Code:    repoerrors.ExitUsage,
		}
	}

	return repoerrors.Wrap(repoerrors.ExitGeneral, "Cannot write the project", err).
		WithHint("Run 'musher init' again: it keeps what is there")
}

// ExplainDeploy maps a workflow error onto the CLI's error contract.
//
// Deployment failure copy is not owned here on purpose. The platform ships
// title, detail, remediation, origin and retryability on the wire so that a CLI
// built before an error code existed still renders it correctly; a local
// registry would go stale on the first server release.
func ExplainDeploy(err error, name string) error {
	var deployErr *DeployError
	if errors.As(err, &deployErr) {
		return deploymentFailedError(deployErr, name)
	}

	var buildErr *BuildError
	if errors.As(err, &buildErr) {
		return ExplainBuild(err, "deploy")
	}

	if cliErr := convergeFailure(err, name); cliErr != nil {
		return cliErr
	}

	// A malformed invocation is the user's typo, not the platform's verdict, so
	// it exits like any other usage error rather than like a failed deployment.
	var usageErr *UsageError
	if errors.As(err, &usageErr) {
		return &repoerrors.CLIError{
			Message: usageErr.Error(),
			Hint:    "Run 'musher deploy --help' for the accepted forms",
			Code:    repoerrors.ExitUsage,
		}
	}

	switch {
	case errors.Is(err, ErrDeployTimedOut):
		return &repoerrors.CLIError{
			Message:   "Timed out waiting for the deployment to become ready",
			Hint:      "The deployment is still running. Follow it with 'musher status " + name + " --watch'",
			Code:      repoerrors.ExitTimeout,
			ErrorCode: "ERR-DEPLOY-TIMEOUT",
		}
	case errors.Is(err, ErrDeployAborted):
		return &repoerrors.CLIError{
			Message:   "The deployment was changed outside this command",
			Hint:      "Check who suspended or deleted it with 'musher status " + name + "'",
			Code:      repoerrors.ExitConflict,
			ErrorCode: "ERR-DEPLOY-ABORTED",
		}
	default:
		return platform.Failure("Deploy failed", err) //nolint:wrapcheck // the use case says what failed
	}
}

// convergeFailure maps the errors the converge loop raises — an invalid
// document, a natural key held by something else — onto CLI errors with a
// hint that names the offending slug. It returns nil for anything else.
func convergeFailure(err error, name string) error {
	var takenErr *NameTakenError
	if errors.As(err, &takenErr) {
		return &repoerrors.CLIError{
			Message: "A deployment named " + strconv.Quote(takenErr.Name) + " exists already",
			Hint: "Give this one another name, as in 'musher deploy NAME ...', or change the one there is with 'musher deployment update " +
				takenErr.Name + "'",
			Code:      repoerrors.ExitConflict,
			ErrorCode: "ERR-DEPLOY-NAME-TAKEN",
		}
	}

	var specErr *SpecError
	if errors.As(err, &specErr) {
		what, hint := "The deployment is", "Change the flags listed above. What no flag sets needs a project: 'musher init' writes one"
		if specErr.Project {
			what, hint = "The project's documents are", "Fix the fields listed above in the files they name and run the command again"
		}

		if specErr.Document == DocumentValues {
			what, hint = "The values the app was given are", "Change the values listed above with --param NAME=VALUE, or --param-file for a secret. "+
				"A connection is set up in the Console"
		}

		return &repoerrors.CLIError{
			Message:   what + " not valid for the platform: " + specErr.Error(),
			Hint:      hint,
			Details:   specErr.Lines(),
			Code:      repoerrors.ExitInvalidSpec,
			ErrorCode: "ERR-DEPLOY-SPEC-INVALID",
		}
	}

	var projectErr *ProjectError
	if errors.As(err, &projectErr) {
		return &repoerrors.CLIError{
			Message: "The project cannot be deployed: " + projectErr.Error(),
			Hint:    "Fix the document and run the command again",
			Code:    repoerrors.ExitInvalidSpec,
		}
	}

	var missingErr *MissingParametersError
	if errors.As(err, &missingErr) {
		return &repoerrors.CLIError{
			Message: "Nothing was built or deployed: " + missingErr.Error(),
			Hint: "Pass --env KEY=VALUE for the environment variable a parameter feeds, " +
				"or give the parameter a default or a generator in blueprint.yaml",
			Code: repoerrors.ExitUsage,
		}
	}

	var foreignErr *ForeignDeploymentError
	if errors.As(err, &foreignErr) {
		return &repoerrors.CLIError{
			Message: "Refusing to update " + strconv.Quote(foreignErr.Name) + ": " + foreignErr.Error(),
			Hint: "Deploy under another name (--name), or delete the existing one with " +
				"'musher deployment delete " + foreignErr.Name + "', which deletes its data too",
			Code:      repoerrors.ExitConflict,
			ErrorCode: "ERR-DEPLOY-FOREIGN-BLUEPRINT",
		}
	}

	var conflictErr *ConflictError
	if errors.As(err, &conflictErr) {
		return &repoerrors.CLIError{
			Message:   "The " + conflictErr.Resource + " " + strconv.Quote(conflictErr.Slug) + " could not be updated",
			Hint:      conflictHint(conflictErr, name),
			Cause:     conflictErr.Err,
			Code:      repoerrors.ExitConflict,
			ErrorCode: "ERR-DEPLOY-CONFLICT",
		}
	}

	return nil
}

// conflictHint explains a natural-key conflict in terms of the slug.
func conflictHint(conflictErr *ConflictError, name string) string {
	switch {
	case conflictErr.Resource == DocumentDeployment:
		return "Another deploy of " + strconv.Quote(conflictErr.Slug) +
			" is in progress; wait for it, then run 'musher status " + name + "'"
	case client.ProblemOf(conflictErr.Err).Slug() == client.SlugRevisionConflict:
		return "Someone else edited the " + conflictErr.Resource + " draft " + strconv.Quote(conflictErr.Slug) +
			" at the same time; run the command again"
	default:
		return "The " + conflictErr.Resource + " slug " + strconv.Quote(conflictErr.Slug) +
			" is held by something this deploy cannot adopt (managed elsewhere, or in a state that " +
			"refuses changes). Deploy under another name, or resolve it in the Console"
	}
}

// deploymentFailedError renders the platform's own failure account.
func deploymentFailedError(deployErr *DeployError, name string) error {
	cliErr := &repoerrors.CLIError{
		Message:   wording.MessageOr(deployErr.Title, "The deployment failed"),
		Hint:      deployErr.Remediation,
		Code:      repoerrors.ExitDeployFailed,
		ErrorCode: deployErrorCodePrefix + wording.MessageOr(deployErr.Code, "UNKNOWN"),
	}

	if deployErr.Detail != "" {
		cliErr.Cause = repoerrors.Errorf("%s", deployErr.Detail)
	}

	// A retry hint is only offered when the server both calls the failure
	// retryable and currently permits the RETRY action. Suggesting a command
	// the server will reject is worse than suggesting none.
	if deployErr.CanRetry && name != "" {
		retry := "Retry with 'musher deploy " + name + "'"
		if cliErr.Hint == "" {
			cliErr.Hint = retry
		} else {
			cliErr.Hint += ". " + retry
		}
	}

	return cliErr
}

// shown is a path as a person reads one, on every system.
func shown(file string) string { return wording.Printable(filepath.ToSlash(file)) }
