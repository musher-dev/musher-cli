package project

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/doctor"
)

// EngineChecks are what `musher doctor` checks of building images on this machine.
func EngineChecks() []doctor.NamedCheck { return engineChecks(build.DefaultProbes()) }

func engineChecks(probes build.Probes) []doctor.NamedCheck {
	return []doctor.NamedCheck{
		{Name: "Build Engine", Check: func(ctx context.Context) doctor.Result {
			return fromBuildCheck(build.CheckBuilder(ctx, config.FromContext(ctx).BuildKitHost(), probes))
		}},
		{Name: "Image Store", Check: func(ctx context.Context) doctor.Result {
			return fromBuildCheck(build.CheckImageStore(ctx, config.FromContext(ctx).BuildKitHost(), probes))
		}},
		{Name: "Registry Credentials", Check: func(ctx context.Context) doctor.Result {
			return fromBuildCheck(build.CheckRegistryCredentials(config.FromContext(ctx).BuildRepository(), probes))
		}},
	}
}

func fromBuildCheck(res build.CheckResult) doctor.Result {
	status := doctor.StatusPass

	switch res.Status {
	case build.CheckPass:
		status = doctor.StatusPass
	case build.CheckWarn:
		status = doctor.StatusWarn
	case build.CheckFail:
		status = doctor.StatusFail
	}

	return doctor.Result{Status: status, Message: res.Message, Detail: res.Detail}
}
