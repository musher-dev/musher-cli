package platform

import (
	"context"
	"slices"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// CredentialAPI reads and replaces the secrets the platform made for a deployment.
type CredentialAPI interface {
	ListGeneratedCredentials(ctx context.Context, deploymentID string) ([]client.GeneratedCredential, error)
	RevealCredential(ctx context.Context, deploymentID, key string) (*client.RevealedCredential, error)
	RotateCredential(ctx context.Context, deploymentID, key string) (*client.Deployment, error)
}

// ListCredentials lists a deployment's generated credentials, without a value.
func (s *Service) ListCredentials(
	ctx context.Context, target *DeploymentTarget,
) (*client.Page[client.GeneratedCredential], error) {
	credentials, err := s.api.ListGeneratedCredentials(ctx, target.ID())
	if err != nil {
		return nil, Failure("Could not list the credentials of "+target.Name(), err)
	}

	return &client.Page[client.GeneratedCredential]{Data: credentials}, nil
}

// GetCredential finds a generated credential by its key, without its value.
func (s *Service) GetCredential(
	ctx context.Context, target *DeploymentTarget, key string,
) (*client.GeneratedCredential, error) {
	credentials, err := s.ListCredentials(ctx, target)
	if err != nil {
		return nil, err
	}

	index := slices.IndexFunc(credentials.Data, func(known client.GeneratedCredential) bool { return known.ParameterKey == key })
	if index < 0 {
		return nil, noCredential(target, key)
	}

	return &credentials.Data[index], nil
}

func noCredential(target *DeploymentTarget, key string) error {
	return &clierrors.CLIError{
		Message: target.Name() + " has no generated credential named " + key,
		Hint:    "See them with 'musher deployment credential list --deployment " + target.Name() + "'",
		Code:    clierrors.ExitNotFound,
	}
}

// RevealCredential reads the value of a generated credential. The platform
// records who did.
func (s *Service) RevealCredential(
	ctx context.Context, target *DeploymentTarget, key string,
) (*client.RevealedCredential, error) {
	credential, err := s.api.RevealCredential(ctx, target.ID(), key)

	switch {
	case err == nil:
		return credential, nil
	case IsNotFound(err):
		return nil, noCredential(target, key)
	default:
		return nil, personOnly("Could not reveal "+key+" of "+target.Name(), err)
	}
}

// RotateCredential replaces a generated credential, and restarts what reads it.
func (s *Service) RotateCredential(
	ctx context.Context, target *DeploymentTarget, key string, wait WaitOptions, events RolloutEvents,
) (*DeploymentChange, error) {
	return s.release(ctx, target, ChangeInput{WaitOptions: wait}, events, func() error {
		if _, err := s.api.RotateCredential(ctx, target.ID(), key); err != nil {
			return Failure("Could not rotate "+key+" of "+target.Name(), err)
		}

		return nil
	})
}
