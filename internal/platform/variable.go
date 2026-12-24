package platform

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// VariableAPI reads and changes an organization's variables, and reads what each
// deployment took from them.
type VariableAPI interface {
	ListVariables(ctx context.Context, orgID, search string, limit int, cursor string) (*client.Page[client.Variable], error)
	GetVariable(ctx context.Context, orgID, variableID string) (*client.Variable, error)
	CreateVariable(ctx context.Context, orgID string, input *client.CreateVariableInput) (*client.Variable, error)
	UpdateVariable(ctx context.Context, orgID, variableID string, input *client.UpdateVariableInput) (*client.Variable, error)
	SetVariableOverride(ctx context.Context, orgID, variableID, environmentID string, value client.JSON) (*client.Variable, error)
	DeleteVariableOverride(ctx context.Context, orgID, variableID, environmentID string) error
	DeleteVariable(ctx context.Context, orgID, variableID string) error
	GetResolution(ctx context.Context, deploymentID string) (*client.DeploymentResolution, error)
}

// VariableInfo is a variable, with its environments named. The value of a secret
// is never in it.
type VariableInfo struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Description string `json:"description"`
	IsSecret    bool   `json:"isSecret"`
	// HasValue says whether an environment without a value of its own reads one, and
	// Value is that one. It is null when it is secret.
	HasValue bool        `json:"hasValue"`
	Value    client.JSON `json:"value"`
	// EnvironmentValues are what single environments read instead.
	EnvironmentValues []EnvironmentValue `json:"environmentValues"`
	// Environments are the ones that may read it, and null for all of them.
	Environments []string  `json:"environments"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// EnvironmentValue is what one environment reads instead of the variable's value.
type EnvironmentValue struct {
	Environment string `json:"environment"`
	// Value is null when it is secret.
	Value client.JSON `json:"value"`

	environmentID string
}

// VariableChange is a variable after a change of it, and what the change means for
// the deployments that read it.
type VariableChange struct {
	*VariableInfo

	// NeedsRefresh are the deployments that run with an older value until somebody
	// refreshes them. It is null when that could not be told.
	NeedsRefresh []string `json:"needsRefresh"`
	// WithoutValue are the ones that read it and have no value any more. They keep
	// the one they run with, and their next refresh fails.
	WithoutValue []string `json:"withoutValue"`
}

func variableInfo(variable *client.Variable, environments map[string]string) *VariableInfo {
	info := &VariableInfo{
		ID: variable.ID, Path: variable.Path, Description: variable.Description, IsSecret: variable.IsSensitive,
		UpdatedAt:         latest(variable.UpdatedAt, variable.CreatedAt),
		EnvironmentValues: make([]EnvironmentValue, 0, len(variable.Overrides)),
	}

	// The platform sends no secret. This holds even if it did.
	shown := func(value client.JSON) client.JSON {
		if variable.IsSensitive {
			return ""
		}

		return value
	}

	if value := variable.OrganizationValue; value != nil {
		info.HasValue, info.Value = true, shown(value.Value)
	}

	for index := range variable.Overrides {
		override := &variable.Overrides[index]
		info.EnvironmentValues = append(info.EnvironmentValues, EnvironmentValue{
			Environment:   messageOr(environments[override.EnvironmentID], override.EnvironmentID),
			Value:         shown(override.Value),
			environmentID: override.EnvironmentID,
		})
	}

	if variable.EnvironmentAccess == client.EnvironmentAccessListed {
		info.Environments = make([]string, 0, len(variable.EnvironmentIDs))
		for _, id := range variable.EnvironmentIDs {
			info.Environments = append(info.Environments, messageOr(environments[id], id))
		}
	}

	return info
}

// latest is when something last changed: when it was made, if never since.
func latest(updated, created client.APITime) time.Time {
	if updated.IsZero() {
		return created.UTC()
	}

	return updated.UTC()
}

// ListVariablesInput selects variables of the organization.
type ListVariablesInput struct {
	PageInput

	// Search keeps the ones whose path contains it.
	Search string
}

// ListVariables lists the organization's variables, by path.
func (s *Service) ListVariables(ctx context.Context, input ListVariablesInput) (*client.Page[*VariableInfo], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Variable], error) {
			return s.api.ListVariables(ctx, organization.ID, input.Search, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the variables", err)
	}

	names := s.environmentNames(ctx, organization.ID)
	list := &client.Page[*VariableInfo]{Data: make([]*VariableInfo, 0, len(page.Data)), Meta: page.Meta}

	for index := range page.Data {
		list.Data = append(list.Data, variableInfo(&page.Data[index], names))
	}

	return list, nil
}

// GetVariable finds a variable by its path or ID.
func (s *Service) GetVariable(ctx context.Context, wanted string) (*VariableInfo, error) {
	variable, err := find(ctx, s, wanted, &resource[client.Variable]{
		kind:  "variable",
		hint:  "See what exists with 'musher variable list'",
		read:  s.api.GetVariable,
		owner: func(*client.Variable) string { return "" },
		list: func(ctx context.Context, orgID, wanted string) ([]client.Variable, error) {
			return all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.Variable], error) {
				return s.api.ListVariables(ctx, orgID, wanted, limit, cursor)
			})
		},
		describe: func(item *client.Variable) named { return named{id: item.ID, names: []string{item.Path}} },
	})
	if err != nil {
		return nil, err
	}

	return s.describeVariable(ctx, variable)
}

func (s *Service) describeVariable(ctx context.Context, variable *client.Variable) (*VariableInfo, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	return variableInfo(variable, s.environmentNames(ctx, organization.ID)), nil
}

// CreateVariableInput makes a variable.
type CreateVariableInput struct {
	Path string
	// Value is what every environment reads, or only Environment when that is given.
	Value       client.JSON
	Environment string
	Secret      bool
	Description string
	// AvailableIn are the environments that may read it. None are all of them.
	AvailableIn []string
}

// CreateVariable makes a variable. No deployment reads it yet.
func (s *Service) CreateVariable(ctx context.Context, input *CreateVariableInput) (*VariableChange, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	request := &client.CreateVariableInput{Path: input.Path, IsSensitive: input.Secret, Description: input.Description}

	if input.Environment == "" {
		request.Value = input.Value
	} else {
		environment, resolveErr := ResolveEnvironment(ctx, s.api, organization.ID, input.Environment)
		if resolveErr != nil {
			return nil, resolveErr
		}

		request.Overrides = []client.VariableOverrideInput{{EnvironmentID: environment.ID, Value: input.Value}}
	}

	if len(input.AvailableIn) > 0 {
		request.EnvironmentAccess = client.EnvironmentAccessListed
		if request.EnvironmentIDs, err = s.environmentIDs(ctx, organization.ID, input.AvailableIn); err != nil {
			return nil, err
		}
	}

	variable, err := s.api.CreateVariable(ctx, organization.ID, request)
	if err != nil {
		failure := Failure("Could not create the variable "+input.Path, err)

		var cliErr *clierrors.CLIError
		if client.ProblemOf(err).Slug() == client.SlugResourceConflict && clierrors.As(failure, &cliErr) {
			return nil, cliErr.WithHint("Change one that exists with 'musher variable update " + input.Path + "'")
		}

		return nil, failure
	}

	info, err := s.describeVariable(ctx, variable)

	return &VariableChange{VariableInfo: info, NeedsRefresh: []string{}, WithoutValue: []string{}}, err
}

func (s *Service) environmentIDs(ctx context.Context, orgID string, wanted []string) ([]string, error) {
	ids := make([]string, 0, len(wanted))

	for _, name := range wanted {
		environment, err := ResolveEnvironment(ctx, s.api, orgID, name)
		if err != nil {
			return nil, err
		}

		ids = append(ids, environment.ID)
	}

	return ids, nil
}

// UpdateVariableInput changes what is set and leaves the rest.
type UpdateVariableInput struct {
	// Environment changes only the value that this environment reads. Nil changes
	// the one for all of them.
	Environment *client.Environment
	// Value is the new value, and Clear takes it away.
	Value client.JSON
	Clear bool

	// Secret hides the value for good.
	Secret      bool
	Description *string
	// AvailableIn are the environments that may read it. Nil leaves them, and an
	// empty list is all of them.
	AvailableIn *[]string
}

// UpdateVariable changes a variable, and says which deployments still run with
// what it was.
func (s *Service) UpdateVariable(
	ctx context.Context, variable *VariableInfo, input *UpdateVariableInput,
) (*VariableChange, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	var changed *client.Variable

	if input.Environment == nil {
		changed, err = s.updateVariable(ctx, organization.ID, variable, input)
	} else {
		changed, err = s.updateOverride(ctx, organization.ID, variable, input)
	}

	if err != nil {
		return nil, Failure("Could not change the variable "+variable.Path, err)
	}

	info, err := s.describeVariable(ctx, changed)
	if err != nil {
		return nil, err
	}

	change := &VariableChange{VariableInfo: info}

	readers, err := s.variableReaders(ctx, organization.ID, variable.Path)
	if err != nil {
		return change, nil //nolint:nilerr // the change is made; what reads it is left as not known
	}

	change.NeedsRefresh, change.WithoutValue = outdated(changed, readers)

	return change, nil
}

func (s *Service) updateVariable(
	ctx context.Context, orgID string, variable *VariableInfo, input *UpdateVariableInput,
) (*client.Variable, error) {
	request := &client.UpdateVariableInput{Value: input.Value, IsSensitive: input.Secret, Description: input.Description}
	if input.Clear {
		request.Value = client.JSONNull
	}

	if input.AvailableIn != nil {
		ids, err := s.environmentIDs(ctx, orgID, *input.AvailableIn)
		if err != nil {
			return nil, err
		}

		request.EnvironmentIDs, request.EnvironmentAccess = &ids, client.EnvironmentAccessListed
		if len(ids) == 0 {
			request.EnvironmentAccess = client.EnvironmentAccessAll
		}
	}

	return s.api.UpdateVariable(ctx, orgID, variable.ID, request) //nolint:wrapcheck // UpdateVariable says what failed
}

func (s *Service) updateOverride(
	ctx context.Context, orgID string, variable *VariableInfo, input *UpdateVariableInput,
) (*client.Variable, error) {
	environment := input.Environment

	if !input.Clear {
		//nolint:wrapcheck // UpdateVariable says what failed
		return s.api.SetVariableOverride(ctx, orgID, variable.ID, environment.ID, input.Value)
	}

	if variable.ownValue(environment.ID) == nil {
		return nil, refuse(variable.Path+" has no value of its own in "+environment.Label(),
			"See its values with 'musher variable get "+variable.Path+"'")
	}

	if err := s.api.DeleteVariableOverride(ctx, orgID, variable.ID, environment.ID); err != nil {
		return nil, err //nolint:wrapcheck // UpdateVariable says what failed
	}

	return s.api.GetVariable(ctx, orgID, variable.ID) //nolint:wrapcheck // UpdateVariable says what failed
}

func (v *VariableInfo) ownValue(environmentID string) *EnvironmentValue {
	for index := range v.EnvironmentValues {
		if own := &v.EnvironmentValues[index]; own.environmentID == environmentID {
			return own
		}
	}

	return nil
}

// ReplacedValue is the value that a new one for an environment, or for all of them
// when that is nil, takes the place of. It is empty when it is secret, or there is
// none.
func (v *VariableInfo) ReplacedValue(environment *client.Environment) client.JSON {
	if environment != nil {
		if own := v.ownValue(environment.ID); own != nil {
			return own.Value
		}
	}

	return v.Value
}

// variableReader is a deployment that runs with a value of a variable.
type variableReader struct {
	name          string
	environmentID string
	pinned        *client.PinnedValue
}

// How variableReaders reads the deployments: a few at a time, and not for longer
// than somebody waits for an answer that is only advice.
const (
	readersAtOnce  = 8
	readersTimeout = 20 * time.Second
)

// variableReaders finds the deployments that read a variable. The platform keeps
// this only by deployment: each has a record of the values it took.
func (s *Service) variableReaders(ctx context.Context, orgID, path string) ([]variableReader, error) {
	ctx, stop := context.WithTimeout(ctx, readersTimeout)
	defer stop()

	deployments, err := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.Deployment], error) {
		return s.api.ListDeployments(ctx, orgID, client.DeploymentFilter{}, limit, cursor)
	})
	if err != nil {
		return nil, Failure("Could not list deployments", err)
	}

	var (
		lock  sync.Mutex
		found []variableReader
	)

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(readersAtOnce)

	for index := range deployments {
		deployment := &deployments[index]
		if deployment.Status.Phase == PhaseDeleted {
			continue
		}

		group.Go(func() error {
			resolution, err := s.api.GetResolution(groupCtx, deployment.Metadata.ID)
			if IsNotFound(err) {
				return nil // it took no values yet
			}

			if err != nil {
				return Failure("Could not read what "+deployment.Metadata.Name+" runs with", err)
			}

			if pinned := resolution.PinnedVariable(path); pinned != nil {
				lock.Lock()
				defer lock.Unlock()

				found = append(found, variableReader{
					name: deployment.Metadata.Name, environmentID: deployment.Spec.EnvironmentID, pinned: pinned,
				})
			}

			return nil
		})
	}

	if err := group.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // each read says what failed
	}

	slices.SortFunc(found, func(one, other variableReader) int { return strings.Compare(one.name, other.name) })

	return found, nil
}

// outdated sorts the deployments that do not run with the value they would get
// now: those that would get another, and those that would get none.
func outdated(variable *client.Variable, readers []variableReader) (stale, without []string) {
	stale, without = []string{}, []string{}

	for index := range readers {
		reader := &readers[index]
		now := valueIn(variable, reader.environmentID)

		switch {
		case now == nil:
			without = append(without, reader.name)
		case *now != *reader.pinned:
			stale = append(stale, reader.name)
		}
	}

	return stale, without
}

// valueIn names the value a deployment in an environment would get now, or is nil
// when it would get none.
func valueIn(variable *client.Variable, environmentID string) *client.PinnedValue {
	if variable.EnvironmentAccess == client.EnvironmentAccessListed && !slices.Contains(variable.EnvironmentIDs, environmentID) {
		return nil
	}

	for index := range variable.Overrides {
		if own := &variable.Overrides[index]; own.EnvironmentID == environmentID {
			return &client.PinnedValue{ID: own.ID, Version: strconv.Itoa(own.Version)}
		}
	}

	if value := variable.OrganizationValue; value != nil {
		return &client.PinnedValue{ID: value.ID, Version: strconv.Itoa(value.Version)}
	}

	return nil
}

// VariableDeletion is a variable that is gone, or is about to be.
type VariableDeletion struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// ReadBy are the deployments that run with a value of it, which they keep. It is
	// null when that could not be told.
	ReadBy []string `json:"readBy"`
	// Environments are the ones that have a value of their own, which goes too.
	Environments []string `json:"-"`
}

// VariableToDelete finds a variable to delete, and what reads it.
func (s *Service) VariableToDelete(ctx context.Context, wanted string) (*VariableDeletion, error) {
	variable, err := s.GetVariable(ctx, wanted)
	if err != nil {
		return nil, err
	}

	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	deletion := &VariableDeletion{ID: variable.ID, Path: variable.Path}
	for index := range variable.EnvironmentValues {
		deletion.Environments = append(deletion.Environments, variable.EnvironmentValues[index].Environment)
	}

	readers, err := s.variableReaders(ctx, organization.ID, variable.Path)
	if err != nil {
		return deletion, nil //nolint:nilerr // what reads it is left as not known, and the question says so
	}

	deletion.ReadBy = make([]string, 0, len(readers))
	for index := range readers {
		deletion.ReadBy = append(deletion.ReadBy, readers[index].name)
	}

	return deletion, nil
}

// DeleteVariable deletes a variable and all its values.
func (s *Service) DeleteVariable(ctx context.Context, deletion *VariableDeletion) (*VariableDeletion, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.DeleteVariable(ctx, organization.ID, deletion.ID); err != nil {
		return nil, Failure("Could not delete the variable "+deletion.Path, err)
	}

	return deletion, nil
}
