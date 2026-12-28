package workflow_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func TestDeployFailureMapsTimeoutAndAbort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode int
		wantHint string
	}{
		{
			name:     "timeout",
			err:      workflow.ErrDeployTimedOut,
			wantCode: clierrors.ExitTimeout,
			wantHint: "musher status api --watch",
		},
		{
			name:     "aborted",
			err:      workflow.ErrDeployAborted,
			wantCode: clierrors.ExitConflict,
			wantHint: "musher status api",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cliErr *clierrors.CLIError
			if !clierrors.As(workflow.ExplainDeploy(tt.err, "api"), &cliErr) {
				t.Fatal("expected a *CLIError")
			}

			if cliErr.Code != tt.wantCode {
				t.Errorf("code = %d, want %d", cliErr.Code, tt.wantCode)
			}

			if !strings.Contains(cliErr.Hint, tt.wantHint) {
				t.Errorf("hint = %q, want %q", cliErr.Hint, tt.wantHint)
			}
		})
	}
}

func TestDeployFailureWithoutRetryOffersNoRetryCommand(t *testing.T) {
	t.Parallel()

	err := workflow.ExplainDeploy(&workflow.DeployError{
		Code:        "QUOTA",
		Title:       "Quota exceeded",
		Remediation: "Raise the quota",
		IsRetryable: true,
		CanRetry:    false,
	}, "api")

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatal("expected a *CLIError")
	}

	if strings.Contains(cliErr.Hint, "Retry with") {
		t.Errorf("hint = %q, want no retry suggestion the server would reject", cliErr.Hint)
	}

	if cliErr.Hint != "Raise the quota" {
		t.Errorf("hint = %q, want the server's remediation verbatim", cliErr.Hint)
	}
}

func TestDeployFailureUsesFallbackCopyWhenTheServerSaysNothing(t *testing.T) {
	t.Parallel()

	var cliErr *clierrors.CLIError
	if !clierrors.As(workflow.ExplainDeploy(&workflow.DeployError{}, ""), &cliErr) {
		t.Fatal("expected a *CLIError")
	}

	if cliErr.Message != "The deployment failed" || cliErr.ErrorCode != "ERR-DEPLOY-UNKNOWN" {
		t.Errorf("cliErr = %+v", cliErr)
	}
}

func TestDeployFailureConflictHintsNameTheSlug(t *testing.T) {
	t.Parallel()

	revisionConflict := &client.HTTPStatusError{
		Status:  409,
		Problem: &client.Problem{Type: "/errors/revision-conflict", Status: 409},
	}

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "component slug held elsewhere",
			err: &workflow.ConflictError{
				Resource: workflow.DocumentComponent, Slug: "api",
				Err: &client.HTTPStatusError{Status: 409},
			},
			want: `component slug "api" is held`,
		},
		{
			name: "concurrent draft edit",
			err:  &workflow.ConflictError{Resource: workflow.DocumentBlueprint, Slug: "api", Err: revisionConflict},
			want: "at the same time",
		},
		{
			name: "deployment race",
			err: &workflow.ConflictError{
				Resource: workflow.DocumentDeployment, Slug: "api",
				Err: &client.HTTPStatusError{Status: 409},
			},
			want: "musher status api",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cliErr *clierrors.CLIError
			if err := workflow.ExplainDeploy(tt.err, "api"); !errors.As(err, &cliErr) ||
				cliErr.Code != clierrors.ExitConflict || !strings.Contains(cliErr.Hint, tt.want) {
				t.Errorf("ExplainDeploy() = %+v, want hint containing %q", err, tt.want)
			}
		})
	}
}

// TestInitialSize takes the user's setting, and otherwise asks the platform.
func TestInitialSize(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_DEPLOY_SIZE", "mine")

	if size, err := workflow.InitialSize(config.Load())(t.Context()); err != nil || size != "mine" {
		t.Errorf("size = %q, %v, want the setting", size, err)
	}

	t.Setenv("MUSHER_DEPLOY_SIZE", "")

	if size, err := workflow.InitialSize(config.Load())(t.Context()); err == nil {
		t.Errorf("size = %q, want an error from an API that is not there", size)
	}
}
