package main

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
)

// library is what the commands of blueprints and of components differ in.
type library struct {
	kind platform.LibraryKind
	// family is the specification its documents follow.
	family document.Family
	// short and long are the help of the noun.
	short, long string
	// finds are the operations that finding one calls.
	finds []string
	// lost says what else goes when one is deleted, for the help.
	lost string
	// published and withdrawn say what each does to others, for the help and the
	// question.
	published, withdrawn string
}

func newBlueprintCmd() *cobra.Command {
	return newLibraryCmd(&library{
		kind: platform.KindBlueprint, family: document.Blueprint,
		short: "Manage your organization's own blueprints",
		long: `List, get, create, rename and delete your organization's blueprints. A blueprint
says which components an app runs and how they are connected.

It has numbered versions. A draft can change. A published version never does, and is
what 'musher deploy --blueprint' deploys. 'musher deploy' in a project writes and
publishes its blueprint for you.`,
		finds: []string{"list_organizations", "get_blueprint", "list_blueprints"},
		lost:  "It is refused while a deployment runs a version of it, or the catalog offers one.",
		published: "New deployments use it unless they name another version. Those that run an earlier one stay on it " +
			"until you move them with 'musher deployment update'.",
		withdrawn: "It is no longer there for new deployments. Those that run it go on running.",
	})
}

func newComponentCmd() *cobra.Command {
	return newLibraryCmd(&library{
		kind: platform.KindComponent, family: document.Component,
		short: "Manage your organization's own components",
		long: `List, get, create, rename and delete your organization's components. A component is
one part of an app: what it runs, and what it needs and offers. A blueprint puts
components together.

It has numbered versions. A draft can change. A published version never does, and is
what a blueprint can use. 'musher deploy' in a project writes and publishes its
components for you.`,
		finds: []string{"list_organizations", "get_component", "list_components"},
		lost: `It is refused while a draft or a published blueprint uses a version of it. A withdrawn
blueprint does not count: a deployment that still runs one goes on running, but may
no longer be redeployed or changed.`,
		published: "Blueprints can use it from now on. Those that use an earlier one stay on it.",
		withdrawn: "No blueprint can be published with it again. Published blueprints that use it, and their deployments, go on working.",
	})
}

func newLibraryCmd(lib *library) *cobra.Command {
	kind := string(lib.kind)

	return newNounCmd(kind, lib.short, lib.long,
		newLibraryListCmd(lib), newLibraryGetCmd(lib), newLibraryCreateCmd(lib), newLibraryUpdateCmd(lib), newLibraryDeleteCmd(lib),
		newNounCmd("version", "Manage the versions of a "+kind,
			"List, get, publish and withdraw the versions of a "+kind+". Name it with --"+kind+`.

A new version of one that exists is written in the Console, or by 'musher deploy' for
the project it is from.`,
			newVersionListCmd(lib), newVersionGetCmd(lib), newVersionPublishCmd(lib), newVersionWithdrawCmd(lib)))
}

// wrapped breaks a text into lines of the width of the help. A question has it on one.
func wrapped(text string) string {
	const width = 84

	var lines []string

	line := ""

	for word := range strings.FieldsSeq(text) {
		if line != "" && len(line)+1+len(word) > width {
			lines, line = append(lines, line), ""
		}

		line = strings.TrimSpace(line + " " + word)
	}

	return strings.Join(append(lines, line), "\n")
}

// operation names one of the operations that differ in the kind only, as in
// delete_%s.
func (l *library) operation(name string) string {
	return strings.ReplaceAll(name, "%s", string(l.kind))
}

func newLibraryListCmd(lib *library) *cobra.Command {
	kind, search := string(lib.kind), ""

	return newListCmd(&listSpec[client.LibraryItem]{
		Use:   "list",
		Short: "List your organization's " + kind + "s",
		Long: "List your organization's " + kind + `s, those changed last first. Those Musher made for a
deployment from the catalog or a codebase are not among them.`,
		Example:    "  musher " + kind + " list\n  musher " + kind + " list --search shop",
		Operations: []string{"list_organizations", lib.operation("list_%ss")},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&search, "search", "", "Only those with this in their name")
		},
		Things: kind + "s",
		Empty: "No " + kind + "s. 'musher deploy' in a project publishes one, and 'musher " + kind +
			" create <name>' makes one from a file or the catalog.",
		Columns: []column[client.LibraryItem]{
			{Title: "NAME", Value: func(i *client.LibraryItem) string { return i.Slug }},
			{Title: "PUBLISHED", Value: func(i *client.LibraryItem) string { return revisionOf(i.LatestPublishedVersion) }},
			{Title: "DRAFT", Value: func(i *client.LibraryItem) string { return revisionOf(i.DraftVersion) }},
			{Title: "UPDATED", Value: func(i *client.LibraryItem) string { return formatTimestamp(i.UpdatedAt.Time) }},
			{Title: "ABOUT", Value: aboutItem},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.LibraryItem], error) {
			return c.ListLibrary(ctx, lib.kind, platform.ListLibraryInput{PageInput: page, Search: strings.TrimSpace(search)})
		},
	})
}

// revisionOf is the number of a version there may not be.
func revisionOf(version *client.VersionSummary) string {
	if version == nil {
		return ""
	}

	return strconv.Itoa(version.Revision)
}

func aboutItem(item *client.LibraryItem) string {
	if item.CurrentVersion == nil {
		return ""
	}

	return firstLine(item.CurrentVersion.Description)
}

func newLibraryGetCmd(lib *library) *cobra.Command {
	kind := string(lib.kind)

	return newGetCmd(&getSpec[*client.LibraryItem]{
		Use:   "get <" + kind + ">",
		Short: "Show a " + kind,
		Long: "Show a " + kind + " by its name or ID, and which version of it is published. 'musher " + kind +
			"\nversion get' has the document of a version.",
		Example:    "  musher " + kind + " get shop",
		Operations: lib.finds,
		Fetch: func(ctx context.Context, c *call) (*client.LibraryItem, error) {
			return c.GetLibraryItem(ctx, lib.kind, c.Name)
		},
		Text: func(out *output.Writer, item *client.LibraryItem) {
			writeFields(out, [][2]string{
				{"Name", item.Slug},
				{"ID", item.ID},
				{"About", aboutItem(item)},
				{"Published version", revisionOf(item.LatestPublishedVersion)},
				{"Draft version", revisionOf(item.DraftVersion)},
				{"Versions", strconv.Itoa(item.VersionCount)},
				{"Managed by", strings.ToLower(item.ManagedBy)},
				{"Created", formatTimestamp(item.CreatedAt.Time)},
				{"Updated", formatTimestamp(item.UpdatedAt.Time)},
			})

			switch {
			case item.DraftVersion != nil:
				out.Info("Publish the draft with '%s'", lib.versionCommand("publish", item.Slug, item.DraftVersion.Revision))
			case lib.kind == platform.KindBlueprint && item.LatestPublishedVersion != nil:
				out.Info("Deploy it with 'musher deploy --blueprint %s'", item.Slug)
			}
		},
	})
}

// versionCommand is the command line for one version, for a hint.
func (l *library) versionCommand(verb, slug string, revision int) string {
	return "musher " + string(l.kind) + " version " + verb + " " + strconv.Itoa(revision) + " --" + string(l.kind) + " " + slug
}

func newLibraryCreateCmd(lib *library) *cobra.Command {
	var file, listing string

	kind := string(lib.kind)

	return newActionCmd(&actionSpec[*platform.LibraryVersion]{
		Use:   "create <name>",
		Short: "Create a " + kind + " from a file or from the catalog",
		Long: "Create a " + kind + ` as a draft, from one of:

  --file      its document, in YAML or JSON. - reads standard input.
  --listing   a listing of the catalog, to change the copy.

A draft that breaks a rule is kept, and the rules it breaks are listed. A blueprint
names its components by ID and version here, and not by file. For the files of a
project, use 'musher deploy', which publishes all of them.

The CLI cannot change a draft's document yet. Do that in the Console, or delete the
` + kind + ` and create it again.`,
		Example:    "  musher " + kind + " create shop --file ./" + kind + ".yaml\n  musher " + kind + " create notes --listing memos",
		Operations: append(lib.creates(), "get_catalog_listing", "get_catalog_listing_by_slug"),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&file, "file", "", "File with the document, or - for standard input")
			set.StringVar(&listing, "listing", "", "Listing of the catalog to copy")
		},
		Check: func() error {
			if (file == "") == (listing == "") {
				return usageFailure("Say what to make it from", "Give one of --file and --listing")
			}

			return nil
		},
		Run: func(ctx context.Context, c *call) (*platform.LibraryVersion, error) {
			if listing != "" {
				return c.CopyListing(ctx, lib.kind, c.Name, listing)
			}

			value, err := lib.readDocument(file, c.Name)
			if err != nil {
				return nil, err
			}

			return c.CreateLibraryItem(ctx, lib.kind, c.Name, value)
		},
		Text: func(out *output.Writer, draft *platform.LibraryVersion) {
			out.Success("Created the %s %s, with version %d as a draft", kind, draft.Slug, draft.Revision)

			if len(draft.Problems) > 0 {
				out.Warning("It cannot be published yet:")

				for _, problem := range draft.Problems {
					out.Muted("  %s", printable(problem))
				}

				return
			}

			out.Info("Publish it with '%s'", lib.versionCommand("publish", draft.Slug, draft.Revision))
		},
	})
}

func (l *library) creates() []string {
	return []string{
		"list_organizations", l.operation("list_%ss"), l.operation("create_%s"), l.operation("clone_%s_from_listing"),
	}
}

// readDocument reads the document of a new one, and checks what can be without the
// platform: that it is one, and of the kind and the name that were asked for.
func (l *library) readDocument(file, name string) (any, error) {
	text, err := readValue(file)
	if err != nil {
		return nil, err
	}

	read, found := document.Parse(file, []byte(text))
	if read != nil {
		structural, checkErr := read.ValidateStructure(l.family)
		if checkErr != nil {
			return nil, clierrors.Wrap(clierrors.ExitGeneral, "Could not check "+file, checkErr)
		}

		found = append(found, structural...)
	}

	var problems []string

	for index := range found {
		if found[index].Severity == document.SeverityError {
			problems = append(problems, problem(&project.Diagnostic{Diagnostic: found[index]}))
		}
	}

	if len(problems) > 0 {
		return nil, &clierrors.CLIError{
			Message: file + " is not a valid " + string(l.kind) + " document",
			Hint:    "Fix the lines listed above. https://specifications.musher.dev describes the format",
			Details: problems, Code: clierrors.ExitInvalidSpec,
		}
	}

	if slug := documentSlug(read.Value()); slug != "" && slug != name {
		return nil, usageFailure(file+" is of a "+string(l.kind)+" named "+slug, "Use that name, or change metadata.slug in the file")
	}

	return read.Value(), nil
}

// documentSlug is the name that a blueprint's document can state.
func documentSlug(value any) string {
	members, _ := value.(map[string]any)                //nolint:errcheck // the schema requires an object
	metadata, _ := members["metadata"].(map[string]any) //nolint:errcheck // the schema requires an object
	slug, _ := metadata["slug"].(string)                //nolint:errcheck // absent in a component

	return slug
}

func newLibraryUpdateCmd(lib *library) *cobra.Command {
	var name string

	kind := string(lib.kind)

	return newActionCmd(&actionSpec[*client.LibraryItem]{
		Use:   "update <" + kind + ">",
		Short: "Rename a " + kind + " that is not published yet",
		Long: "Rename a " + kind + ` that has published nothing yet. Once a version is published, its
name is fixed: others refer to it.

What it runs is not changed here but with a new version, which is written in the
Console, or by 'musher deploy' for the project it is from.`,
		Example:    "  musher " + kind + " update shop --name store",
		Operations: append(lib.renames(), lib.operation("update_%s")),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&name, "name", "", "New name: lower-case letters, digits and hyphens")
		},
		Check: func() error {
			if name = strings.TrimSpace(name); name == "" {
				return usageFailure("Nothing to change", "Give the new name with --name")
			}

			return nil
		},
		Run: func(ctx context.Context, c *call) (*client.LibraryItem, error) {
			return c.RenameLibraryItem(ctx, lib.kind, c.Name, name)
		},
		Text: func(out *output.Writer, item *client.LibraryItem) {
			out.Success("The %s is now named %s", kind, item.Slug)
		},
	})
}

// renames are the operations of a rename beside the rename itself: a blueprint's
// draft states its name too.
func (l *library) renames() []string {
	if l.kind == platform.KindBlueprint {
		return also(l.finds, "get_blueprint_version", "replace_blueprint_version")
	}

	return also(l.finds)
}

func newLibraryDeleteCmd(lib *library) *cobra.Command {
	var found *client.LibraryItem

	kind := string(lib.kind)

	return newActionCmd(&actionSpec[*client.LibraryItem]{
		Use:        "delete <" + kind + ">",
		Short:      "Delete a " + kind + " and all its versions",
		Long:       "Delete a " + kind + " and every version of it, drafts and published. This cannot be undone.\n\n" + lib.lost,
		Example:    "  musher " + kind + " delete old-shop",
		Operations: also(lib.finds, lib.operation("delete_%s")),
		Confirm: func(ctx context.Context, c *call) (confirmation, error) {
			var err error
			if found, err = c.GetLibraryItem(ctx, lib.kind, c.Name); err != nil {
				return confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return confirmation{
				Question: "Delete the " + kind + " " + found.Slug + " with " +
					counted(found.VersionCount, "version", "versions") + "? This cannot be undone.",
				TypeName: found.Slug,
			}, nil
		},
		Run: func(ctx context.Context, c *call) (*client.LibraryItem, error) {
			return found, c.DeleteLibraryItem(ctx, lib.kind, found)
		},
		Text: func(out *output.Writer, item *client.LibraryItem) {
			out.Success("Deleted the %s %s and all its versions", kind, item.Slug)
		},
	})
}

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
		return usageFailure("Name the "+string(f.kind)+" with --"+string(f.kind),
			"See what exists with 'musher "+string(f.kind)+" list'")
	}

	return nil
}

// revisionNumber reads the argument of a command for one version.
func revisionNumber(text string) (int, error) {
	revision, err := strconv.Atoi(text)
	if err != nil || revision < 1 {
		return 0, usageFailure(strconv.Quote(text)+" is not a version", "Give its number, such as 3")
	}

	return revision, nil
}

func newVersionListCmd(lib *library) *cobra.Command {
	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return newListCmd(&listSpec[client.VersionSummary]{
		Use:        "list",
		Short:      "List the versions of a " + kind,
		Long:       "List the versions of a " + kind + ", newest first.",
		Example:    "  musher " + kind + " version list --" + kind + " shop",
		Operations: also(lib.finds, lib.operation("list_%s_versions")),
		Flags:      parent.register,
		Check:      parent.check,
		Things:     "versions",
		Empty:      "No versions.",
		Columns: []column[client.VersionSummary]{
			{Title: "VERSION", Value: func(v *client.VersionSummary) string { return strconv.Itoa(v.Revision) }},
			{Title: "STATUS", Value: func(v *client.VersionSummary) string { return strings.ToLower(v.Status) }},
			{Title: "PUBLISHED", Value: func(v *client.VersionSummary) string { return formatTimestamp(v.PublishedAt.Time) }},
			{Title: "ABOUT", Value: func(v *client.VersionSummary) string { return firstLine(v.Description) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.VersionSummary], error) {
			return c.ListLibraryVersions(ctx, lib.kind, parent.name, page)
		},
	})
}

func newVersionGetCmd(lib *library) *cobra.Command {
	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return newGetCmd(&getSpec[*platform.LibraryVersion]{
		Use:   "get <version>",
		Short: "Show a version of a " + kind + " and what uses it",
		Long: "Show a version of a " + kind + ` by its number, what uses it and, for a draft, what keeps it
from being published. --json has its document too.`,
		Example: "  musher " + kind + " version get 3 --" + kind + " shop\n  musher " + kind + " version get 3 --" + kind +
			" shop --json | jq .document",
		Operations: also(lib.finds, lib.operation("get_%s_version"), lib.operation("get_%s_version_usage")),
		Flags:      parent.register,
		Check:      parent.check,
		Fetch: func(ctx context.Context, c *call) (*platform.LibraryVersion, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return nil, err
			}

			return c.GetLibraryVersion(ctx, lib.kind, parent.name, revision)
		},
		Text: func(out *output.Writer, version *platform.LibraryVersion) {
			writeFields(out, [][2]string{
				{"Name", version.Slug},
				{"Version", strconv.Itoa(version.Revision)},
				{"Status", strings.ToLower(version.Status)},
				{"Reason", version.StatusReason},
				{"Published", formatTimestamp(version.PublishedAt)},
				{"Used by", strings.Join(version.Usage.Lines(), "; ")},
			})

			for _, problem := range version.Problems {
				out.Print("Problem: %s\n", printable(problem))
			}
		},
	})
}

func newVersionPublishCmd(lib *library) *cobra.Command {
	var draft *platform.LibraryVersion

	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return newActionCmd(&actionSpec[*platform.LibraryVersion]{
		Use:   "publish <version>",
		Short: "Publish a draft for good",
		Long: "Publish the draft of a " + kind + `. After that it never changes: a change is a new
version.

` + wrapped(lib.published),
		Example:    "  musher " + kind + " version publish 3 --" + kind + " shop",
		Operations: also(lib.finds, lib.operation("get_%s_version"), lib.operation("publish_%s_version")),
		Flags:      parent.register,
		Check:      parent.check,
		Confirm: func(ctx context.Context, c *call) (confirmation, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return confirmation{}, err
			}

			if draft, err = c.PublishableVersion(ctx, lib.kind, parent.name, revision); err != nil {
				return confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return confirmation{Question: "Publish " + draft.String() + "? It can never change after that. " + lib.published}, nil
		},
		Run: func(ctx context.Context, c *call) (*platform.LibraryVersion, error) {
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

func newVersionWithdrawCmd(lib *library) *cobra.Command {
	var (
		found  *platform.LibraryVersion
		reason string
	)

	parent := &parentFlag{kind: lib.kind}
	kind := string(lib.kind)

	return newActionCmd(&actionSpec[*platform.LibraryVersion]{
		Use:   "withdraw <version>",
		Short: "Take a published version out of use for good",
		Long: "Withdraw a published version of a " + kind + `, such as one that is broken. This cannot
be undone.

` + wrapped(lib.withdrawn) + `

The question names what uses it. From then on, the newest version that is
still published is the one in use.`,
		Example: "  musher " + kind + " version withdraw 3 --" + kind + ` shop --reason "Leaks its connections"`,
		Operations: also(lib.finds, lib.operation("get_%s_version"), lib.operation("get_%s_version_usage"),
			lib.operation("withdraw_%s_version")),
		Flags: func(set *pflag.FlagSet) {
			parent.register(set)
			set.StringVar(&reason, "reason", "", "Why, for those who use it and the audit log")
		},
		Check: parent.check,
		Confirm: func(ctx context.Context, c *call) (confirmation, error) {
			revision, err := revisionNumber(c.Name)
			if err != nil {
				return confirmation{}, err
			}

			if found, err = c.WithdrawableVersion(ctx, lib.kind, parent.name, revision); err != nil {
				return confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			users := "Nothing of your organization uses it."
			if lines := found.Usage.Lines(); len(lines) > 0 {
				users = "It is used by " + strings.Join(lines, "; ") + "."
			}

			return confirmation{Question: "Withdraw " + found.String() + " for good? " + lib.withdrawn + " " + users}, nil
		},
		Run: func(ctx context.Context, c *call) (*platform.LibraryVersion, error) {
			return c.WithdrawVersion(ctx, found, strings.TrimSpace(reason))
		},
		Text: func(out *output.Writer, version *platform.LibraryVersion) {
			out.Success("Withdrew %s", version)
		},
	})
}
