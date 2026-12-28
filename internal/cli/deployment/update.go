package deployment

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// refreshScopes are what --refresh takes: the API's words in lower case.
var refreshScopes = []string{
	client.RefreshVariables, client.RefreshImages, client.RefreshCompute, client.RefreshConnections, client.RefreshSources,
}

// idleStopOff turns idle stop off, and idleStopOn turns it on as it was set.
const (
	idleStopOff = "off"
	idleStopOn  = "on"
)

// updateFlags holds the parsed command line for `musher deployment update`.
type updateFlags struct {
	kit.ParamFlags

	cleared  []string
	revision int
	refresh  []string
	idleStop string

	// What check read from them.
	scopes []string
	idle   *client.IdleStopInput
}

func newDeploymentUpdateCmd(factory kit.Factory) *cobra.Command {
	flags := &updateFlags{}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "update [name]",
		Short: "Change a deployment's values, version or idle stop",
		Long: `Change one of three things about a deployment. Whatever you leave out stays.

Its values: --param sets one, --param-file reads one from a file, or from standard
input for the path -, and --clear returns one to its default. A secret only comes
from a file. This needs your own sign-in and not an API key.

Its version: --revision moves it to another revision of its blueprint, and
--refresh looks up again what the release has pinned: variables, images, compute,
connections or sources.

Its idle stop: --idle-stop 30m suspends it after 30 minutes with no request, and
the next request starts it. It takes on and off too.

Changed values and versions make a release, which restarts only the parts of the
app they touch. To deploy a changed project, use 'musher deploy'.` + kit.WaitsHelp,
		Example: `  musher deployment update api --param logLevel=debug
  musher deployment update api --param-file apiToken=./token.txt
  musher deployment update api --refresh images
  musher deployment update api --idle-stop 30m`,
		Operations: kit.Also(followsRelease,
			"get_blueprint_version_deploy_form", "edit_deployment_parameters", "update_deployment", "set_deployment_idle_stop"),
		OnDeployment: true,
		Rolls:        true,
		Flags:        flags.register,
		Check:        flags.check,
		Run:          flags.run,
		Text: func(out *output.Writer, change *platform.DeploymentChange) {
			changed("Updated")(out, change)

			if change.IdleStop != nil {
				out.Muted("  Idle stop: %s", idleStopText(change.IdleStop))
			}
		},
	})
}

func (f *updateFlags) register(set *pflag.FlagSet) {
	f.Register(set)
	set.StringArrayVar(&f.cleared, "clear", nil, "A value to return to its default, by name; repeat for more")
	set.IntVar(&f.revision, "revision", 0, "Blueprint revision to move to")
	set.StringSliceVar(&f.refresh, "refresh", nil, "What to look up again: "+strings.ToLower(strings.Join(refreshScopes, ", ")))
	set.StringVar(&f.idleStop, "idle-stop", "", "Stop after this long with no request, such as 30m, or on or off")
	meta.FlagsNeedOffering(set, meta.OfferingIdle, "idle-stop")
}

// check reads the flags, and refuses to change more than one thing at a time:
// each is a request of its own, and half a change is worse than none.
func (f *updateFlags) check() error {
	values := len(f.Params)+len(f.ParamFiles)+len(f.cleared) > 0
	version := f.revision != 0 || len(f.refresh) > 0

	switch asked := []bool{values, version, f.idleStop != ""}; {
	case !slices.Contains(asked, true):
		return clierrors.UsageFailure("Nothing to change",
			"Give --param, --param-file, --clear, --revision, --refresh or --idle-stop")
	case slices.Index(asked, true) != lastTrue(asked):
		return clierrors.UsageFailure("Values, the version and idle stop cannot change in one command",
			"Run 'musher deployment update' once for each")
	case f.revision < 0:
		return clierrors.UsageFailure("--revision must be 1 or more", "Give the number of a revision of the blueprint")
	}

	err := f.Check()
	if err != nil {
		return err
	}

	for name := range f.Files {
		if slices.Contains(f.cleared, name) {
			return clierrors.UsageFailure(name+" is both set and cleared", "Give each value once")
		}
	}

	for name := range f.Given {
		if slices.Contains(f.cleared, name) {
			return clierrors.UsageFailure(name+" is both set and cleared", "Give each value once")
		}
	}

	if f.scopes, err = parseRefresh(f.refresh); err != nil {
		return err
	}

	f.idle, err = parseIdleStop(f.idleStop)

	return err
}

func lastTrue(values []bool) int {
	for index, value := range slices.Backward(values) {
		if value {
			return index
		}
	}

	return -1
}

func parseRefresh(words []string) ([]string, error) {
	scopes := make([]string, 0, len(words))

	for _, word := range words {
		scope := strings.ToUpper(strings.TrimSpace(word))
		if !slices.Contains(refreshScopes, scope) {
			return nil, clierrors.UsageFailure("--refresh does not take "+word,
				"Use "+strings.ToLower(strings.Join(refreshScopes, ", ")))
		}

		scopes = append(scopes, scope)
	}

	return scopes, nil
}

func parseIdleStop(text string) (*client.IdleStopInput, error) {
	switch text = strings.ToLower(strings.TrimSpace(text)); text {
	case "":
		return nil, nil //nolint:nilnil // the flag was not given
	case idleStopOff:
		return &client.IdleStopInput{}, nil
	case idleStopOn:
		return &client.IdleStopInput{Enabled: true}, nil
	}

	window, err := time.ParseDuration(text)
	if err != nil || window < time.Minute || window > 24*time.Hour || window%time.Minute != 0 {
		return nil, clierrors.UsageFailure("--idle-stop does not take "+text, "Use whole minutes from 1m to 24h, such as 30m, or on or off")
	}

	return &client.IdleStopInput{Enabled: true, WindowMinutes: int(window.Minutes())}, nil
}

func (f *updateFlags) run(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
	if f.idle != nil {
		return c.SetIdleStop(ctx, c.Target, *f.idle) //nolint:wrapcheck // the use case says what failed
	}

	input := &platform.UpdateDeploymentInput{
		ChangeInput: changeInput(c, ""), Revision: f.revision, Refresh: f.scopes, Clear: f.cleared,
	}

	if len(f.Given)+len(f.Files) > 0 {
		values, err := f.values(ctx, c)
		if err != nil {
			return nil, err
		}

		input.Set = values
	}

	return c.UpdateDeployment(ctx, c.Target, input, narrate(c, "Updating")) //nolint:wrapcheck // the use case says what failed
}

// values reads the values to set, each as the type the app takes.
func (f *updateFlags) values(ctx context.Context, c *kit.Call) (map[string]any, error) {
	form, err := c.DeployForm(ctx, c.Target)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	texts, err := f.Texts(form)
	if err != nil {
		return nil, err
	}

	values := make(map[string]any, len(texts))

	for name, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, clierrors.UsageFailure("The value of "+name+" is empty", "Return it to its default with --clear "+name)
		}

		if values[name], err = platform.ParameterValue(platform.FormField(form, name), name, text); err != nil {
			return nil, err //nolint:wrapcheck // the use case says what failed
		}
	}

	return values, nil
}
