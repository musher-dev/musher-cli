package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
)

// configValue is one configuration key and what it is set to.
type configValue struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func newConfigGetCmd() *cobra.Command {
	return newGetCmd(&getSpec[configValue]{
		Use:     "get <key>",
		Short:   "Get a configuration value",
		Example: `  musher config get api.url`,
		Local:   true,
		Fetch: func(ctx context.Context, c *call) (configValue, error) {
			value := config.FromContext(ctx).Get(c.Name)
			if value == nil {
				return configValue{}, &clierrors.CLIError{
					Message: fmt.Sprintf("configuration key %q is not set", c.Name),
					Hint:    "Run 'musher config list' to see available keys",
					Code:    clierrors.ExitConfig,
				}
			}

			return configValue{Key: c.Name, Value: value}, nil
		},
		Text: func(out *output.Writer, setting configValue) { out.Print("%v\n", setting.Value) },
	})
}
