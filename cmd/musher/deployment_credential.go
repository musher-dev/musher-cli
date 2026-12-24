package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newDeploymentCredentialCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "credential",
		Short: "Manage the passwords Musher made for a deployment",
		Long: `List, reveal and rotate a deployment's generated credentials, such as the first
password of an app from the catalog. Musher makes them when an app is deployed.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newCredentialListCmd(), newCredentialRevealCmd(), newCredentialRotateCmd())

	return cmd
}

func newCredentialListCmd() *cobra.Command {
	return newListCmd(&listSpec[client.GeneratedCredential]{
		Use:          "list",
		Short:        "List a deployment's generated credentials, without their values",
		Example:      `  musher deployment credential list --deployment n8n`,
		Operations:   also(findsDeployment, "list_deployment_credentials"),
		OfDeployment: true,
		OnDeployment: true,
		Whole:        true,
		Things:       "credentials",
		Empty:        "Musher made no credentials for this deployment.",
		Columns: []column[client.GeneratedCredential]{
			{Title: "NAME", Value: func(c *client.GeneratedCredential) string { return c.ParameterKey }},
			{Title: "LABEL", Value: func(c *client.GeneratedCredential) string { return c.Label }},
			{Title: "CAN BE REVEALED", Value: func(c *client.GeneratedCredential) string { return yesOrNo(c.IsDisclosable) }},
			{Title: "ROTATIONS", Value: func(c *client.GeneratedCredential) string { return strconv.Itoa(c.Rotation) }},
		},
		Fetch: func(ctx context.Context, c *call, _ platform.PageInput) (*client.Page[client.GeneratedCredential], error) {
			return c.ListCredentials(ctx, c.Target)
		},
	})
}

// yesText is what a table says of a thing that is so.
const yesText = "yes"

func yesOrNo(value bool) string {
	if value {
		return yesText
	}

	return "no"
}

func newCredentialRevealCmd() *cobra.Command {
	return newGetCmd(&getSpec[*client.RevealedCredential]{
		Use:   "reveal <credential>",
		Short: "Print the value of a generated credential",
		Long: `Print the value of a generated credential on stdout, and nothing else there.

Musher records who revealed it. This needs your own sign-in and not an API key.
Some credentials are only for the app itself and cannot be revealed.`,
		Example: `  musher deployment credential reveal adminPassword --deployment n8n
  musher deployment credential reveal adminPassword --deployment n8n | pbcopy`,
		Operations:   also(findsDeployment, "reveal_deployment_credential"),
		OfDeployment: true,
		OnDeployment: true,
		Fetch: func(ctx context.Context, c *call) (*client.RevealedCredential, error) {
			return c.RevealCredential(ctx, c.Target, c.Name)
		},
		Text: func(out *output.Writer, credential *client.RevealedCredential) {
			fmt.Fprintln(out.Out, credential.Value)
		},
	})
}

func newCredentialRotateCmd() *cobra.Command {
	var credential *client.GeneratedCredential

	return newActionCmd(&actionSpec[*platform.DeploymentChange]{
		Use:   "rotate <credential>",
		Short: "Replace a generated credential with a new one",
		Long: `Replace a generated credential, and restart the parts of the app that read it.

The old value stops working once they have restarted. An app that stored the
password itself, as many do on their first start, can go on expecting the old one.` + waitsHelp,
		Example:      `  musher deployment credential rotate adminPassword --deployment n8n`,
		Operations:   also(followsRelease, "list_deployment_credentials", "rotate_deployment_credential"),
		OfDeployment: true,
		OnDeployment: true,
		Rolls:        true,
		Confirm: func(ctx context.Context, c *call) (confirmation, error) {
			// The API says only that a parameter is not generated. This says which are,
			// before anybody confirms.
			found, err := c.GetCredential(ctx, c.Target, c.Name)
			credential = found

			return confirmation{
				Question: "Replace the credential " + c.Name + " of " + c.Target.Name() + " (" + c.Target.Where() + ")? " +
					"The parts of the app that read it restart, and the old value is lost.",
			}, err //nolint:wrapcheck // the use case says what failed
		},
		Run: func(ctx context.Context, c *call) (*platform.DeploymentChange, error) {
			change, err := c.RotateCredential(ctx, c.Target, c.Name, c.Wait, narrate(c, "Rotating "+c.Name+" of"))
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			if credential != nil && credential.IsDisclosable {
				c.Out.Info("See the new value with 'musher deployment credential reveal %s --deployment %s'", c.Name, change.Name)
			}

			return change, nil
		},
		Text: changed("Rotated a credential of"),
	})
}
