// Package catalog makes the commands of what an app is deployed from: the public
// listings, and the blueprints and components of an organization.
package catalog

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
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

// NewBlueprint makes `musher blueprint`.
func NewBlueprint(factory kit.Factory) *cobra.Command {
	return newLibraryCmd(factory, &library{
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

// NewComponent makes `musher component`.
func NewComponent(factory kit.Factory) *cobra.Command {
	return newLibraryCmd(factory, &library{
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

func newLibraryCmd(factory kit.Factory, lib *library) *cobra.Command {
	kind := string(lib.kind)

	return kit.NewNounCmd(kind, lib.short, lib.long,
		newLibraryListCmd(factory, lib), newLibraryGetCmd(factory, lib), newLibraryCreateCmd(factory, lib), newLibraryUpdateCmd(factory, lib), newLibraryDeleteCmd(factory, lib),
		kit.NewNounCmd("version", "Manage the versions of a "+kind,
			"List, get, publish and withdraw the versions of a "+kind+". Name it with --"+kind+`.

A new version of one that exists is written in the Console, or by 'musher deploy' for
the project it is from.`,
			newVersionListCmd(factory, lib), newVersionGetCmd(factory, lib), newVersionPublishCmd(factory, lib), newVersionWithdrawCmd(factory, lib)))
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

func newLibraryListCmd(factory kit.Factory, lib *library) *cobra.Command {
	kind, search := string(lib.kind), ""

	return kit.NewListCmd(factory, &kit.ListSpec[client.LibraryItem]{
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
		Columns: []kit.Column[client.LibraryItem]{
			{Title: "NAME", Value: func(i *client.LibraryItem) string { return i.Slug }},
			{Title: "PUBLISHED", Value: func(i *client.LibraryItem) string { return revisionOf(i.LatestPublishedVersion) }},
			{Title: "DRAFT", Value: func(i *client.LibraryItem) string { return revisionOf(i.DraftVersion) }},
			{Title: "UPDATED", Value: func(i *client.LibraryItem) string { return wording.FormatTimestamp(i.UpdatedAt.Time) }},
			{Title: "ABOUT", Value: aboutItem},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.LibraryItem], error) {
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

	return wording.FirstLine(item.CurrentVersion.Description)
}

func newLibraryGetCmd(factory kit.Factory, lib *library) *cobra.Command {
	kind := string(lib.kind)

	return kit.NewGetCmd(factory, &kit.GetSpec[*client.LibraryItem]{
		Use:   "get <" + kind + ">",
		Short: "Show a " + kind,
		Long: "Show a " + kind + " by its name or ID, and which version of it is published. 'musher " + kind +
			"\nversion get' has the document of a version.",
		Example:    "  musher " + kind + " get shop",
		Operations: lib.finds,
		Fetch: func(ctx context.Context, c *kit.Call) (*client.LibraryItem, error) {
			return c.GetLibraryItem(ctx, lib.kind, c.Name)
		},
		Text: func(out *output.Writer, item *client.LibraryItem) {
			kit.WriteFields(out, [][2]string{
				{"Name", item.Slug},
				{"ID", item.ID},
				{"About", aboutItem(item)},
				{"Published version", revisionOf(item.LatestPublishedVersion)},
				{"Draft version", revisionOf(item.DraftVersion)},
				{"Versions", strconv.Itoa(item.VersionCount)},
				{"Managed by", strings.ToLower(item.ManagedBy)},
				{"Created", wording.FormatTimestamp(item.CreatedAt.Time)},
				{"Updated", wording.FormatTimestamp(item.UpdatedAt.Time)},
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

func newLibraryCreateCmd(factory kit.Factory, lib *library) *cobra.Command {
	var file, listing string

	kind := string(lib.kind)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.LibraryVersion]{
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
				return clierrors.UsageFailure("Say what to make it from", "Give one of --file and --listing")
			}

			return nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.LibraryVersion, error) {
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
					out.Muted("  %s", wording.Printable(problem))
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
	text, err := kit.ReadValue(file)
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
			problems = append(problems, source.Problem(&project.Diagnostic{Diagnostic: found[index]}))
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
		return nil, clierrors.UsageFailure(file+" is of a "+string(l.kind)+" named "+slug, "Use that name, or change metadata.slug in the file")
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

func newLibraryUpdateCmd(factory kit.Factory, lib *library) *cobra.Command {
	var name string

	kind := string(lib.kind)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.LibraryItem]{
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
				return clierrors.UsageFailure("Nothing to change", "Give the new name with --name")
			}

			return nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.LibraryItem, error) {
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
		return kit.Also(l.finds, "get_blueprint_version", "replace_blueprint_version")
	}

	return kit.Also(l.finds)
}

func newLibraryDeleteCmd(factory kit.Factory, lib *library) *cobra.Command {
	var found *client.LibraryItem

	kind := string(lib.kind)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.LibraryItem]{
		Use:        "delete <" + kind + ">",
		Short:      "Delete a " + kind + " and all its versions",
		Long:       "Delete a " + kind + " and every version of it, drafts and published. This cannot be undone.\n\n" + lib.lost,
		Example:    "  musher " + kind + " delete old-shop",
		Operations: kit.Also(lib.finds, lib.operation("delete_%s")),
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			var err error
			if found, err = c.GetLibraryItem(ctx, lib.kind, c.Name); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return kit.Confirmation{
				Question: "Delete the " + kind + " " + found.Slug + " with " +
					wording.Counted(found.VersionCount, "version", "versions") + "? This cannot be undone.",
				TypeName: found.Slug,
			}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.LibraryItem, error) {
			return found, c.DeleteLibraryItem(ctx, lib.kind, found)
		},
		Text: func(out *output.Writer, item *client.LibraryItem) {
			out.Success("Deleted the %s %s and all its versions", kind, item.Slug)
		},
	})
}
