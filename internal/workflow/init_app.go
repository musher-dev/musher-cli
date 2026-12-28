package workflow

import (
	"github.com/musher-dev/musher-cli/internal/build/detect"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
)

// IsNew says that no document describes an app yet, and that one is to be
// described from what the directory holds.
func (p *ProjectInit) IsNew() bool {
	return p.NeedsRecipe() && !p.contents.Has(project.BlueprintFile) && len(p.contents.Components()) == 0
}

// LookForApp leaves the app out of a new project when the directory holds nothing to
// build: a recipe for it would be a guess. The project then gets only its config, and
// running init again once there is an app adds the rest.
func (p *ProjectInit) LookForApp() error {
	if !p.IsNew() {
		return nil
	}

	found, err := detect.Detect(p.options.Directory)
	if err != nil {
		return repoerrors.Wrap(repoerrors.ExitUsage, "Cannot inspect the project", err)
	}

	p.waits = found.Empty()

	return nil
}

// Waits says that [ProjectInit.LookForApp] found nothing to build.
func (p *ProjectInit) Waits() bool { return p.waits }
