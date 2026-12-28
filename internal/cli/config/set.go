package config

import (
	"context"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
)

func newConfigSetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[configValue]{
		Use:     "set <key> <value>",
		Short:   "Set a configuration value",
		Example: `  musher config set context.organization acme`,
		Local:   true,
		Run:     setConfig,
		Text: func(out *output.Writer, setting configValue) {
			out.Success("Set %s = %v", setting.Key, setting.Value)
		},
	})
}

func setConfig(ctx context.Context, c *kit.Call) (configValue, error) {
	setting := configValue{Key: c.Args[0], Value: c.Args[1]}

	// A retired key is not a typo, and writing it would give the user a
	// config entry this version silently ignores. Refuse it and say why.
	if reason, retired := config.RetiredKeyReason(setting.Key); retired {
		return setting, &clierrors.CLIError{
			Message: "Configuration key " + strconv.Quote(setting.Key) + " is no longer used",
			Hint:    reason + ". Remove it from your config; setting it would have no effect.",
			Code:    clierrors.ExitConfig,
		}
	}

	if !config.IsKnownKey(setting.Key) {
		c.Out.Warning("Unknown configuration key %q — this may be a typo", setting.Key)
		c.Out.Info("Run 'musher config list' to see known keys")
	}

	if err := config.FromContext(ctx).Set(setting.Key, setting.Value); err != nil {
		return setting, clierrors.ConfigFailed("save configuration", err)
	}

	return setting, nil
}
