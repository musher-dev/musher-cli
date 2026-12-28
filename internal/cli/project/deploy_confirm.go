package project

import (
	"strings"

	"github.com/musher-dev/musher-cli/internal/cli/source"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// confirmDeploy shows the plan and asks before doing anything irreversible.
func confirmDeploy(out *output.Writer, input *workflow.DeployInput, yes bool) error {
	prompter := prompt.New(out)
	if yes || out.NoInput || out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	out.Muted("Deploy %s", input.Name)

	if input.Project != nil {
		out.Muted("  project:     %s", source.Shown(input.Project.Project.Directory))
	}

	images, err := imageLabels(input)
	if err != nil {
		return err
	}

	for _, image := range images {
		out.Muted("  image:       %s", image)
	}

	out.Muted("  environment: %s", environmentLabel(input.Environment))

	if input.Replicas > 0 {
		out.Muted("  replicas:    %d", input.Replicas)
	}

	return askToDeploy(prompter)
}

// askToDeploy asks whether to go on with what was just shown.
func askToDeploy(prompter *prompt.Prompter) error {
	confirmed, err := prompter.Confirm("Continue?", true)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the confirmation", err)
	}

	if !confirmed {
		return &clierrors.CLIError{
			Message: "Deploy canceled",
			Code:    clierrors.ExitSuccess,
		}
	}

	return nil
}

// imageLabels renders the image, or what will be built and where it is pushed.
func imageLabels(input *workflow.DeployInput) ([]string, error) {
	if input.Project == nil {
		return []string{input.Image}, nil
	}

	builds, err := workflow.ProjectBuilds(
		input.Project.Project, input.Project.Repository, input.Project.DefaultRepository, nil)
	if err != nil {
		return nil, workflow.ExplainDeploy(err, input.Name) //nolint:wrapcheck // it says what failed
	}

	labels := make([]string, len(builds))
	for i := range builds {
		labels[i] = builds[i].Name + " (built and pushed to " + builds[i].Recipe.Repository + ")"
	}

	return labels, nil
}

// environmentLabel renders an unset environment as the implied default.
func environmentLabel(name string) string {
	if strings.TrimSpace(name) == "" {
		return "(default)"
	}

	return name
}
