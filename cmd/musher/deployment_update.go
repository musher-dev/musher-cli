package main

import (
	"context"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/safeio"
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
	params     []string
	paramFiles []string
	clear      []string
	revision   int
	refresh    []string
	idleStop   string

	// What check read from them.
	given  map[string]string
	files  map[string]string
	scopes []string
	idle   *client.IdleStopInput
}

func newDeploymentUpdateCmd() *cobra.Command {
	flags := &updateFlags{}

	return newActionCmd(&actionSpec[*platform.DeploymentChange]{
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
app they touch. To deploy a changed project, use 'musher deploy'.` + waitsHelp,
		Example: `  musher deployment update api --param logLevel=debug
  musher deployment update api --param-file apiToken=./token.txt
  musher deployment update api --refresh images
  musher deployment update api --idle-stop 30m`,
		Operations: also(followsRelease,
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
	set.StringArrayVar(&f.params, "param", nil, "A value to set, as NAME=VALUE; repeat for more")
	set.StringArrayVar(&f.paramFiles, "param-file", nil, "A value to read from a file, as NAME=PATH; repeat for more")
	set.StringArrayVar(&f.clear, "clear", nil, "A value to return to its default, by name; repeat for more")
	set.IntVar(&f.revision, "revision", 0, "Blueprint revision to move to")
	set.StringSliceVar(&f.refresh, "refresh", nil, "What to look up again: "+strings.ToLower(strings.Join(refreshScopes, ", ")))
	set.StringVar(&f.idleStop, "idle-stop", "", "Stop after this long with no request, such as 30m, or on or off")
}

// check reads the flags, and refuses to change more than one thing at a time:
// each is a request of its own, and half a change is worse than none.
func (f *updateFlags) check() error {
	values := len(f.params)+len(f.paramFiles)+len(f.clear) > 0
	version := f.revision != 0 || len(f.refresh) > 0

	switch asked := []bool{values, version, f.idleStop != ""}; {
	case !slices.Contains(asked, true):
		return usageFailure("Nothing to change",
			"Give --param, --param-file, --clear, --revision, --refresh or --idle-stop")
	case slices.Index(asked, true) != lastTrue(asked):
		return usageFailure("Values, the version and idle stop cannot change in one command",
			"Run 'musher deployment update' once for each")
	case f.revision < 0:
		return usageFailure("--revision must be 1 or more", "Give the number of a revision of the blueprint")
	}

	var err error

	if f.given, err = parseParams(f.params); err != nil {
		return err
	}

	if f.files, err = parseParamFiles(f.paramFiles); err != nil {
		return err
	}

	for name := range f.files {
		if _, twice := f.given[name]; twice || slices.Contains(f.clear, name) {
			return usageFailure(name+" is given twice", "Give each value once")
		}
	}

	for name := range f.given {
		if slices.Contains(f.clear, name) {
			return usageFailure(name+" is both set and cleared", "Give each value once")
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

// parseParamFiles reads --param-file NAME=PATH.
func parseParamFiles(pairs []string) (map[string]string, error) {
	files := make(map[string]string, len(pairs))
	stdin := 0

	for _, pair := range pairs {
		name, path, found := strings.Cut(pair, "=")
		if name = strings.TrimSpace(name); !found || name == "" || path == "" {
			return nil, usageFailure("Invalid --param-file value "+strconv.Quote(pair), "Use --param-file NAME=PATH")
		}

		if path == "-" {
			stdin++
		}

		files[name] = path
	}

	if stdin > 1 {
		return nil, usageFailure("Only one value can come from standard input", "Read the others from a file")
	}

	return files, nil
}

func parseRefresh(words []string) ([]string, error) {
	scopes := make([]string, 0, len(words))

	for _, word := range words {
		scope := strings.ToUpper(strings.TrimSpace(word))
		if !slices.Contains(refreshScopes, scope) {
			return nil, usageFailure("--refresh does not take "+word,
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
		return nil, usageFailure("--idle-stop does not take "+text, "Use whole minutes from 1m to 24h, such as 30m, or on or off")
	}

	return &client.IdleStopInput{Enabled: true, WindowMinutes: int(window.Minutes())}, nil
}

func (f *updateFlags) run(ctx context.Context, c *call) (*platform.DeploymentChange, error) {
	if f.idle != nil {
		return c.SetIdleStop(ctx, c.Target, *f.idle) //nolint:wrapcheck // the use case says what failed
	}

	input := &platform.UpdateDeploymentInput{
		ChangeInput: changeInput(c, ""), Revision: f.revision, Refresh: f.scopes, Clear: f.clear,
	}

	if len(f.given)+len(f.files) > 0 {
		values, err := f.values(ctx, c)
		if err != nil {
			return nil, err
		}

		input.Set = values
	}

	return c.UpdateDeployment(ctx, c.Target, input, narrate(c, "Updating")) //nolint:wrapcheck // the use case says what failed
}

// values reads the values to set, each as the type the app takes. A secret on the
// command line would stay in the shell's history, so it is refused.
func (f *updateFlags) values(ctx context.Context, c *call) (map[string]any, error) {
	form, err := c.DeployForm(ctx, c.Target)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	fields := make(map[string]*client.DeployField, len(form.Fields))
	for index := range form.Fields {
		fields[form.Fields[index].Name] = &form.Fields[index]
	}

	texts := maps.Clone(f.given)

	for name := range f.given {
		if field := fields[name]; field != nil && field.Sensitive {
			return nil, usageFailure(name+" is a secret, and --param would leave it in your shell's history",
				"Give it with --param-file "+name+"=PATH, or with - as the path to read standard input")
		}
	}

	for name, path := range f.files {
		if texts[name], err = readValue(path); err != nil {
			return nil, err
		}
	}

	values := make(map[string]any, len(texts))

	for name, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, usageFailure("The value of "+name+" is empty", "Return it to its default with --clear "+name)
		}

		if values[name], err = parameterValue(fields[name], name, text); err != nil {
			return nil, err
		}
	}

	return values, nil
}

// readValue reads a value from a file, or from standard input for -, without the
// line end that an editor or echo adds.
func readValue(path string) (string, error) {
	var (
		data []byte
		err  error
	)

	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = safeio.ReadFile(path)
	}

	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitUsage, "Could not read the value from "+path, err)
	}

	return strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r"), nil
}
