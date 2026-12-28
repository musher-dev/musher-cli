package project

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/build/daemon"
	"github.com/musher-dev/musher-cli/internal/doctor"
)

func TestBuildChecks(t *testing.T) {
	t.Setenv("MUSHER_CONFIG_HOME", t.TempDir())
	t.Setenv("MUSHER_BUILD_REPOSITORY", "ghcr.io/acme/web")
	t.Setenv("MUSHER_BUILD_BUILDKIT_HOST", "")
	t.Setenv("MUSHER_BUILDKIT_HOST", "")
	t.Setenv("BUILDKIT_HOST", "")

	checks := engineChecks(build.Probes{
		Daemon: func(context.Context) (daemon.Info, error) {
			return daemon.Info{ServerVersion: "29.0.0", APIVersion: "1.52"}, nil
		},
		Standalone:     func(context.Context, string) (string, error) { return "", errors.New("unused") },
		HasCredentials: func(string) bool { return false },
	})

	if len(checks) != 3 || checks[0].Name != "Build Engine" || checks[1].Name != "Image Store" || checks[2].Name != "Registry Credentials" {
		t.Fatalf("checks = %+v, want the engine, the image store and the registry", checks)
	}

	checkBuildEngine, checkImageStore, checkRegistryCredentials := checks[0].Check, checks[1].Check, checks[2].Check

	ctx := t.Context()

	if res := checkBuildEngine(ctx); res.Status != doctor.StatusPass || !strings.Contains(res.Message, "29.0.0") {
		t.Errorf("checkBuildEngine = %+v", res)
	}

	if res := checkImageStore(ctx); res.Status != doctor.StatusWarn {
		t.Errorf("checkImageStore = %+v, want warn for the classic store", res)
	}

	if res := checkRegistryCredentials(ctx); res.Status != doctor.StatusWarn || !strings.Contains(res.Detail, "docker login ghcr.io") {
		t.Errorf("checkRegistryCredentials = %+v", res)
	}

	t.Setenv("MUSHER_BUILD_REPOSITORY", "UPPER/Case")

	if res := checkRegistryCredentials(ctx); res.Status != doctor.StatusFail {
		t.Errorf("invalid repository = %+v, want fail", res)
	}
}
