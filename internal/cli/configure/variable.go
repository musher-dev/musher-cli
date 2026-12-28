package configure

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// variablePath is what the platform takes as the path of a variable.
var variablePath = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*(\.[a-z][a-zA-Z0-9]*){0,7}$`)

// secretText stands where a value is secret, and noValueText where there is none.
const (
	secretText  = "(secret)"
	noValueText = "(only in single environments)"
)

// everyEnvironment is what --available-in takes for all environments.
const everyEnvironment = "all"

// The operations that finding a variable and telling who reads it call.
var (
	findsVariable = []string{"list_organizations", "list_environments", "get_variable", "list_variables"}
	readsVariable = kit.Also(findsVariable, "list_deployments", "get_deployment_resolution")
)

// NewVariable makes `musher variable`.
func NewVariable(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("variable", "Manage the values that deployments share",
		`List, get, create, update and delete variables.

A variable holds a value once for the whole organization, such as a region or an
API key, and an app reads it by its path. An environment can have a value of its
own. A deployment takes the values when it is made or refreshed, so a change
reaches it with 'musher deployment update <name> --refresh variables'.`,
		newVariableListCmd(factory), newVariableGetCmd(factory), newVariableCreateCmd(factory), newVariableUpdateCmd(factory), newVariableDeleteCmd(factory))
}

func newVariableListCmd(factory kit.Factory) *cobra.Command {
	search := ""

	return kit.NewListCmd(factory, &kit.ListSpec[*platform.VariableInfo]{
		Use:   "list",
		Short: "List variables, without the value of a secret",
		Example: `  musher variable list
  musher variable list --search db`,
		Operations: []string{"list_organizations", "list_variables", "list_environments"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&search, "search", "", "Only the variables whose path contains this")
		},
		Things: "variables",
		Empty:  "No variables. Create one with 'musher variable create <path>'.",
		Columns: []kit.Column[*platform.VariableInfo]{
			{Title: "PATH", Value: func(v **platform.VariableInfo) string { return (*v).Path }},
			{Title: "VALUE", Value: func(v **platform.VariableInfo) string { return cellOf(valueOf(*v)) }},
			{Title: "OWN VALUE IN", Value: func(v **platform.VariableInfo) string { return strings.Join(ownValueIn(*v), ", ") }},
			{Title: "AVAILABLE IN", Value: func(v **platform.VariableInfo) string { return availableIn(*v) }},
			{Title: "AGE", Value: func(v **platform.VariableInfo) string { return wording.RelativeAge((*v).UpdatedAt, time.Now()) }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[*platform.VariableInfo], error) {
			return c.ListVariables(ctx, platform.ListVariablesInput{PageInput: page, Search: search})
		},
	})
}

// cellWidth is how much of a value a table shows.
const cellWidth = 40

// cellOf fits a value into one cell of a table.
func cellOf(text string) string {
	line := []rune(wording.FirstLine(text))
	if len(line) > cellWidth {
		return string(line[:cellWidth]) + "..."
	}

	if string(line) != strings.TrimSpace(text) {
		return string(line) + "..."
	}

	return string(line)
}

func valueOf(variable *platform.VariableInfo) string {
	switch {
	case !variable.HasValue:
		return noValueText
	case variable.IsSecret:
		return secretText
	default:
		return kit.ShowValue(variable.Value)
	}
}

func ownValueIn(variable *platform.VariableInfo) []string {
	names := make([]string, 0, len(variable.EnvironmentValues))
	for index := range variable.EnvironmentValues {
		names = append(names, variable.EnvironmentValues[index].Environment)
	}

	return names
}

func availableIn(variable *platform.VariableInfo) string {
	if variable.Environments == nil {
		return "all environments"
	}

	return strings.Join(variable.Environments, ", ")
}

func newVariableGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.VariableInfo]{
		Use:   "get <path>",
		Short: "Get a variable and its values",
		Long: `Get a variable: its value, and the ones that single environments read instead. The
value of a secret is never shown, not even to you.`,
		Example: `  musher variable get cloud.region
  musher variable get cloud.region --json | jq -r .value`,
		Operations: findsVariable,
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.VariableInfo, error) {
			return c.GetVariable(ctx, c.Name)
		},
		Text: func(out *output.Writer, variable *platform.VariableInfo) {
			fields := [][2]string{
				{"Path", variable.Path},
				{"ID", variable.ID},
				{"Description", variable.Description},
				{"Secret", wording.YesOrNo(variable.IsSecret)},
				{"Available in", availableIn(variable)},
				{"Value", valueOf(variable)},
			}

			for index := range variable.EnvironmentValues {
				own := &variable.EnvironmentValues[index]

				value := secretText
				if !variable.IsSecret {
					value = kit.ShowValue(own.Value)
				}

				fields = append(fields, [2]string{"Value in " + own.Environment, value})
			}

			kit.WriteFields(out, append(fields, [2]string{"Updated", wording.FormatTimestamp(variable.UpdatedAt)}))
		},
	})
}

const variableValueHelp = `

Give the value with --value or --value-file, or be asked for it. A secret never
comes from --value, which your shell would remember.

`

func newVariableCreateCmd(factory kit.Factory) *cobra.Command {
	var (
		value kit.ValueFlags
		input platform.CreateVariableInput
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VariableChange]{
		Use:   "create <path>",
		Short: "Create a variable",
		Long: `Create a variable at a path such as cloud.region, for apps to read. With --secret
its value is never shown again, which cannot be undone.

With --environment only that environment reads the value. Add one for another with
'musher variable update'.` + variableValueHelp + `The value is text unless --type json says that it is a number, true, false, a list
or an object.`,
		Example: `  musher variable create cloud.region --value eu-central
  musher variable create smtp.password --secret
  musher variable create smtp.password --secret --value-file - < password.txt
  musher variable create db.port --value 5432 --type json --environment staging`,
		Operations: []string{"list_organizations", "list_environments", "create_variable"},
		Flags: func(set *pflag.FlagSet) {
			value.Register(set)
			set.StringVar(&input.Environment, "environment", "", "Only this environment reads the value (default: all of them)")
			set.BoolVar(&input.Secret, "secret", false, "Never show the value again")
			set.StringVar(&input.Description, "description", "", "What it is for")
			set.StringSliceVar(&input.AvailableIn, "available-in", nil, "Environments that may read it (default: all of them)")
		},
		Check: func() error {
			if slices.Contains(input.AvailableIn, everyEnvironment) {
				input.AvailableIn = nil
			}

			return value.Check()
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.VariableChange, error) {
			if !variablePath.MatchString(c.Name) {
				return nil, clierrors.UsageFailure(c.Name+" cannot be the path of a variable",
					"Use words of letters and digits with dots between them, each starting with a lower-case letter, such as cloud.region")
			}

			var err error

			input.Path = c.Name
			if input.Value, err = value.Read(kit.NewValuePrompter(c.Out), c.Name, input.Secret, ""); err != nil {
				return nil, err
			}

			if !input.Secret && value.Kind == "" && kit.LooksLikeJSON(input.Value) {
				c.Out.Info("%s is stored as text. For an app that needs a number or true or false, use --type json", kit.ShowValue(input.Value))
			}

			return c.CreateVariable(ctx, &input)
		},
		Text: func(out *output.Writer, change *platform.VariableChange) {
			out.Success("Created the variable %s", change.Path)
		},
	})
}

// variableUpdateFlags holds the parsed command line for `musher variable update`.
type variableUpdateFlags struct {
	kit.ValueFlags

	environment string
	cleared     bool
	secret      bool
	description string
	availableIn []string
}

func newVariableUpdateCmd(factory kit.Factory) *cobra.Command {
	flags := &variableUpdateFlags{}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VariableChange]{
		Use:   "update <path>",
		Short: "Change a variable, and see what needs a refresh",
		Long: `Change the value of a variable, or what else there is to it. Whatever you leave out
stays. With no flags you are asked for a new value.

With --environment the value is only for that environment, and --clear takes that
value away again, so that the environment reads the variable's own.

Deployments keep the value they were made with. The command names the ones to
refresh, and how.` + variableValueHelp + `The value keeps its type, and a secret is text, unless --type json says that it is a
number, true, false, a list or an object.`,
		Example: `  musher variable update cloud.region --value us-east
  musher variable update cloud.region --value us-east --environment staging
  musher variable update cloud.region --clear --environment staging
  musher variable update smtp.password`,
		Operations: kit.Also(readsVariable, "update_variable", "replace_variable_override", "delete_variable_override"),
		Flags:      flags.register,
		Check:      flags.check,
		Run:        flags.run,
		Text:       renderVariableChange,
	})
}

func (f *variableUpdateFlags) register(set *pflag.FlagSet) {
	f.Register(set)
	set.StringVar(&f.environment, "environment", "", "Change only the value that this environment reads")
	set.BoolVar(&f.cleared, "clear", false, "Take the value away")
	set.BoolVar(&f.secret, "secret", false, "Never show the value again; cannot be undone")
	set.StringVar(&f.description, "description", "", "What it is for")
	set.StringSliceVar(&f.availableIn, "available-in", nil, "Environments that may read it, or "+everyEnvironment)
}

// settings reports whether something other than a value is to change.
func (f *variableUpdateFlags) settings() bool {
	return f.secret || f.Set.Changed("description") || len(f.availableIn) > 0
}

func (f *variableUpdateFlags) check() error {
	switch {
	case f.cleared && f.Given():
		return clierrors.UsageFailure("The value cannot be both given and cleared", "Give a value or --clear")
	case f.environment != "" && f.settings():
		return clierrors.UsageFailure("--environment changes only a value, and the other changes are for all environments",
			"Run 'musher variable update' once for each")
	default:
		return f.Check()
	}
}

func (f *variableUpdateFlags) run(ctx context.Context, c *kit.Call) (*platform.VariableChange, error) {
	variable, err := c.GetVariable(ctx, c.Name)
	if err != nil {
		return nil, err //nolint:wrapcheck // the use case says what failed
	}

	input := &platform.UpdateVariableInput{Clear: f.cleared, Secret: f.secret}

	if f.environment != "" {
		if input.Environment, err = c.ActiveEnvironment(ctx, f.environment); err != nil {
			return nil, err //nolint:wrapcheck // the use case says what failed
		}
	}

	if f.Set.Changed("description") {
		input.Description = &f.description
	}

	if len(f.availableIn) > 0 {
		input.AvailableIn = &f.availableIn
		if slices.Contains(f.availableIn, everyEnvironment) {
			input.AvailableIn = &[]string{}
		}
	}

	if f.Given() || (!f.cleared && !f.settings()) {
		input.Value, err = f.Read(kit.NewValuePrompter(c.Out), variable.Path, variable.IsSecret || f.secret,
			variable.ReplacedValue(input.Environment))
		if err != nil {
			return nil, err
		}
	}

	return c.UpdateVariable(ctx, variable, input) //nolint:wrapcheck // the use case says what failed
}

func renderVariableChange(out *output.Writer, change *platform.VariableChange) {
	out.Success("Changed the variable %s", change.Path)

	if change.NeedsRefresh == nil {
		out.Warning("Could not tell which deployments read it. Each one keeps the value it has until you refresh it:")
		out.Info("  musher deployment update <name> --refresh variables")

		return
	}

	if len(change.NeedsRefresh) > 0 {
		out.Info("These deployments still run with the old value. Refresh them, which restarts what reads it:")
	}

	for _, name := range change.NeedsRefresh {
		out.Info("  musher deployment update %s --refresh variables", name)
	}

	if len(change.WithoutValue) > 0 {
		out.Warning("There is no value for %s any more. What runs keeps the one it has, and its next refresh fails",
			strings.Join(change.WithoutValue, ", "))
	}

	if len(change.NeedsRefresh)+len(change.WithoutValue) == 0 {
		out.Muted("  No deployment runs with an older value")
	}
}

func newVariableDeleteCmd(factory kit.Factory) *cobra.Command {
	var found *platform.VariableDeletion

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VariableDeletion]{
		Use:   "delete <path>",
		Short: "Delete a variable and all its values",
		Long: `Delete a variable, with the values that single environments have.

A deployment that reads it goes on with the value it has, and its next refresh
fails. The question names those deployments.`,
		Example:    `  musher variable delete cloud.region`,
		Operations: kit.Also(readsVariable, "delete_variable"),
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			var err error
			if found, err = c.VariableToDelete(ctx, c.Name); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return kit.Confirmation{Question: deletionQuestion(found)}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.VariableDeletion, error) {
			return c.DeleteVariable(ctx, found)
		},
		Text: func(out *output.Writer, deletion *platform.VariableDeletion) {
			out.Success("Deleted the variable %s", deletion.Path)
		},
	})
}

func deletionQuestion(deletion *platform.VariableDeletion) string {
	question := "Delete the variable " + deletion.Path
	if len(deletion.Environments) > 0 {
		question += " and its values for " + strings.Join(deletion.Environments, ", ")
	}

	question += "? "

	switch {
	case deletion.ReadBy == nil:
		return question + "Musher could not tell which deployments read it. Their next refresh would fail."
	case len(deletion.ReadBy) == 0:
		return question + "No deployment reads it."
	default:
		return question + "Read by " + strings.Join(deletion.ReadBy, ", ") +
			": they keep the value they have, and their next refresh fails."
	}
}
