package config

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

func newConfigProfileCmd(factory kit.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Manage configuration profiles",
		Long: `Manage named configuration profiles for multi-environment switching.

Profiles allow separate configurations for staging, production, and other
environments. The default profile uses ~/.config/musher/config.yaml.
Named profiles use ~/.config/musher/profiles/<name>/config.yaml.

Select a profile with --profile <name> or MUSHER_PROFILE=<name>.`,
		Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(
		newConfigProfileListCmd(factory),
		newConfigProfileGetCmd(factory),
		newConfigProfileCreateCmd(factory),
		newConfigProfileDeleteCmd(factory),
	)

	return cmd
}

// profileState is one configuration profile.
type profileState struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	// Config is its file. A list and the active profile leave it out.
	Config string `json:"config,omitempty"`
}

func newConfigProfileListCmd(factory kit.Factory) *cobra.Command {
	return kit.NewListCmd(factory, &kit.ListSpec[profileState]{
		Use:     "list",
		Short:   "List available profiles",
		Example: `  musher config profile list`,
		Local:   true,
		Things:  "profiles",
		Empty:   "No profiles yet. Create one with 'musher config profile create'.",
		Columns: []kit.Column[profileState]{
			{Title: "NAME", Value: func(p *profileState) string { return p.Name }},
			{Title: "ACTIVE", Value: func(p *profileState) string {
				if p.Active {
					return wording.YesText
				}

				return ""
			}},
		},
		Fetch: func(ctx context.Context, _ *kit.Call, _ platform.PageInput) (*client.Page[profileState], error) {
			names, err := config.ListProfiles()
			if err != nil {
				return nil, clierrors.ConfigFailed("list profiles", err)
			}

			active := config.FromContext(ctx).ActiveProfileName()
			list := &client.Page[profileState]{Data: make([]profileState, 0, len(names))}

			for _, name := range names {
				list.Data = append(list.Data, profileState{Name: name, Active: name == active})
			}

			return list, nil
		},
	})
}

func newConfigProfileGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[profileState]{
		Use:     "get",
		Short:   "Show the active profile",
		Example: `  musher config profile get`,
		Local:   true,
		Fetch: func(ctx context.Context, _ *kit.Call) (profileState, error) {
			return profileState{Name: config.FromContext(ctx).ActiveProfileName(), Active: true}, nil
		},
		Text: func(out *output.Writer, profile profileState) { out.Print("%s\n", profile.Name) },
	})
}

func newConfigProfileCreateCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[profileState]{
		Use:     "create <name>",
		Short:   "Create a new profile",
		Example: `  musher config profile create staging`,
		Local:   true,
		Run:     createProfile,
		Text: func(out *output.Writer, profile profileState) {
			out.Success("Created profile: %s", profile.Name)

			if profile.Config != "" {
				out.Muted("  Config: %s", profile.Config)
			}

			out.Info("Activate with: musher --profile %s <command>", profile.Name)
			out.Info("  Or set: export MUSHER_PROFILE=%s", profile.Name)
		},
	})
}

func createProfile(_ context.Context, c *kit.Call) (profileState, error) {
	created := profileState{Name: c.Name}

	if c.Name == config.DefaultProfile {
		return created, clierrors.UsageFailure("Cannot create a profile named 'default'", "Give the profile another name")
	}

	if err := config.LoadWithProfile(c.Name).Set("api.url", config.DefaultAPIURL); err != nil {
		return created, clierrors.ConfigFailed("create profile", err)
	}

	if dir, err := config.ProfileConfigDir(c.Name); err == nil {
		created.Config = filepath.Join(dir, "config.yaml")
	}

	return created, nil
}

func newConfigProfileDeleteCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[profileState]{
		Use:     "delete <name>",
		Short:   "Delete a profile",
		Example: `  musher config profile delete staging`,
		Local:   true,
		Confirm: func(_ context.Context, c *kit.Call) (kit.Confirmation, error) {
			return kit.Confirmation{Question: "Delete the profile " + c.Name + " and its settings?"}, nil
		},
		Run: func(_ context.Context, c *kit.Call) (profileState, error) {
			names, err := config.ListProfiles()
			if err != nil {
				return profileState{}, clierrors.ConfigFailed("list profiles", err)
			}

			if !slices.Contains(names, c.Name) {
				return profileState{}, clierrors.New(clierrors.ExitNotFound, "No profile named "+c.Name).
					WithHint("See what exists with 'musher config profile list'")
			}

			if err := config.DeleteProfile(c.Name); err != nil {
				return profileState{}, clierrors.ConfigFailed("delete profile", err)
			}

			return profileState{Name: c.Name}, nil
		},
		Text: func(out *output.Writer, profile profileState) { out.Success("Deleted profile: %s", profile.Name) },
	})
}
