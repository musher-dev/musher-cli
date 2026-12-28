package main

import (
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// scopeOf is the organization and environment asked for.
func scopeOf(cfg *config.Config) platform.Scope {
	return platform.Scope(cfg.Scope())
}
