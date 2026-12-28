package deployment

import (
	"context"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

func TestStatusNameFromAProjectBeingEdited(t *testing.T) {
	clitest.InProject(t, "shop")
	testutil.WriteTree(t, ".", map[string]string{".musher/blueprint.yaml": "a: ["})

	if name, err := source.ProjectDeployment(clitest.DiscardWriter()); err != nil || name != "shop" {
		t.Errorf("name = %q, %v, want the project's slug", name, err)
	}

	testutil.WriteTree(t, ".", map[string]string{".musher/config.yaml": "a: ["})

	_, err := source.ProjectDeployment(clitest.DiscardWriter())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "Name the deployment")
}

// TestDeploymentFlagDefaultsToTheProject checks --deployment, which a command for
// something inside a deployment takes.
func TestDeploymentFlagDefaultsToTheProject(t *testing.T) {
	type widget struct{ Name string }

	owner := ""
	command := func() *cobra.Command {
		return kit.NewGetCmd(kit.Factory{}, &kit.GetSpec[widget]{
			Use: "get <name>", Local: true, OfDeployment: true,
			Fetch: func(_ context.Context, c *kit.Call) (widget, error) {
				owner = c.Deployment

				return widget{Name: c.Name}, nil
			},
			Text: func(*output.Writer, widget) {},
		})
	}

	clitest.InProject(t, "shop")

	if _, _, err := clitest.Execute(t, command(), false, "data"); err != nil || owner != "shop" {
		t.Errorf("deployment = %q, %v, want the project's", owner, err)
	}

	if _, _, err := clitest.Execute(t, command(), false, "data", "--deployment", "api"); err != nil || owner != "api" {
		t.Errorf("deployment = %q, %v, want the flag's", owner, err)
	}

	t.Chdir(t.TempDir())

	_, _, err := clitest.Execute(t, command(), false, "data")
	clitest.ExitError(t, err, clierrors.ExitUsage)
}
