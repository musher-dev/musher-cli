package hosted

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

func newHostCmd(factory kit.Factory) *cobra.Command {
	var (
		template, model, spendCap string
		limit                     int64
		keys                      keyFlags
		plan                      *platform.AgentHostPlan
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "host <agent>",
		Short: "Have Musher run an agent you run yourself",
		Long: `Have Musher run an agent that you run yourself, and wait until it is up. This costs
money. It stays the same agent, with its name, its history and its desk. Its
sponsor or an admin may do it.

Files and memory on the agent's own computer stay there. The copy you run goes on
working until you stop it, so stop it once this one is up.

The agent starts with the keys that you give it. --key takes one from your
environment, and --key-file reads one from a file. In a terminal it asks for each
key that the agent's spec needs and that you did not give, and an empty answer
leaves it out. You can give a key later, with 'musher agent setup'.

It shows what it will do and what that costs, and asks before it starts anything.
Without a terminal it needs --yes. --spend-cap is for what the agent's model calls
may cost in a month, in dollars of Musher credit. Compute and storage are billed
beside that.` + kit.WaitsHelp,
		Example: `  musher agent host larry --template openclaw --spend-cap 20
  musher agent host larry --template openclaw --spend-cap 20 --key GH_TOKEN --yes
  musher agent host larry --template openclaw --spend-cap 20 --key-file GH_TOKEN=./token`,
		Operations: kit.Also(finds,
			"get_agent", "get_agent_setup", "list_published_agent_templates", "list_hosted_agent_models", "list_hosted_agent_templates",
			"run_agent_on_musher", "get_hosted_agent"),
		Rolls: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&template, "template", "", "What to run it on, such as openclaw (required)")
			set.StringVar(&model, "model", "", "Model it calls (default: the one Musher recommends)")
			set.StringVar(&spendCap, "spend-cap", "", "Most its model calls may cost in a month, in dollars (required)")
			keys.register(set)
		},
		Check: func() (err error) {
			if spendCap == "" {
				return clierrors.UsageFailure("How much may its model calls cost in a month?", "Say it in dollars, such as --spend-cap 20")
			}

			if limit, err = parseCap(spendCap); err != nil {
				return err
			}

			return keys.check()
		},
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			made, err := c.PlanAgentHosting(ctx, c.Name, strings.TrimSpace(template), strings.TrimSpace(model), limit)
			if err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			ask := kit.AskerFor(c.Out)
			if !made.Template.TakesServiceTokens {
				ask = nil
			}

			if err := keys.give(made, neededOf(made.Asks), ask); err != nil {
				return kit.Confirmation{}, err
			}

			plan = made

			if made.LosesSpec() {
				c.Out.Warning("%s can't start from a spec, so %s would start without its instructions", made.Template.Name, made.Name)
			}

			return kit.Confirmation{Question: describeHosting(made)}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			return c.HostAgent(ctx, plan, c.Wait, narrator{c.Out})
		},
		Text: func(out *output.Writer, agent *client.HostedAgent) { nowHosted(out, agent, plan.Missing()) },
	})
}

// nowHosted says what became of the agent, and what is left for the person to do.
func nowHosted(out *output.Writer, agent *client.HostedAgent, missing []string) {
	started("Musher runs")(out, agent)
	out.Info("Stop the copy you run yourself, or both work as %s", agent.DisplayName)

	if len(missing) > 0 {
		out.Info("It needs %s. Give it with 'musher agent setup %s'", strings.Join(missing, ", "), agent.ID)
	}
}

// describeHosting asks about an agent that Musher is to run, with all that it will cost.
func describeHosting(plan *platform.AgentHostPlan) string {
	starts := "It starts with no key."
	if given := plan.Given(); len(given) > 0 {
		starts = "It starts with " + wording.Counted(len(given), "key", "keys") + ": " + strings.Join(given, ", ") + "."
	}

	if missing := plan.Missing(); len(missing) > 0 {
		starts += " Its spec needs " + strings.Join(missing, ", ") + " too."
	}

	return fmt.Sprintf("Have Musher run %s in %s, on %s %s with the model %s? %s "+
		"The spend cap for its model calls is %s a month. %s",
		plan.Name, plan.Organization, plan.Template.Harness.Name, plan.Template.Harness.Version, plan.Model.DisplayName,
		starts, kit.Dollars(plan.SpendCapMicros), computeCost(&plan.HostedAgentPlan))
}

// keyFlags are the keys an agent starts with: --key from the environment, and --key-file
// from a file. The value of a key is never on the command line, where it would stay in the
// shell's history.
type keyFlags struct {
	fromEnvironment []string
	fromFile        []string

	// files are the paths by the name of the key, which check reads.
	files map[string]string
}

func (f *keyFlags) register(set *pflag.FlagSet) {
	set.StringArrayVar(&f.fromEnvironment, "key", nil, "Name of a key to give it from your environment; repeat for more")
	set.StringArrayVar(&f.fromFile, "key-file", nil, "A key to read from a file, as NAME=PATH; repeat for more")
}

func (f *keyFlags) check() error {
	f.files = make(map[string]string, len(f.fromFile))
	stdin := 0

	for _, pair := range f.fromFile {
		name, path, found := strings.Cut(pair, "=")
		if !found || name == "" || path == "" {
			return clierrors.UsageFailure("Invalid --key-file value: it is not NAME=PATH", "Use --key-file NAME=PATH")
		}

		if path == "-" {
			stdin++
		}

		if _, twice := f.files[name]; twice || slices.Contains(f.fromEnvironment, name) {
			return clierrors.UsageFailure(name+" is given twice", "Give each key once")
		}

		f.files[name] = path
	}

	if stdin > 1 {
		return clierrors.UsageFailure("Only one key can come from standard input", "Read the others from a file")
	}

	for _, name := range f.fromEnvironment {
		// The error repeats nothing after the =, which is likely the key itself.
		if before, _, found := strings.Cut(name, "="); found {
			return clierrors.UsageFailure("--key takes the name of a key and not its value, which would stay in your shell's history",
				"Set "+before+" in your environment and use --key "+before+", or use --key-file "+before+"=PATH")
		}

		if env.Get(name) == "" {
			return clierrors.UsageFailure(name+" is not set in your environment", "Set it, or read it from a file with --key-file "+name+"=PATH")
		}
	}

	return nil
}

// keyTaker is an agent that is about to get keys.
type keyTaker interface {
	// CheckKey refuses a key that it can't be given.
	CheckKey(name string) error
	Give(name, value string)
}

// neededOf are the keys among them that the agent's job needs.
func neededOf(asks []platform.KeyAsk) []platform.KeyAsk {
	return slices.DeleteFunc(slices.Clone(asks), func(ask platform.KeyAsk) bool { return !ask.IsRequired })
}

// give has the agent get each key, and asks for the wanted ones that were not given when there
// is somebody to ask.
func (f *keyFlags) give(taker keyTaker, wanted []platform.KeyAsk, ask platform.ParameterAsker) error {
	given := slices.Concat(f.fromEnvironment, slices.Sorted(maps.Keys(f.files)))

	for _, name := range given {
		if err := taker.CheckKey(name); err != nil {
			return err //nolint:wrapcheck // it says what to give
		}
	}

	for _, name := range f.fromEnvironment {
		taker.Give(name, env.Get(name))
	}

	for _, name := range given[len(f.fromEnvironment):] {
		value, err := kit.ReadValue(f.files[name])
		if err != nil {
			return err
		}

		taker.Give(name, value)
	}

	if ask == nil {
		return nil
	}

	for index := range wanted {
		key := &wanted[index]
		if slices.Contains(given, key.Name) {
			continue
		}

		value, err := ask(&client.DeployField{
			Name: key.Name, Label: "Key " + wording.Printable(key.Name) + ", or nothing to give it later",
			Description: wording.OneLine(key.Purpose), Sensitive: true,
		})
		if err != nil {
			return err
		}

		taker.Give(key.Name, value)
	}

	return nil
}
