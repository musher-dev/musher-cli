// Package configure makes the commands of what a deployment is given: environments,
// variables, custom domains, endpoints, volumes and registry credentials.
package configure

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// environmentSlug is what the platform takes as the slug of an environment.
var environmentSlug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// findsEnvironment are the operations that finding an environment calls.
var findsEnvironment = []string{"list_organizations", "get_environment", "list_environments"}

// NewEnvironment makes `musher environment`.
func NewEnvironment(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("environment", "Manage the environments apps are deployed into",
		`List, get, create, update and archive environments.

An environment is a place to deploy into, such as staging or production. A
variable can have another value in each. A deployment goes into the default one
unless 'musher deploy --environment' says otherwise.`,
		newEnvironmentListCmd(factory), newEnvironmentGetCmd(factory), newEnvironmentCreateCmd(factory), newEnvironmentUpdateCmd(factory),
		newEnvironmentArchiveCmd(factory))
}

func newEnvironmentListCmd(factory kit.Factory) *cobra.Command {
	archived := false

	return kit.NewListCmd(factory, &kit.ListSpec[client.Environment]{
		Use:        "list",
		Short:      "List environments",
		Example:    `  musher environment list`,
		Operations: []string{"list_organizations", "list_environments"},
		Flags: func(set *pflag.FlagSet) {
			set.BoolVar(&archived, "archived", false, "List the archived ones too")
		},
		Things: "environments",
		Empty:  "No environments. Create one with 'musher environment create <slug>'.",
		Columns: []kit.Column[client.Environment]{
			{Title: "SLUG", Value: func(e *client.Environment) string { return e.Slug }},
			{Title: "NAME", Value: func(e *client.Environment) string { return e.Name }},
			{Title: "DEFAULT", Value: func(e *client.Environment) string { return wording.YesOrNo(e.IsDefault) }},
			{Title: "DEPLOYMENTS", Value: func(e *client.Environment) string { return strconv.Itoa(e.DeploymentCount) }},
			{Title: "STATUS", Value: func(e *client.Environment) string { return e.Status }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.Environment], error) {
			return c.ListEnvironments(ctx, platform.ListEnvironmentsInput{PageInput: page, Archived: archived})
		},
	})
}

func newEnvironmentGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*client.Environment]{
		Use:        "get <environment>",
		Short:      "Get an environment",
		Long:       `Get an environment by its slug, name or ID.`,
		Example:    `  musher environment get staging`,
		Operations: findsEnvironment,
		Fetch: func(ctx context.Context, c *kit.Call) (*client.Environment, error) {
			return c.GetEnvironment(ctx, c.Name)
		},
		Text: func(out *output.Writer, environment *client.Environment) {
			kit.WriteFields(out, [][2]string{
				{"Slug", environment.Slug},
				{"Name", environment.Name},
				{"ID", environment.ID},
				{"Default", wording.YesOrNo(environment.IsDefault)},
				{"Deployments", strconv.Itoa(environment.DeploymentCount)},
				{"Status", environment.Status},
				{"Created", wording.FormatTimestamp(environment.CreatedAt.Time)},
			})
		},
	})
}

func newEnvironmentCreateCmd(factory kit.Factory) *cobra.Command {
	input := client.CreateEnvironmentInput{}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.Environment]{
		Use:   "create <slug>",
		Short: "Create an environment",
		Long: `Create an environment. Commands and configuration refer to it by its slug, which
never changes. Its name is what people read, and can change.`,
		Example: `  musher environment create staging
  musher environment create prod-eu --name "Production, Europe" --default`,
		Operations: []string{"list_organizations", "create_environment"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&input.Name, "name", "", "Name for people to read (default: the slug)")
			set.BoolVar(&input.IsDefault, "default", false, "Deploy into this one when none is chosen")
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.Environment, error) {
			if !environmentSlug.MatchString(c.Name) {
				return nil, clierrors.UsageFailure(c.Name+" cannot be the slug of an environment",
					"Use 2 to 63 lower-case letters, digits and hyphens, starting with a letter. Give any other name with --name")
			}

			input.Slug, input.Name = c.Name, strings.TrimSpace(input.Name)

			return c.CreateEnvironment(ctx, input)
		},
		Text: func(out *output.Writer, environment *client.Environment) {
			out.Success("Created the environment %s", environment.Slug)

			if environment.IsDefault {
				out.Muted("  New deployments go into it unless another is chosen")

				return
			}

			out.Info("Deploy into it with 'musher deploy --environment %s'", environment.Slug)
		},
	})
}

func newEnvironmentUpdateCmd(factory kit.Factory) *cobra.Command {
	var (
		name        string
		makeDefault bool
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.Environment]{
		Use:   "update <environment>",
		Short: "Rename an environment or make it the default",
		Long: `Change the name of an environment, or make it the one that deployments go into when
none is chosen. The slug never changes.`,
		Example: `  musher environment update staging --name "Staging, Europe"
  musher environment update production --default`,
		Operations: kit.Also(findsEnvironment, "rename_environment", "mark_environment_as_default"),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&name, "name", "", "New name")
			set.BoolVar(&makeDefault, "default", false, "Deploy into this one when none is chosen")
		},
		Check: func() error {
			name = strings.TrimSpace(name)

			switch {
			case name == "" && !makeDefault:
				return clierrors.UsageFailure("Nothing to change", "Give --name or --default")
			case name != "" && makeDefault:
				return clierrors.UsageFailure("The name and the default cannot change in one command",
					"Run 'musher environment update' once for each")
			default:
				return nil
			}
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.Environment, error) {
			if makeDefault {
				return c.MakeEnvironmentDefault(ctx, c.Name)
			}

			return c.RenameEnvironment(ctx, c.Name, name)
		},
		Text: func(out *output.Writer, environment *client.Environment) {
			if makeDefault {
				out.Success("%s is now the default environment", environment.Slug)
				out.Muted("  Deployments that exist stay where they are")

				return
			}

			out.Success("The environment %s is now named %s", environment.Slug, environment.Name)
		},
	})
}

func newEnvironmentArchiveCmd(factory kit.Factory) *cobra.Command {
	var (
		reason string
		found  *client.Environment
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.Environment]{
		Use:   "archive <environment>",
		Short: "Archive an environment for good",
		Long: `Archive an environment that nothing is deployed in any more. This cannot be undone.
The values that variables have only for this environment are deleted.

When it is the default, another one takes over. The last one cannot be archived.`,
		Example:    `  musher environment archive old-staging`,
		Operations: kit.Also(findsEnvironment, "archive_environment"),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&reason, "reason", "", "Why, for the audit log")
		},
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			var err error
			if found, err = c.ArchivableEnvironment(ctx, c.Name); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			question := "Archive the environment " + found.Slug + " for good? The values that variables have only for it are deleted."
			if found.IsDefault {
				question += " It is the default, and another one takes over."
			}

			return kit.Confirmation{Question: question}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.Environment, error) {
			return c.ArchiveEnvironment(ctx, found, strings.TrimSpace(reason))
		},
		Text: func(out *output.Writer, environment *client.Environment) {
			out.Success("Archived the environment %s", environment.Slug)
		},
	})
}
