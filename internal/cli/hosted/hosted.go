// Package hosted makes the commands of `musher agent` that only an agent Musher runs has.
//
// They are not in the slim edition. What runs beside such an agent is in cli/hostedagent,
// which never reaches the public API.
package hosted

import (
	"context"
	"fmt"
	"math"
	"strconv"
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

// The least and the most that a spend cap may be, in dollars.
const (
	leastCap = 1
	mostCap  = 1000
)

// finds are the calls that find an agent by what people call it.
var finds = []string{"list_organizations", "list_organization_agents", "list_hosted_agents"}

// Commands are the ones that go below `musher agent`, beside those that every agent has.
func Commands(factory kit.Factory) []*cobra.Command {
	return []*cobra.Command{
		newCreateCmd(factory), newHostCmd(factory), newUpdateCmd(factory),
		newStopCmd(factory), newResumeCmd(factory), newRestartCmd(factory), newDeleteCmd(factory),
	}
}

func newCreateCmd(factory kit.Factory) *cobra.Command {
	var (
		template, model, spendCap string
		limit                     int64
		plan                      *platform.HostedAgentPlan
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "create <name>",
		Short: "Create an agent that Musher runs",
		Long: `Create an agent that Musher runs, and wait until it is up. This costs money. To
run one on your own machine instead, use 'musher agent run'.

It shows the template, the model, the spend cap and the price of its compute, and
asks before it creates anything. Without a terminal it needs --yes.

--spend-cap is for what its model calls may cost in a month, in dollars of Musher
credit. Compute and storage are billed beside that. Without --template or with an
unknown one, it lists what there is.` + kit.WaitsHelp,
		Example: `  musher agent create atlas --template openclaw --spend-cap 20
  musher agent create atlas --template hermes-agent --model anthropic/claude-haiku-5-5 --spend-cap 20 --yes`,
		Operations: []string{
			"list_organizations", "list_published_agent_templates", "list_hosted_agent_models", "list_hosted_agent_templates",
			"commission_agent", "get_hosted_agent",
		},
		Rolls: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&template, "template", "", "What to make it from, such as openclaw (required)")
			set.StringVar(&model, "model", "", "Model it calls (default: the one Musher recommends)")
			set.StringVar(&spendCap, "spend-cap", "", "Most its model calls may cost in a month, in dollars (required)")
		},
		Check: func() (err error) {
			if spendCap == "" {
				return clierrors.UsageFailure("How much may its model calls cost in a month?", "Say it in dollars, such as --spend-cap 20")
			}

			limit, err = parseCap(spendCap)

			return err
		},
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			made, err := c.PlanHostedAgent(ctx, c.Name, strings.TrimSpace(template), strings.TrimSpace(model), limit)
			if err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			plan = made

			return kit.Confirmation{Question: describePlan(made)}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			return c.CreateHostedAgent(ctx, plan, c.Wait, narrator{c.Out})
		},
		Text: started("Created"),
	})
}

// describePlan asks about an agent to make, with all that it will cost.
func describePlan(plan *platform.HostedAgentPlan) string {
	return fmt.Sprintf("Create the agent %s in %s? Musher runs it on %s %s with the model %s. "+
		"The spend cap for its model calls is %s a month. %s",
		plan.Name, plan.Organization, plan.Template.Harness.Name, plan.Template.Harness.Version, plan.Model.DisplayName,
		kit.Dollars(plan.SpendCapMicros), computeCost(plan))
}

// computeCost is what an agent's compute costs beside its model calls, as far as it is known.
func computeCost(plan *platform.HostedAgentPlan) string {
	if plan.HourlyRate == "" {
		return "Its compute and storage are billed beside that."
	}

	return "While it runs, its compute costs about " + hourly(plan.HourlyRate, plan.Currency) +
		" an hour beside that. Its storage is billed too."
}

func newUpdateCmd(factory kit.Factory) *cobra.Command {
	var (
		name, model, spendCap string
		limit                 int64
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "update <agent>",
		Short: "Change the name, model or spend cap of an agent Musher runs",
		Long: `Change the name, the model or the spend cap of an agent that Musher runs, one at
a time.

A new model replaces what runs, so chats may drop for a moment. An agent that
stopped at its spend cap starts again once the cap is above what it spent this
month.`,
		Example: `  musher agent update atlas --spend-cap 50
  musher agent update atlas --model anthropic/claude-haiku-5-5
  musher agent update atlas --name "Atlas of support"`,
		Operations: kit.Also(finds, "list_hosted_agent_models", "change_agent_model"),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&name, "name", "", "New name")
			set.StringVar(&model, "model", "", "Model it calls from now on")
			set.StringVar(&spendCap, "spend-cap", "", "Most its model calls may cost in a month, in dollars")
		},
		Check: func() (err error) {
			name, model = strings.TrimSpace(name), strings.TrimSpace(model)
			given := 0

			for _, value := range []string{name, model, spendCap} {
				if value != "" {
					given++
				}
			}

			if given != 1 {
				return clierrors.UsageFailure("Give one of --name, --model and --spend-cap", "Musher changes one of them at a time")
			}

			if spendCap != "" {
				limit, err = parseCap(spendCap)
			}

			return err
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			return c.UpdateHostedAgent(ctx, c.Name, client.UpdateHostedAgentInput{Name: name, Model: model, SpendCapMicros: limit})
		},
		Text: func(out *output.Writer, agent *client.HostedAgent) {
			out.Success("Updated %s: %s, spend cap %s a month", agent.DisplayName, agent.Model.DisplayName, kit.Dollars(agent.SpendCapMicros))
		},
	})
}

func newStopCmd(factory kit.Factory) *cobra.Command {
	var agent *client.HostedAgent

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "stop <agent>",
		Short: "Stop an agent Musher runs, and keep its files",
		Long: `Stop an agent that Musher runs. Nobody can reach it until you resume it, and a new
month does not start it.

Its compute is no longer billed. Its files are kept, and their storage is still
billed.`,
		Example:    `  musher agent stop atlas`,
		Operations: kit.Also(finds, "stop_agent"),
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			found, err := c.FindHostedAgent(ctx, c.Name)
			if err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			agent = found

			return kit.Confirmation{
				Question: "Stop the agent " + found.DisplayName + "? Its chats end, and nobody can reach it until you resume it. Its files are kept.",
			}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			return c.ActOnHostedAgent(ctx, agent, client.HostedAgentStop)
		},
		Text: func(out *output.Writer, agent *client.HostedAgent) {
			out.Success("Stopped %s", agent.DisplayName)
			out.Info("Start it again with 'musher agent resume %s'", agent.ID)
		},
	})
}

func newResumeCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "resume <agent>",
		Short: "Start an agent again that was stopped",
		Long: `Start an agent again that Musher runs and that was stopped, with the files it had.
Its compute is billed again.

One that stopped at its spend cap needs a higher cap first, or the next month.` + kit.WaitsHelp,
		Example:    `  musher agent resume atlas`,
		Operations: kit.Also(finds, "resume_agent", "get_hosted_agent"),
		Rolls:      true,
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			agent, err := c.FindHostedAgent(ctx, c.Name)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			return c.ResumeHostedAgent(ctx, agent, c.Wait, narrator{c.Out})
		},
		Text: started("Resumed"),
	})
}

func newRestartCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "restart <agent>",
		Short: "Restart an agent Musher runs",
		Long: `Restart an agent that Musher runs, with the same version and files. Chats may drop
for a moment. It returns once Musher has taken the request, and does not wait for
the restart.`,
		Example:    `  musher agent restart atlas`,
		Operations: kit.Also(finds, "restart_agent"),
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			agent, err := c.FindHostedAgent(ctx, c.Name)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			return c.ActOnHostedAgent(ctx, agent, client.HostedAgentRestart)
		},
		Text: func(out *output.Writer, agent *client.HostedAgent) {
			out.Success("%s restarts now", agent.DisplayName)
			out.Info("See how it is with 'musher agent get %s'", agent.ID)
		},
	})
}

func newDeleteCmd(factory kit.Factory) *cobra.Command {
	var agent *client.HostedAgent

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.HostedAgent]{
		Use:   "delete <agent>",
		Short: "Delete an agent Musher runs, its files and its history",
		Long: `Delete an agent that Musher runs, for good. Its files and its history are deleted
with it, its keys stop working, and nothing brings them back. Apps it deployed
stay.

It asks you to type the agent's name. Without a terminal it needs --yes. To stop
paying for compute and keep the files, use 'musher agent stop'.`,
		Example: `  musher agent delete atlas
  musher agent delete atlas --yes`,
		Operations: kit.Also(finds, "retire_agent"),
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			found, err := c.FindHostedAgent(ctx, c.Name)
			if err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			agent = found

			return kit.Confirmation{
				Question: "Delete the agent " + found.DisplayName + "? Its files and history are deleted too, and cannot be brought back.",
				TypeName: found.DisplayName,
			}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.HostedAgent, error) {
			return c.DeleteHostedAgent(ctx, agent)
		},
		Text: func(out *output.Writer, agent *client.HostedAgent) {
			out.Success("Deleted %s", agent.DisplayName)
		},
	})
}

// narrator tells a person, on stderr, how an agent that starts gets on.
type narrator struct{ out *output.Writer }

// Starting implements platform.HostedAgentEvents.
func (n narrator) Starting(agent *client.HostedAgent) {
	n.out.Info("Starting %s", agent.DisplayName)
	n.out.Muted("  Ctrl-C stops the wait, not the agent")
}

// Waits implements platform.HostedAgentEvents.
func (n narrator) Waits(at time.Time, message string) {
	n.out.Muted("%s %s", at.UTC().Format(wording.StampLayout), message)
}

// started renders an agent that was started. done is what happened, such as Created.
func started(done string) func(*output.Writer, *client.HostedAgent) {
	return func(out *output.Writer, agent *client.HostedAgent) {
		if agent.Phase != client.HostedRunning {
			out.Success("%s %s. It is %s", done, agent.DisplayName, kit.HostedState(agent))
		} else {
			out.Success("%s %s. It is up", done, agent.DisplayName)
		}

		out.Info("See how it is with 'musher agent get %s'", agent.ID)
	}
}

// parseCap reads a spend cap in dollars, as millionths of one.
func parseCap(text string) (int64, error) {
	amount, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(text), "$"), 64)
	if err != nil || !(amount >= leastCap && amount <= mostCap) {
		return 0, clierrors.UsageFailure("--spend-cap is not an amount from 1 to 1000 dollars: "+text, "Give a number, such as --spend-cap 20")
	}

	return int64(math.Round(amount * kit.Micros)), nil
}

func hourly(rate, currency string) string {
	short := strings.TrimRight(rate, "0")
	if strings.HasSuffix(short, ".") {
		short += "00"
	}

	if currency == "usd" {
		return "$" + short
	}

	return short + " " + strings.ToUpper(currency)
}
