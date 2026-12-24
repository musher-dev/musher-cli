package platform

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// EnvironmentAPI reads an organization's environments.
type EnvironmentAPI interface {
	ListEnvironments(ctx context.Context, orgID, status string) ([]client.Environment, error)
}

// EnvironmentChangeAPI reads one environment and changes it.
type EnvironmentChangeAPI interface {
	ListEnvironmentsPage(ctx context.Context, orgID, status string, limit int, cursor string) (*client.Page[client.Environment], error)
	GetEnvironment(ctx context.Context, environmentID string) (*client.Environment, error)
	CreateEnvironment(ctx context.Context, orgID string, input client.CreateEnvironmentInput) (*client.Environment, error)
	RenameEnvironment(ctx context.Context, environmentID, name string) (*client.Environment, error)
	MarkEnvironmentAsDefault(ctx context.Context, environmentID string) (*client.Environment, error)
	ArchiveEnvironment(ctx context.Context, environmentID, reason string) (*client.Environment, error)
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

	found, err := lookup("environment", wanted, environments, environmentNamed)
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

func environmentNamed(item *client.Environment) named {
	return named{id: item.ID, names: []string{item.Slug, item.Name}}
}

// ListEnvironmentsInput selects environments of the organization.
type ListEnvironmentsInput struct {
	PageInput

	// Archived lists the archived ones too.
	Archived bool
}

// ListEnvironments lists the organization's environments.
func (s *Service) ListEnvironments(
	ctx context.Context, input ListEnvironmentsInput,
) (*client.Page[client.Environment], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	status := client.EnvironmentStatusActive
	if input.Archived {
		status = client.EnvironmentStatusAll
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Environment], error) {
			return s.api.ListEnvironmentsPage(ctx, organization.ID, status, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the environments", err)
	}

	return page, nil
}

// ActiveEnvironment finds an environment that is in use, by its ID, slug or name.
func (s *Service) ActiveEnvironment(ctx context.Context, wanted string) (*client.Environment, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	return ResolveEnvironment(ctx, s.api, organization.ID, wanted)
}

// GetEnvironment finds an environment by its ID, slug or name. One that is active
// wins over an archived one of the same name.
func (s *Service) GetEnvironment(ctx context.Context, wanted string) (*client.Environment, error) {
	return find(ctx, s, wanted, &resource[client.Environment]{
		kind: "environment",
		hint: "See what exists with 'musher environment list'",
		read: func(ctx context.Context, _, id string) (*client.Environment, error) {
			return s.api.GetEnvironment(ctx, id)
		},
		owner: func(item *client.Environment) string { return item.OrganizationID },
		list: func(ctx context.Context, orgID, wanted string) ([]client.Environment, error) {
			all, err := s.api.ListEnvironments(ctx, orgID, client.EnvironmentStatusAll)
			if err != nil {
				return nil, err //nolint:wrapcheck // find says what failed
			}

			active := slices.DeleteFunc(slices.Clone(all), func(item client.Environment) bool {
				return item.Status != client.EnvironmentStatusActive
			})

			if found, err := lookup("environment", wanted, active, environmentNamed); err != nil || found != nil {
				return active, nil //nolint:nilerr // find looks it up again, and fails the same way
			}

			return all, nil
		},
		describe: environmentNamed,
	})
}

// CreateEnvironment makes an environment. Its name is the slug when none is given.
func (s *Service) CreateEnvironment(
	ctx context.Context, input client.CreateEnvironmentInput,
) (*client.Environment, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	input.Name = messageOr(input.Name, input.Slug)

	environment, err := s.api.CreateEnvironment(ctx, organization.ID, input)
	if err != nil {
		return nil, Failure("Could not create the environment "+input.Slug, err)
	}

	return environment, nil
}

// RenameEnvironment changes the name of an environment, and never its slug.
func (s *Service) RenameEnvironment(ctx context.Context, wanted, name string) (*client.Environment, error) {
	return s.changeEnvironment(ctx, wanted, "Could not rename the environment ",
		func(environment *client.Environment) (*client.Environment, error) {
			return s.api.RenameEnvironment(ctx, environment.ID, name)
		})
}

// MakeEnvironmentDefault makes an environment the one a new deployment goes to.
func (s *Service) MakeEnvironmentDefault(ctx context.Context, wanted string) (*client.Environment, error) {
	return s.changeEnvironment(ctx, wanted, "Could not make this the default environment: ",
		func(environment *client.Environment) (*client.Environment, error) {
			return s.api.MarkEnvironmentAsDefault(ctx, environment.ID)
		})
}

func (s *Service) changeEnvironment(
	ctx context.Context, wanted, failed string, change func(*client.Environment) (*client.Environment, error),
) (*client.Environment, error) {
	environment, err := s.GetEnvironment(ctx, wanted)
	if err != nil {
		return nil, err
	}

	if environment.Status != client.EnvironmentStatusActive {
		return nil, refuse("The environment "+environment.Slug+" is archived, which cannot be undone",
			"See the ones in use with 'musher environment list'")
	}

	changed, err := change(environment)
	if err != nil {
		return nil, Failure(failed+environment.Slug, err)
	}

	return changed, nil
}

// ArchivableEnvironment finds an environment to archive, and refuses one that
// deployments are in: the platform would, after somebody confirmed.
func (s *Service) ArchivableEnvironment(ctx context.Context, wanted string) (*client.Environment, error) {
	return s.changeEnvironment(ctx, wanted, "", func(environment *client.Environment) (*client.Environment, error) {
		if environment.DeploymentCount > 0 {
			return nil, refuse(
				"The environment "+environment.Slug+" still has "+counted(environment.DeploymentCount, "deployment"),
				"See them with 'musher deployment list --environment "+environment.Slug+"'")
		}

		return environment, nil
	})
}

// ArchiveEnvironment retires an environment for good.
func (s *Service) ArchiveEnvironment(
	ctx context.Context, environment *client.Environment, reason string,
) (*client.Environment, error) {
	archived, err := s.api.ArchiveEnvironment(ctx, environment.ID, reasonOr(reason))
	if err == nil {
		return archived, nil
	}

	failure := Failure("Could not archive the environment "+environment.Slug, err)

	var cliErr *clierrors.CLIError
	if environment.IsDefault && clierrors.As(failure, &cliErr) && cliErr.Code == clierrors.ExitConflict {
		return nil, cliErr.WithHint("It is the default. Another one must exist first: 'musher environment create'")
	}

	return nil, failure
}

// counted is a number of things, such as 1 deployment or 2 deployments.
func counted(count int, thing string) string {
	if count == 1 {
		return "1 " + thing
	}

	return strconv.Itoa(count) + " " + thing + "s"
}
