package projecttest

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/build/core"
)

// Digest is that of every image Builder builds.
const Digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// Builder is a Builder that never touches a daemon.
type Builder struct {
	// Err is what a build fails with.
	Err error
	// Events are sent during a build.
	Events []core.Event
	// Request is the last one.
	Request core.Request
}

// Build implements core.Builder.
//
//nolint:gocritic // hugeParam: implements core.Builder.
func (s *Builder) Build(_ context.Context, req core.Request, events chan<- core.Event) (core.Result, error) {
	s.Request = req

	for i := range s.Events {
		events <- s.Events[i]
	}

	if s.Err != nil {
		return core.Result{}, s.Err
	}

	return core.Result{
		Ref: req.Ref() + "@" + Digest, Repository: req.Recipe.Repository, Tag: req.Tag,
		Digest: Digest, Platform: req.Platform, RecipeDigest: req.Recipe.Digest(), Duration: 1500 * time.Millisecond,
	}, nil
}

// Engine is the workflow.BuildEngine that always answers this builder.
func (s *Builder) Engine() func(core.Recipe) (core.Builder, error) {
	return func(core.Recipe) (core.Builder, error) { return s, nil }
}
