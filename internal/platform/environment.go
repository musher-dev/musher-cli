package platform

import (
	"context"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// EnvironmentAPI reads an organization's environments.
type EnvironmentAPI interface {
	ListEnvironments(ctx context.Context, orgID, status string) ([]client.Environment, error)
}

// Environment returns the environment of the scope, which a deployment can be
// created in.
func (s *Service) Environment(ctx context.Context) (*client.Environment, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	return ResolveEnvironment(ctx, s.api, organization.ID, s.scope.Environment)
}

// ResolveEnvironment finds an active environment by ID, slug or name. With none
// asked for it is the organization's default.
func ResolveEnvironment(ctx context.Context, api EnvironmentAPI, orgID, wanted string) (*client.Environment, error) {
	environments, err := api.ListEnvironments(ctx, orgID, client.EnvironmentStatusActive)
	if err != nil {
		return nil, Failure("Could not list the environments", err)
	}

	wanted = strings.TrimSpace(wanted)
	if wanted == "" {
		for index := range environments {
			if environments[index].IsDefault {
				return &environments[index], nil
			}
		}

		return nil, &clierrors.CLIError{
			Message: "The organization has no default environment",
			Hint:    "Choose one with --environment",
			Code:    clierrors.ExitUsage,
		}
	}

	found, err := lookup("environment", wanted, environments, func(item *client.Environment) named {
		return named{id: item.ID, names: []string{item.Slug, item.Name}}
	})
	if err != nil || found != nil {
		return found, err
	}

	names := make([]string, 0, len(environments))
	for index := range environments {
		names = append(names, environments[index].Label())
	}

	return nil, &clierrors.CLIError{
		Message: "No active environment named " + wanted,
		Hint:    "The organization has: " + strings.Join(names, ", "),
		Code:    clierrors.ExitNotFound,
	}
}

// environmentNames maps environment IDs onto labels, best effort: a list that
// cannot name environments is still worth showing.
func (s *Service) environmentNames(ctx context.Context, orgID string) map[string]string {
	names := map[string]string{}

	// Archived ones too: a deployment can outlive its environment.
	environments, err := s.api.ListEnvironments(ctx, orgID, client.EnvironmentStatusAll)
	if err != nil {
		return names
	}

	for index := range environments {
		names[environments[index].ID] = environments[index].Label()
	}

	return names
}
