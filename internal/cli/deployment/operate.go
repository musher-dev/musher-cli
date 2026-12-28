package deployment

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The operations that following a change of a deployment calls.
var (
	followsRollout = append([]string{"list_deployment_replicas"}, kit.FindsDeployment...)
	followsRelease = append([]string{"list_deployment_activity"}, followsRollout...)
)

func addReasonFlag(set *pflag.FlagSet, reason *string) {
	set.StringVar(reason, "reason", "", "Why, for the deployment's timeline")
}

func addNodeFlag(set *pflag.FlagSet, nodes *[]string) {
	set.StringArrayVar(nodes, "node", nil, "Only this part of the app; repeat for more (default: all of it)")
}

// rolloutNarrator tells a person, on stderr, how a change goes. doing is what
// happens to the deployment, such as Restarting.
type rolloutNarrator struct {
	phaseNarrator

	doing string
}

func narrate(c *kit.Call, doing string) rolloutNarrator {
	return rolloutNarrator{phaseNarrator: phaseNarrator{c.Out}, doing: doing}
}

// Accepted implements platform.RolloutEvents.
func (n rolloutNarrator) Accepted(target *platform.DeploymentTarget, nodes []string) {
	which := ""
	if len(nodes) > 0 {
		which = ", only " + strings.Join(nodes, ", ")
	}

	n.out.Info("%s %s (%s)%s", n.doing, target.Name(), target.Where(), which)
	n.out.Muted("  Ctrl-C stops the wait, not the change")
}

// NodeChanged implements platform.RolloutEvents.
func (n rolloutNarrator) NodeChanged(at time.Time, node, message string) {
	if node != "" {
		message = node + ": " + message
	}

	n.out.Muted("%s %s", at.UTC().Format(wording.StampLayout), message)
}

// changed renders what a command did. done is what happened, such as Restarted.
func changed(done string) func(*output.Writer, *platform.DeploymentChange) {
	return func(out *output.Writer, change *platform.DeploymentChange) {
		where := "organization " + change.Organization
		if change.Environment != "" {
			where += ", environment " + change.Environment
		}

		if change.Unchanged {
			out.Info("Nothing to change in %s (%s)", change.Name, where)

			return
		}

		if change.Outcome == platform.OutcomePending.String() {
			out.Success("Accepted, and not finished yet: %s (%s)", change.Name, where)
			out.Info("Follow it with 'musher status %s --watch'", change.Name)

			return
		}

		out.Success("%s %s (%s)", done, change.Name, where)
		explain(out, change)
	}
}

// explain says what a new release restarted, or why it restarted nothing.
func explain(out *output.Writer, change *platform.DeploymentChange) {
	if change.Release == nil {
		return
	}

	text := "It is release " + strconv.Itoa(*change.Release)

	switch {
	case change.Phase == platform.PhaseSuspended:
		text += ", and runs once you resume it with 'musher deployment resume " + change.Name + "'"
	case change.Phase == platform.PhaseFailed:
		text += ", and runs once you retry it with 'musher deployment retry " + change.Name + "'"
	case change.Nodes == nil:
		text += ". All of it restarted"
	case len(change.Nodes) == 0:
		text += ". Nothing had to restart"
	default:
		text += ". Restarted: " + strings.Join(change.Nodes, ", ")
	}

	out.Muted("  %s", text)
}

// changeInput is what every change takes from the command line.
func changeInput(c *kit.Call, reason string) platform.ChangeInput {
	return platform.ChangeInput{WaitOptions: c.Wait, Reason: strings.TrimSpace(reason)}
}

func newDeploymentRestartCmd(factory kit.Factory) *cobra.Command {
	return newRollCmd(factory, client.ActionRestart, "Restarting", "Restarted", &kit.CommandSpec{
		Use:   "restart [name]",
		Short: "Restart a deployment as it runs now",
		Long: `Replace a deployment's running replicas with new ones of the same release.

It makes no release and looks nothing up again. For changed variables or a newer
image, use 'musher deployment update --refresh'. A job in the app runs again, and
the command does not wait for the job.` + kit.WaitsHelp,
		Example: `  musher deployment restart api
  musher deployment restart api --node web --reason "Clear the cache"`,
		Operations: kit.Also(followsRollout, "restart_deployment"),
	})
}

func newDeploymentRedeployCmd(factory kit.Factory) *cobra.Command {
	return newRollCmd(factory, client.ActionRedeploy, "Redeploying", "Redeployed", &kit.CommandSpec{
		Use:   "redeploy [name]",
		Short: "Roll the current version out again, as a new release",
		Long: `Roll out what a deployment runs once more, as a new release.

The images and values stay the ones recorded, so nothing you changed since is
picked up: use 'musher deploy' or 'musher deployment update' for that.` + kit.WaitsHelp,
		Example:    `  musher deployment redeploy api`,
		Operations: kit.Also(followsRollout, "redeploy_deployment"),
	})
}

// newRollCmd builds restart or redeploy.
func newRollCmd(factory kit.Factory, action, doing, done string, spec *kit.CommandSpec) *cobra.Command {
	var (
		nodes  []string
		reason string
	)

	spec.OnDeployment, spec.Rolls = true, true
	spec.Flags = func(set *pflag.FlagSet) {
		addNodeFlag(set, &nodes)
		addReasonFlag(set, &reason)
	}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		CommandSpec: *spec,
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.RollDeployment(ctx, c.Target, action, nodes, changeInput(c, reason), narrate(c, doing))
		},
		Text: changed(done),
	})
}

func newDeploymentRetryCmd(factory kit.Factory) *cobra.Command {
	reason := ""

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "retry [name]",
		Short: "Try a deployment that failed to start again",
		Long: `Start a deployment that failed again, with the same version and values.

Musher refuses it for one that did not fail.` + kit.WaitsHelp,
		Example:      `  musher deployment retry api`,
		Operations:   kit.Also(followsRollout, "retry_deployment"),
		OnDeployment: true,
		Rolls:        true,
		Flags:        func(set *pflag.FlagSet) { addReasonFlag(set, &reason) },
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.StartDeployment(ctx, c.Target, client.ActionRetry, changeInput(c, reason), narrate(c, "Starting"))
		},
		Text: changed("Started"),
	})
}

func newDeploymentResumeCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:          "resume [name]",
		Short:        "Start a suspended deployment again",
		Long:         `Start a suspended deployment again, with the data it had. Compute is billed again.` + kit.WaitsHelp,
		Example:      `  musher deployment resume api`,
		Operations:   kit.Also(followsRollout, "resume_deployment"),
		OnDeployment: true,
		Rolls:        true,
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.StartDeployment(ctx, c.Target, client.ActionResume, changeInput(c, ""), narrate(c, "Resuming"))
		},
		Text: changed("Resumed"),
	})
}

func newDeploymentSuspendCmd(factory kit.Factory) *cobra.Command {
	reason := ""

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "suspend [name]",
		Short: "Stop a deployment and keep its data",
		Long: `Stop a deployment. Nothing answers at its address until you resume it.

Compute is no longer billed. Volumes and their data are kept, and their storage is
still billed.`,
		Example: `  musher deployment suspend api
  musher deployment suspend api --yes --reason "Not needed over the holidays"`,
		Operations:   kit.Also(kit.FindsDeployment, "suspend_deployment"),
		OnDeployment: true,
		Flags:        func(set *pflag.FlagSet) { addReasonFlag(set, &reason) },
		Confirm: func(_ context.Context, c *kit.Call) (kit.Confirmation, error) {
			return kit.Confirmation{
				Question: "Suspend " + c.Target.Name() + " (" + c.Target.Where() + ")? It stops answering until you resume it. " +
					"Its volumes and data are kept.",
			}, c.Target.CheckAllowed(client.ActionSuspend, "See its state with 'musher status "+c.Target.Name()+"'")
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.SuspendDeployment(ctx, c.Target, reason)
		},
		Text: func(out *output.Writer, change *platform.DeploymentChange) {
			changed("Suspended")(out, change)
			out.Info("Start it again with 'musher deployment resume %s'", change.Name)
		},
	})
}

func newDeploymentCancelCmd(factory kit.Factory) *cobra.Command {
	reason := ""

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "cancel [name]",
		Short: "Give up a deployment that has not gone live",
		Long: `Stop a deployment that has not gone live yet, or that failed to, and delete it.

What was made for it is destroyed, its volumes and any data in them included. It
does not undo an update of a deployment that runs: 'musher deployment rollback'
does.`,
		Example:      `  musher deployment cancel api`,
		Operations:   kit.Also(kit.FindsDeployment, "cancel_deployment"),
		OnDeployment: true,
		Flags:        func(set *pflag.FlagSet) { addReasonFlag(set, &reason) },
		Confirm: func(_ context.Context, c *kit.Call) (kit.Confirmation, error) {
			return destroys("Cancel and delete", c.Target), c.Target.CheckAllowed(client.ActionCancel,
				"For one that runs, use 'musher deployment suspend' or 'musher deployment delete'")
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.CancelDeployment(ctx, c.Target, reason)
		},
		Text: changed("Canceled and deleted"),
	})
}

func newDeploymentDeleteCmd(factory kit.Factory) *cobra.Command {
	var (
		reason string
		force  bool
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "delete [name]",
		Short: "Delete a deployment, its volumes and their data",
		Long: `Delete a deployment for good. Its volumes and the data in them are deleted with it,
and nothing brings them back.

It asks you to type the deployment's name. Without a terminal it needs --yes, and
the name on the command line. To stop paying for compute and keep the data, use
'musher deployment suspend'.`,
		Example: `  musher deployment delete api
  musher deployment delete api --yes`,
		Operations:   kit.Also(kit.FindsDeployment, "delete_deployment"),
		OnDeployment: true,
		Flags: func(set *pflag.FlagSet) {
			addReasonFlag(set, &reason)
			set.BoolVar(&force, "force", false, "Delete it even while another deployment imports from it")
		},
		Confirm: func(_ context.Context, c *kit.Call) (kit.Confirmation, error) {
			return destroys("Delete", c.Target), nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			return c.DeleteDeployment(ctx, c.Target, reason, force)
		},
		Text: changed("Deleted"),
	})
}

// destroys asks for the name of a deployment whose data goes with it.
func destroys(verb string, target *platform.DeploymentTarget) kit.Confirmation {
	return kit.Confirmation{
		Question: verb + " " + target.Name() + " (" + target.Where() + ")? " +
			"Its volumes and all data in them are deleted too, and cannot be brought back.",
		TypeName: target.Name(),
	}
}

func newDeploymentRollbackCmd(factory kit.Factory) *cobra.Command {
	var release, reason string

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
		Use:   "rollback [name]",
		Short: "Go back to an earlier release",
		Long: `Put an earlier release in force again, as a new release.

It goes to the newest release that ran something else and was not rolled back
itself, and says which. Choose one with --release: 'musher deployment release list'
shows them. Data in volumes stays as it is.` + kit.WaitsHelp,
		Example: `  musher deployment rollback api
  musher deployment rollback api --release 12 --reason "Errors after the update"`,
		Operations:   kit.Also(followsRelease, "list_deployment_releases", "rollback_deployment"),
		OnDeployment: true,
		Rolls:        true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&release, "release", "", "Release to go back to, by number or ID (default: the previous one)")
			addReasonFlag(set, &reason)
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
			chosen, err := c.FindRollbackRelease(ctx, c.Target, strings.TrimSpace(release))
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			c.Out.Info("Going back to release %d: %s", chosen.Generation, releaseText(chosen))

			return c.RollbackDeployment(ctx, c.Target, chosen, changeInput(c, reason), narrate(c, "Rolling back"))
		},
		Text: changed("Rolled back"),
	})
}

// releaseText says what a release is, for a person who chooses one.
func releaseText(release *client.Release) string {
	text := "applied " + wording.RelativeAge(release.AppliedAt.Time, time.Now()) + " ago"
	if release.BlueprintVersion != nil {
		text = "blueprint revision " + strconv.Itoa(*release.BlueprintVersion) + ", " + text
	}

	if release.Reason != "" {
		text += ", " + strconv.Quote(release.Reason)
	}

	return text
}
