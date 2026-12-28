package config

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newConfigListCmd(factory kit.Factory) *cobra.Command {
	return kit.NewListCmd(factory, &kit.ListSpec[configValue]{
		Use:     "list",
		Short:   "List all configuration values",
		Example: `  musher config list`,
		Local:   true,
		Things:  "settings",
		Empty:   "Nothing is configured.",
		Columns: []kit.Column[configValue]{
			{Title: "KEY", Value: func(s *configValue) string { return s.Key }},
			{Title: "VALUE", Value: func(s *configValue) string { return fmt.Sprint(s.Value) }},
		},
		Fetch: func(ctx context.Context, _ *kit.Call, _ platform.PageInput) (*client.Page[configValue], error) {
			settings := flattenMap("", config.FromContext(ctx).All())
			list := &client.Page[configValue]{Data: make([]configValue, 0, len(settings))}

			for _, key := range slices.Sorted(maps.Keys(settings)) {
				list.Data = append(list.Data, configValue{Key: key, Value: settings[key]})
			}

			return list, nil
		},
	})
}

// flattenMap flattens a nested map into dot-separated keys.
func flattenMap(prefix string, src map[string]any) map[string]any {
	result := make(map[string]any)

	for key, val := range src {
		if prefix != "" {
			key = prefix + "." + key
		}

		if nested, ok := val.(map[string]any); ok {
			maps.Copy(result, flattenMap(key, nested))
		} else {
			result[key] = val
		}
	}

	return result
}
