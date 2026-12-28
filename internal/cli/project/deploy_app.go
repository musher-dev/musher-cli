package project

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// notForAnApp are the flags that say what a listing or a blueprint says itself.
var notForAnApp = []string{
	"repository", "kind", "size", "port", "env", "env-file", "force", "no-build", "platform", "tag",
}

// publishedApp is what --listing or --blueprint names: something to deploy as it is.
type publishedApp struct {
	*workflow.AppInput

	// slug is its name in the catalog or the library.
	slug string
	form *client.DeployForm
	// about says what will run and what it costs, one line each.
	about []string
}

// checkSource refuses flags that do not go together, before anything is asked of the
// API.
func (f *deployFlags) checkSource(cmd *cobra.Command) error {
	if f.revision != 0 && f.blueprint == "" {
		return clierrors.UsageFailure("--revision is a version of a blueprint, and there is no --blueprint", "Add --blueprint NAME")
	}

	if f.revision < 0 {
		return clierrors.UsageFailure("--revision must be 1 or more", "Give the number of a published version of the blueprint")
	}

	if (f.listing != "" && f.blueprint != "") || (f.image != "" && f.listing+f.blueprint != "") {
		return clierrors.UsageFailure("--image, --listing and --blueprint each say what to deploy", "Give one of them")
	}

	if f.listing == "" && f.blueprint == "" {
		if len(f.Params)+len(f.ParamFiles) > 0 {
			return clierrors.UsageFailure(
				"--param and --param-file give a value to a listing or a blueprint, and there is no --listing or --blueprint",
				"Give a project's component or an image a variable with --env KEY=VALUE")
		}

		return nil
	}

	for _, name := range notForAnApp {
		if cmd.Flags().Changed(name) {
			return clierrors.UsageFailure("--"+name+" does not apply to a listing or a blueprint, which says what it runs",
				"Give a value the app asks for with --param NAME=VALUE")
		}
	}

	return f.Check()
}

// runDeployApp deploys an app from the catalog or a blueprint of the organization.
func runDeployApp(cmd *cobra.Command, args []string, flags *deployFlags) error {
	ctx := cmd.Context()
	out := output.FromContext(ctx)

	opts, err := deployOptions(cmd, flags, config.FromContext(ctx))
	if err != nil {
		return err
	}

	service, err := kit.SignedIn(ctx)
	if err != nil {
		return err
	}

	input, err := prepareApp(ctx, out, service, args, flags)
	if err != nil {
		return err
	}

	api, err := session.RequireAuthFromContext(ctx)
	if err != nil {
		return err
	}

	return executeDeploy(ctx, out, api, input, opts)
}

// prepareApp reads what is to be deployed, collects the values it needs and asks to go
// on.
func prepareApp(
	ctx context.Context, out *output.Writer, service *platform.Service, args []string, flags *deployFlags,
) (*workflow.DeployInput, error) {
	app, err := findApp(ctx, service, flags)
	if err != nil {
		return nil, err
	}

	given, err := flags.Texts(app.form)
	if err != nil {
		return nil, err
	}

	if app.Parameters, err = platform.Parameters(app.form, given, kit.AskerFor(out)); err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	// The platform refuses a name that does not exist without repeating it.
	if names := platform.UnlistedParameters(app.form, given); len(names) > 0 {
		out.Warning("%s does not ask for %s. Check the spelling if it is refused.", app.Name, strings.Join(names, ", "))
	}

	scope := config.FromContext(ctx).Scope()
	input := &workflow.DeployInput{
		Name: app.slug, Environment: scope.Environment, Organization: scope.Organization, App: app.AppInput,
	}

	applyDeployFlags(input, flags)

	if len(args) == 1 {
		input.Name = args[0]
	}

	return input, confirmApp(out, app, input, flags.yes)
}

func findApp(ctx context.Context, service *platform.Service, flags *deployFlags) (*publishedApp, error) {
	if flags.blueprint != "" {
		return findBlueprintApp(ctx, service, flags)
	}

	listing, err := service.DeployableListing(ctx, flags.listing)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	form, err := service.BlueprintForm(ctx, listing.BlueprintID, listing.BlueprintVersion, listing.DisplayName)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	about := []string{"listing:     " + listing.DisplayName}

	return &publishedApp{
		AppInput: &workflow.AppInput{ListingID: listing.ID, Name: listing.DisplayName},
		slug:     listing.Slug,
		form:     form,
		about:    append(about, costLines(service.ListingCost(ctx, listing))...),
	}, nil
}

func findBlueprintApp(ctx context.Context, service *platform.Service, flags *deployFlags) (*publishedApp, error) {
	version, err := service.DeployableVersion(ctx, flags.blueprint, flags.revision)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	form, err := service.BlueprintForm(ctx, version.ItemID(), version.Revision, version.Slug)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	return &publishedApp{
		AppInput: &workflow.AppInput{BlueprintID: version.ItemID(), Revision: version.Revision, Name: version.Slug},
		slug:     version.Slug,
		form:     form,
		about: []string{
			"blueprint:   " + version.Slug + ", version " + strconv.Itoa(version.Revision),
			"cost:        not known before it runs; Musher estimates only apps from the catalog",
		},
	}, nil
}

// confirmApp says what will run and what it costs, and asks to go on.
func confirmApp(out *output.Writer, app *publishedApp, input *workflow.DeployInput, yes bool) error {
	prompter := prompt.New(out)
	if yes || out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	out.Muted("Deploy %s", input.Name)

	for _, line := range app.about {
		out.Muted("  %s", line)
	}

	out.Muted("  environment: %s", environmentLabel(input.Environment))

	return askToDeploy(prompter)
}

// costLines say what runs and what it costs. A cost that is not known does not stop
// a deploy, but is not left out in silence.
func costLines(cost *client.ListingCost) []string {
	if cost == nil {
		return []string{"cost:        could not be read"}
	}

	return []string{
		"runs:        " + strings.Join(kit.RunningParts(cost), ", "),
		"cost:        " + kit.PriceText(cost),
		"             storage, traffic and model use are billed apart",
	}
}
