// Package config makes the commands of `musher config`, which read and write the
// settings on this machine.
package config

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
)

// New makes `musher config`.
func New(factory kit.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage Musher configuration",
		Long: `View and modify Musher CLI configuration.

Configuration is stored in ~/.config/musher/config.yaml (or the
directory specified by MUSHER_CONFIG_HOME). Values can also be set
via MUSHER_* environment variables.`,
		Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(
		newConfigListCmd(factory),
		newConfigGetCmd(factory),
		newConfigSetCmd(factory),
		newConfigProfileCmd(factory),
	)

	return cmd
}
