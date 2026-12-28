package catalog

import (
	"context"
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

// parentFlag names the one a version is of.
type parentFlag struct {
	kind platform.LibraryKind
	name string
}

func (f *parentFlag) register(set *pflag.FlagSet) {
	set.StringVar(&f.name, string(f.kind), "", "Name or ID of the "+string(f.kind)+" (required)")
}

func (f *parentFlag) check() error {
	if f.name = strings.TrimSpace(f.name); f.name == "" {
		return clierrors.UsageFailure("Name the "+string(f.kind)+" with --"+string(f.kind),
			"See what exists with 'musher "+string(f.kind)+" list'")
	}

	return nil
}

// revisionNumber reads the argument of a command for one version.
func revisionNumber(text string) (int, error) {
	revision, err := strconv.Atoi(text)
	if err != nil || revision < 1 {
		return 0, clierrors.UsageFailure(strconv.Quote(text)+" is not a version", "Give its number, such as 3")
	}

	return revision, nil
}

func newVersionListCmd(factory kit.Factory, lib *library) *cobra.Command {
	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return kit.NewListCmd(factory, &kit.ListSpec[client.VersionSummary]{
		Use:        "list",
		Short:      "List the versions of a " + kind,
		Long:       "List the versions of a " + kind + ", newest first.",
		Example:    "  musher " + kind + " version list --" + kind + " shop",
		Operations: kit.Also(lib.finds, lib.operation("list_%s_versions")),
		Flags:      parent.register,
		Check:      parent.check,
		Things:     "versions",
		Empty:      "No versions.",
		Columns: []kit.Column[client.VersionSummary]{
			{Title: "VERSION", Value: func(v *client.VersionSummary) string { return strconv.Itoa(v.Revision) }},
			{Title: "STATUS", Value: func(v *client.VersionSummary) string { return strings.ToLower(v.Status) }},
			{Title: "PUBLISHED", Value: func(v *client.VersionSummary) string { return wording.FormatTimestamp(v.PublishedAt.Time) }},
			{Title: "ABOUT", Value: func(v *client.VersionSummary) string { return wording.FirstLine(v.Description) }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.VersionSummary], error) {
			return c.ListLibraryVersions(ctx, lib.kind, parent.name, page)
		},
	})
}

func newVersionGetCmd(factory kit.Factory, lib *library) *cobra.Command {
	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.LibraryVersion]{
		Use:   "get <version>",
		Short: "Show a version of a " + kind + " and what uses it",
		Long: "Show a version of a " + kind + ` by its number, what uses it and, for a draft, what keeps it
from being published. --json has its document too.`,
		Example: "  musher " + kind + " version get 3 --" + kind + " shop\n  musher " + kind + " version get 3 --" + kind +
			" shop --json | jq .document",
		Operations: kit.Also(lib.finds, lib.operation("get_%s_version"), lib.operation("get_%s_version_usage")),
		Flags:      parent.register,
		Check:      parent.check,
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.LibraryVersion, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return nil, err
			}

			return c.GetLibraryVersion(ctx, lib.kind, parent.name, revision)
		},
		Text: func(out *output.Writer, version *platform.LibraryVersion) {
			kit.WriteFields(out, [][2]string{
				{"Name", version.Slug},
				{"Version", strconv.Itoa(version.Revision)},
				{"Status", strings.ToLower(version.Status)},
				{"Reason", version.StatusReason},
				{"Published", wording.FormatTimestamp(version.PublishedAt)},
				{"Used by", strings.Join(version.Usage.Lines(), "; ")},
			})

			for _, problem := range version.Problems {
				out.Print("Problem: %s\n", wording.Printable(problem))
			}
		},
	})
}

func newVersionPublishCmd(factory kit.Factory, lib *library) *cobra.Command {
	var draft *platform.LibraryVersion

	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.LibraryVersion]{
		Use:   "publish <version>",
		Short: "Publish a draft for good",
		Long: "Publish the draft of a " + kind + `. After that it never changes: a change is a new
version.

` + wrapped(lib.published),
		Example:    "  musher " + kind + " version publish 3 --" + kind + " shop",
		Operations: kit.Also(lib.finds, lib.operation("get_%s_version"), lib.operation("publish_%s_version")),
		Flags:      parent.register,
		Check:      parent.check,
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return kit.Confirmation{}, err
			}

			if draft, err = c.PublishableVersion(ctx, lib.kind, parent.name, revision); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return kit.Confirmation{Question: "Publish " + draft.String() + "? It can never change after that. " + lib.published}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.LibraryVersion, error) {
			return c.PublishVersion(ctx, draft)
		},
		Text: func(out *output.Writer, version *platform.LibraryVersion) {
			out.Success("Published %s", version)

			if lib.kind == platform.KindBlueprint {
				out.Info("Deploy it with 'musher deploy --blueprint %s'", version.Slug)
			}
		},
	})
}

func newVersionWithdrawCmd(factory kit.Factory, lib *library) *cobra.Command {
	var (
		found  *platform.LibraryVersion
		reason string
	)

	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.LibraryVersion]{
		Use:   "withdraw <version>",
		Short: "Take a published version out of use for good",
		Long: "Withdraw a published version of a " + kind + `, such as one that is broken. This cannot
be undone.

` + wrapped(lib.withdrawn) + `

The question names what uses it. From then on, the newest version that is
still published is the one in use.`,
		Example: "  musher " + kind + " version withdraw 3 --" + kind + ` shop --reason "Leaks its connections"`,
		Operations: kit.Also(lib.finds, lib.operation("get_%s_version"), lib.operation("get_%s_version_usage"),
			lib.operation("withdraw_%s_version")),
		Flags: func(set *pflag.FlagSet) {
			parent.register(set)
			set.StringVar(&reason, "reason", "", "Why, for those who use it and the audit log")
		},
		Check: parent.check,
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return kit.Confirmation{}, err
			}

			if found, err = c.WithdrawableVersion(ctx, lib.kind, parent.name, revision); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			users := "Nothing of your organization uses it."
			if lines := found.Usage.Lines(); len(lines) > 0 {
				users = "It is used by " + strings.Join(lines, "; ") + "."
			}

			return kit.Confirmation{Question: "Withdraw " + found.String() + " for good? " + lib.withdrawn + " " + users}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.LibraryVersion, error) {
			return c.WithdrawVersion(ctx, found, strings.TrimSpace(reason))
		},
		Text: func(out *output.Writer, version *platform.LibraryVersion) {
			out.Success("Withdrew %s", version)
		},
	})
}
