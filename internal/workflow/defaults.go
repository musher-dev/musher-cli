package workflow

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/session"
)

// sizeTimeout bounds asking the platform which compute profile it recommends.
const sizeTimeout = 10 * time.Second

// NewDeployInput is the request to deploy an image before flags apply: the
// configured context and the defaults every deploy starts from.
func NewDeployInput(cfg *config.Config) *DeployInput {
	return &DeployInput{
		Kind:         deployspec.KindService,
		Replicas:     1,
		Environment:  cfg.Scope().Environment,
		Organization: cfg.Scope().Organization,
		Size:         cfg.DeploySize(),
	}
}

// NewProjectInput is the request to deploy a project before flags apply. It
// asks for no replica count: a new deployment gets the platform's, and one
// that runs keeps its own.
func NewProjectInput(source *project.Project, cfg *config.Config) *DeployInput {
	return &DeployInput{
		Name:         source.Slug,
		Environment:  cfg.Scope().Environment,
		Organization: cfg.Scope().Organization,
		Project: &ProjectInput{
			Project:           source,
			DefaultRepository: cfg.BuildRepository(),
			DefaultSize:       cfg.DeploySize(),
		},
	}
}

// InitialSize names the compute profile that deploy would run a new app on: the
// deploy.size setting, or else the one the platform recommends. Asking for it
// takes no login, and gives up before anyone minds.
func InitialSize(cfg *config.Config) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if size := cfg.DeploySize(); size != "" {
			return size, nil
		}

		askCtx, cancel := context.WithTimeout(ctx, sizeTimeout)
		defer cancel()

		return session.NewPublicAPIClient(cfg.APIURL()).GetRecommendedComputeProfile(askCtx)
	}
}
