package kit

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/session"
)

// SignedIn answers the use cases of the platform's resources, signed in and in the
// organization and environment this command acts in. It is the program's Factory.Service.
func SignedIn(ctx context.Context) (*platform.Service, error) {
	api, err := session.RequireAuthFromContext(ctx)
	if err != nil {
		return nil, err
	}

	return platform.New(api, platform.Scope(config.FromContext(ctx).Scope())), nil
}
