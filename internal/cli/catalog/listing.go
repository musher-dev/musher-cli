package catalog

import (
	"context"
	"encoding/json"
	"slices"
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

// NewListing makes `musher listing`.
func NewListing(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("listing", "Find apps in the catalog",
		`Find an app in the catalog, and see what it needs and costs before you deploy it.

  musher listing list --search notes
  musher listing get memos
  musher deploy --listing memos

The catalog also lists components, the parts to build a blueprint of your own with.`,
		newListingListCmd(factory), newListingGetCmd(factory))
}

func newListingListCmd(factory kit.Factory) *cobra.Command {
	var (
		input    platform.ListListingsInput
		category string
	)

	return kit.NewListCmd(factory, &kit.ListSpec[client.Listing]{
		Use:   "list",
		Short: "List and search the apps in the catalog",
		Long: `List the apps in the catalog, those Musher recommends first. --search looks in their
names and one-line summaries, for the words as you write them.`,
		Example: `  musher listing list
  musher listing list --search postgres
  musher listing list --category databases
  musher listing list --components`,
		Operations: []string{"list_catalog_listings", "search_catalog_listings"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&input.Search, "search", "", "Only those with this in their name or summary")
			set.StringVar(&category, "category", "", "Only those of one category: "+strings.Join(categoryWords(), ", "))
			set.BoolVar(&input.Components, "components", false, "List components, and not apps")
		},
		Check: func() error {
			input.Search = strings.TrimSpace(input.Search)
			input.Category = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(category), "-", "_"))

			if input.Category != "" && !slices.Contains(client.ListingCategories, input.Category) {
				return clierrors.UsageFailure("The catalog has no category "+category, "Use "+strings.Join(categoryWords(), ", "))
			}

			return nil
		},
		Things: "listings",
		Empty:  "Nothing in the catalog matches. Try another word with --search, or 'musher listing list' for everything.",
		Columns: []kit.Column[client.Listing]{
			{Title: "SLUG", Value: func(l *client.Listing) string { return l.Slug }},
			{Title: "NAME", Value: func(l *client.Listing) string { return l.DisplayName }},
			{Title: "CATEGORY", Value: func(l *client.Listing) string { return categoryWord(l.Category) }},
			{Title: "ABOUT", Value: func(l *client.Listing) string { return wording.FirstLine(l.Summary) }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.Listing], error) {
			input.PageInput = page

			return c.ListListings(ctx, input)
		},
	})
}

// categoryWord is a category as the command line has it.
func categoryWord(category string) string {
	return strings.ToLower(strings.ReplaceAll(category, "_", "-"))
}

func categoryWords() []string {
	words := make([]string, len(client.ListingCategories))
	for index, category := range client.ListingCategories {
		words[index] = categoryWord(category)
	}

	return words
}

func newListingGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.ListingDetails]{
		Use:   "get <listing>",
		Short: "Show what an app is, what it needs and what it costs",
		Long: `Show an app of the catalog by its slug or ID: what it is, what running it costs, and
the values and connections it asks for.

The cost is an estimate of compute for one replica. Storage, traffic and model use
are billed apart and are not in it.`,
		Example: `  musher listing get n8n
  musher listing get n8n --json | jq '.values[] | select(.required) | .name'`,
		Operations: []string{
			"get_catalog_listing", "get_catalog_listing_by_slug", "get_catalog_listing_cost_estimate",
			"get_blueprint_version_deploy_form",
		},
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.ListingDetails, error) {
			return c.DescribeListing(ctx, c.Name)
		},
		Text: writeListing,
	})
}

func writeListing(out *output.Writer, listing *platform.ListingDetails) {
	fields := [][2]string{
		{"Slug", listing.Slug},
		{"Name", listing.DisplayName},
		{"ID", listing.ID},
		{"About", wording.FirstLine(listing.Summary)},
		{"Category", categoryWord(listing.Category)},
		{"Stage", strings.ToLower(listing.LifecycleStage)},
		{"License", listing.License},
		{"Homepage", listing.HomepageURL},
	}

	if listing.Publisher != nil {
		fields = append(fields, [2]string{"Publisher", listing.Publisher.DisplayName})
	}

	if listing.ItemType != client.ListingBlueprint {
		kit.WriteFields(out, fields)
		out.Info("It is a part to build with. Copy it with 'musher component create %s --listing %s'", listing.Slug, listing.Slug)

		return
	}

	if listing.Hardware != nil {
		fields = append(fields, [2]string{"Needs a GPU", wording.YesOrNo(listing.Hardware.RequiresGPU)})
	}

	if listing.Cost != nil {
		fields = append(fields,
			[2]string{"Runs", strings.Join(kit.RunningParts(listing.Cost), ", ")}, [2]string{"Cost", kit.PriceText(listing.Cost)})
	} else {
		fields = append(fields, [2]string{"Cost", "could not be read"})
	}

	kit.WriteFields(out, fields)
	writeValues(out, listing.Values)

	command := []string{"musher deploy --listing", listing.Slug}

	for index := range listing.Values {
		if field := &listing.Values[index]; field.Required && field.Kind == client.FieldSubmitted {
			command = append(command, givenAs(field))
		}
	}

	out.Info("Deploy it with '%s'", strings.Join(command, " "))
}

// givenAs is the flag that gives a value.
func givenAs(field *client.DeployField) string {
	if field.Sensitive {
		return "--param-file " + field.Name + "=PATH"
	}

	return "--param " + field.Name + "=VALUE"
}

// writeValues lists what an app asks for.
func writeValues(out *output.Writer, values []client.DeployField) {
	if len(values) == 0 {
		return
	}

	out.Print("\nValues:\n")

	for index := range values {
		field := &values[index]

		out.Print("  %s: %s (%s)\n", field.Name, wording.MessageOr(field.Label, field.Name), strings.Join(valueTraits(field), ", "))

		if about := wording.FirstLine(field.Description); about != "" {
			out.Print("      %s\n", about)
		}
	}
}

// valueTraits say how a value has to be given.
func valueTraits(field *client.DeployField) []string {
	if field.Kind != client.FieldSubmitted {
		return []string{"a connection of your organization, set up in the Console"}
	}

	traits := []string{"optional"}
	if field.Required {
		traits[0] = "required"
	}

	if field.Sensitive {
		return append(traits, "secret")
	}

	if len(field.Options) > 0 {
		choices := make([]string, len(field.Options))
		for index := range field.Options {
			choices[index] = plain(field.Options[index].Value)
		}

		traits = append(traits, "one of "+strings.Join(choices, " | "))
	}

	if field.Default != nil {
		traits = append(traits, "default "+plain(field.Default))
	}

	return traits
}

// plain is a JSON value as --param takes it.
func plain(value any) string {
	if text, ok := value.(string); ok {
		return wording.MessageOr(text, `""`)
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(encoded)
}
