// Package auth makes the commands that sign in and out.
package auth

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
)

// New makes `musher auth`.
func New(factory kit.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage authentication for the Musher platform",
		Long: `Manage authentication credentials for the Musher platform.

Log in, log out, and check your current authentication status.`,
		Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(
		newAuthLoginCmd(),
		newAuthLogoutCmd(),
		newAuthStatusCmd(factory),
	)

	return cmd
}
