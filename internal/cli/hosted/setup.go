package hosted

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// NewSetupCmd makes `musher agent setup`. A self-hosted agent has it too: it then only says
// what is left.
func NewSetupCmd(factory kit.Factory) *cobra.Command {
	var (
		keys keyFlags
		plan *platform.AgentSetupPlan
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.AgentSetup]{
		Use:   "setup <agent>",
		Short: "Do what is left before an agent can do its job",
		Long: `See what an agent's spec needs of a person, and which of it is done. Then do the
part that can be done here: give an agent that Musher runs its keys.

In a terminal it asks for each key that the agent needs and lacks, or whose key does
not work, and an empty answer leaves it as it is. --key takes one from your
environment, and --key-file reads one from a file. A key that the agent holds already
gets the new value. An agent that runs restarts once for each key, so this asks first.
Without a terminal it needs --yes to give a key.

Musher can't give a key to an agent that you run yourself. Give it the key where it
runs. The list then follows what the agent says with 'musher agent access-report'.

Any other step is done on the agent's page in the Console.`,
		Example: `  musher agent setup larry
  musher agent setup larry --key GH_TOKEN --yes
  musher agent setup larry --json | jq '.requiredCount - .requiredDoneCount'`,
		Operations: kit.Also(finds,
			"get_agent_setup", "list_agent_service_tokens", "add_agent_service_token", "replace_agent_service_token"),
		Flags: keys.register,
		Check: keys.check,
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			made, err := c.PlanAgentSetup(ctx, c.Name)
			if err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			ask := kit.AskerFor(c.Out)
			if !made.TakesKeys() {
				ask = nil
			}

			if err := keys.give(made, lackedOf(made.Asks), ask); err != nil {
				return kit.Confirmation{}, err
			}

			plan = made

			return kit.Confirmation{Question: describeGiving(made)}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.AgentSetup, error) {
			return c.GiveAgentKeys(ctx, plan)
		},
		Text: func(out *output.Writer, setup *client.AgentSetup) { saySetup(out, plan, setup) },
	})
}

// lackedOf are the keys among them that the agent's job needs and that it does not have.
func lackedOf(asks []platform.KeyAsk) []platform.KeyAsk {
	return slices.DeleteFunc(neededOf(asks), func(ask platform.KeyAsk) bool { return !ask.IsLeft })
}

// describeGiving asks about the keys that an agent is to be given. With none there is nothing
// to ask.
func describeGiving(plan *platform.AgentSetupPlan) string {
	given := plan.Given()
	if len(given) == 0 {
		return ""
	}

	question := fmt.Sprintf("Give %s %s?", wording.OneLine(plan.Name), strings.Join(given, ", "))

	switch {
	case !plan.Restarts():
		return question
	case len(given) == 1:
		return question + " It runs, so it restarts, and a reply in progress stops."
	default:
		return question + fmt.Sprintf(" It runs, so it restarts %d times, and a reply in progress stops.", len(given))
	}
}

// saySetup says every step and how it stands, and what a person does next.
func saySetup(out *output.Writer, plan *platform.AgentSetupPlan, setup *client.AgentSetup) {
	name := wording.OneLine(plan.Name)

	if given := plan.Given(); len(given) > 0 {
		out.Success("%s has %s now", name, strings.Join(given, ", "))
	}

	if len(setup.Steps) == 0 {
		out.Info("%s", nothingAsked(name, setup))

		return
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "STEP\tREQUIRED\tSTATE")

	for index := range setup.Steps {
		step := &setup.Steps[index]
		what, standing := kit.SetupStep(step)
		fmt.Fprintf(writer, "%s\t%s\t%s\n", what, wording.YesOrNo(step.IsRequired), standing)
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	if setup.RequiredDoneCount >= setup.RequiredCount {
		out.Success("Nothing that %s needs is left", name)

		return
	}

	out.Info("%d of %d required steps are done", setup.RequiredDoneCount, setup.RequiredCount)

	for _, line := range whatNext(plan, setup) {
		out.Info("%s", line)
	}
}

func nothingAsked(name string, setup *client.AgentSetup) string {
	if setup.Revision == nil {
		return name + " has no spec, so nothing says what it needs"
	}

	return name + "'s spec needs nothing from you"
}

// whatNext says where a person does what is left: one line for each kind of step.
func whatNext(plan *platform.AgentSetupPlan, setup *client.AgentSetup) []string {
	var keys, unknown, request bool

	for index := range setup.Steps {
		step := &setup.Steps[index]
		if !step.IsRequired || step.Status == client.SetupDone {
			continue
		}

		switch {
		case step.Kind == client.SetupActsAsRequest:
			request = true
		case step.Status == client.SetupNotKnown:
			unknown = true
		default:
			keys = true
		}
	}

	var lines []string

	if keys && plan.IsHosted {
		lines = append(lines, "Run this again to give a key, or name one with --key")
	}

	if keys && !plan.IsHosted {
		lines = append(lines, "Give it the keys where it runs")
	}

	if unknown && !plan.IsHosted {
		lines = append(lines, "It says what it has with 'musher agent access-report update', run as the agent")
	}

	if request {
		lines = append(lines, "Answer its request on its page in the Console")
	}

	return lines
}
