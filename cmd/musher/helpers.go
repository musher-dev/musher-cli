package main

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// serviceKey is where a test puts the service that a command runs with, so that a
// whole command line can be run against a scripted API.
type serviceKey struct{}

// platformService returns the use cases of the platform's resources, signed in
// and in the organization and environment this command acts in.
func platformService(ctx context.Context) (*platform.Service, error) {
	if service, ok := ctx.Value(serviceKey{}).(*platform.Service); ok {
		return service, nil
	}

	api, err := requireAuthFromContext(ctx)
	if err != nil {
		return nil, err
	}

	return platform.New(api, scopeOf(config.FromContext(ctx))), nil
}

// scopeOf is the organization and environment asked for.
func scopeOf(cfg *config.Config) platform.Scope {
	return platform.Scope(cfg.Scope())
}

// configForPublicClient returns the API URL from config (no auth needed).
func configForPublicClient(ctx context.Context) string {
	return config.FromContext(ctx).APIURL()
}
