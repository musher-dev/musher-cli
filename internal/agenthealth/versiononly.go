package agenthealth

import (
	"context"
	"regexp"
)

// versionOnly reads the version of a harness with `--version` and nothing else yet. The
// platform takes no reports of it (https://github.com/musher-dev/platform-api/issues/3625).
type versionOnly struct {
	ask     question
	version *regexp.Regexp
}

func versionOnlyOf(program string, version *regexp.Regexp) versionOnly {
	return versionOnly{version: version, ask: func(ctx context.Context, args ...string) ([]byte, error) { return ask(ctx, program, nil, args) }}
}

// Version implements Harness.
func (v *versionOnly) Version(ctx context.Context) (version string, ready Reading) {
	return versionOf(ctx, v.ask, v.version)
}

// Standing implements Harness.
func (v *versionOnly) Standing(ctx context.Context) Standing {
	standing := Standing{SignedIn: unknown}
	standing.Version, standing.Ready = v.Version(ctx)

	return standing
}

// Conversations implements Harness. They are unknown.
func (*versionOnly) Conversations(context.Context) Conversations { return Conversations{} }
