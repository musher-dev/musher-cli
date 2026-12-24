package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// catalogReader is what deploying a listing reads before it asks to go on.
type catalogReader interface {
	GetListingBySlug(ctx context.Context, slug string) (*client.Listing, error)
	GetListingCost(ctx context.Context, listingID string) (*client.ListingCost, error)
	GetDeployForm(ctx context.Context, blueprintID string, revision int) (*client.DeployForm, error)
}

// valueAsker asks for the values a deploy form needs. *prompt.Prompter
// satisfies it.
type valueAsker interface {
	CanPrompt() bool
	Input(message, defaultValue string) (string, error)
	Password(message string) (string, error)
}

// notForAListing are the flags that say what a listing says itself.
var notForAListing = []string{
	"image", "repository", "kind", "size", "port", "env", "env-file", "force", "no-build", "platform", "tag",
}

// runDeployListing deploys an app from the catalog.
func runDeployListing(cmd *cobra.Command, args []string, flags *deployFlags) error {
	ctx := cmd.Context()
	out := output.FromContext(ctx)
	cfg := config.FromContext(ctx)

	for _, name := range notForAListing {
		if cmd.Flags().Changed(name) {
			return &clierrors.CLIError{
				Message: "--" + name + " does not apply to a listing, which says what it runs",
				Hint:    "Give a value the listing asks for with --param NAME=VALUE",
				Code:    clierrors.ExitUsage,
			}
		}
	}

	given, err := parseParams(flags.params)
	if err != nil {
		return err
	}

	opts, err := deployOptions(cmd, flags, cfg)
	if err != nil {
		return err
	}

	api, err := requireAuthFromContext(ctx)
	if err != nil {
		return err
	}

	listing, err := readListing(ctx, api, flags.listing)
	if err != nil {
		return err
	}

	form, err := api.GetDeployForm(ctx, listing.BlueprintID, listing.BlueprintVersion)
	if err != nil {
		return platform.Failure("Could not read what "+listing.DisplayName+" asks for", err) //nolint:wrapcheck // the use case says what failed
	}

	input := newListingInput(listing, args, flags, cfg)
	prompter := prompt.New(out)

	input.Listing.Parameters, err = listingParameters(form, given, askerFor(out, prompter))
	if err != nil {
		return err
	}

	// The platform refuses a name that does not exist without repeating it.
	if names := unlisted(form, given); len(names) > 0 {
		out.Warning("%s does not ask for %s. Check the spelling if it is refused.",
			listing.DisplayName, strings.Join(names, ", "))
	}

	if err := confirmListing(ctx, out, api, listing, input, flags.yes); err != nil {
		return err
	}

	return executeDeploy(ctx, out, api, input, opts)
}

// newListingInput is the request to deploy a listing. It takes the listing's
// slug as its name unless it is given one.
func newListingInput(
	listing *client.Listing, args []string, flags *deployFlags, cfg *config.Config,
) *workflow.DeployInput {
	input := &workflow.DeployInput{
		Name:         listing.Slug,
		Environment:  cfg.Environment(),
		Organization: cfg.Organization(),
		Listing:      &workflow.ListingInput{ID: listing.ID, Name: listing.DisplayName},
	}

	applyDeployFlags(input, flags)

	if len(args) == 1 {
		input.Name = args[0]
	}

	return input
}

// readListing resolves the slug of an app in the catalog.
func readListing(ctx context.Context, api catalogReader, slug string) (*client.Listing, error) {
	slug = strings.TrimSpace(slug)

	listing, err := api.GetListingBySlug(ctx, slug)
	if err != nil {
		if platform.IsNotFound(err) {
			return nil, &clierrors.CLIError{
				Message: "The catalog has no listing " + slug,
				Hint:    "Use the last part of the listing's address in the catalog, such as n8n",
				Code:    clierrors.ExitGeneral,
			}
		}

		return nil, platform.Failure("Could not read the listing "+slug, err) //nolint:wrapcheck // the use case says what failed
	}

	if listing.ItemType != client.ListingBlueprint || listing.BlueprintID == "" {
		return nil, &clierrors.CLIError{
			Message: listing.DisplayName + " is a component, not an app, so it does not deploy by itself",
			Hint:    "Add it to a blueprint",
			Code:    clierrors.ExitUsage,
		}
	}

	return listing, nil
}

// parseParams reads --param NAME=VALUE. An error names no value: it can be a
// secret.
func parseParams(pairs []string) (map[string]string, error) {
	given := make(map[string]string, len(pairs))

	for _, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if name = strings.TrimSpace(name); !found || name == "" {
			return nil, usageFailure("Invalid --param value: it does not start with NAME=", "Use --param NAME=VALUE")
		}

		given[name] = value
	}

	return given, nil
}

// askerFor is the prompter when a person can answer it, or nil.
func askerFor(out *output.Writer, prompter *prompt.Prompter) valueAsker {
	if out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	return prompter
}

// listingParameters are the values to submit: those given, and those asker is
// told for what the form requires. A nil asker asks nobody.
func listingParameters(form *client.DeployForm, given map[string]string, asker valueAsker) (map[string]any, error) {
	parameters := make(map[string]any, len(given))
	fields := make(map[string]*client.DeployField, len(form.Fields))

	for index := range form.Fields {
		fields[form.Fields[index].Name] = &form.Fields[index]
	}

	for name, text := range given {
		// The form leaves out a parameter with no label, which still takes a
		// value. The platform refuses a name that does not exist.
		value, err := parameterValue(fields[name], name, text)
		if err != nil {
			return nil, err
		}

		parameters[name] = value
	}

	var missing []string

	for index := range form.Fields {
		field := &form.Fields[index]
		if _, ok := parameters[field.Name]; ok || !field.Required || field.Kind != client.FieldSubmitted {
			continue
		}

		text, err := askFor(field, asker)
		if err != nil {
			return nil, err
		}

		if text == "" {
			missing = append(missing, field.Name)

			continue
		}

		if parameters[field.Name], err = parameterValue(field, field.Name, text); err != nil {
			return nil, err
		}
	}

	if len(missing) > 0 {
		return nil, usageFailure(
			"The listing needs a value for "+strings.Join(missing, ", "),
			"Give each with --param NAME=VALUE, or run this in a terminal to be asked")
	}

	return parameters, nil
}

// unlisted are the names given that the form does not show, in order.
func unlisted(form *client.DeployForm, given map[string]string) []string {
	var names []string

	for name := range given {
		if !slices.ContainsFunc(form.Fields, func(field client.DeployField) bool { return field.Name == name }) {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

// askFor asks for one value. No answer is an empty one.
func askFor(field *client.DeployField, asker valueAsker) (string, error) {
	if asker == nil {
		return "", nil
	}

	label := messageOr(field.Label, field.Name)
	if field.Description != "" {
		label += " (" + field.Description + ")"
	}

	ask := func() (string, error) { return asker.Input(label, "") }
	if field.Sensitive {
		ask = func() (string, error) { return asker.Password(label) }
	}

	text, err := ask()
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitGeneral, "Could not read "+field.Name, err)
	}

	return text, nil
}

// parameterValue is text as the value the field's schema wants. Text stays
// text; anything else is read as JSON, so that 5 is a number.
func parameterValue(field *client.DeployField, name, text string) (any, error) {
	if field == nil {
		return text, nil
	}

	if field.Kind != client.FieldSubmitted {
		return nil, usageFailure(
			name+" is a connection, which --param cannot give",
			"Set the connection up in the Console, and the app uses the organization's own")
	}

	if takesText(field.Schema["type"]) {
		return text, nil
	}

	var value any

	// A Number keeps a long integer whole. Valid refuses anything after the
	// value, which a decoder leaves unread.
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	if err := decoder.Decode(&value); err != nil || !json.Valid([]byte(text)) {
		return nil, usageFailure(
			"The value of "+name+" is not of the type the listing takes",
			"Write a number or true or false plainly, and a list or an object as JSON")
	}

	return value, nil
}

// takesText says whether a schema's type admits a string. One that names no
// type is taken to.
func takesText(kind any) bool {
	switch kind := kind.(type) {
	case string:
		return kind == "string"
	case []any:
		return slices.Contains(kind, any("string"))
	default:
		return true
	}
}

func usageFailure(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitUsage}
}

// confirmListing says what will run and what it costs, and asks to go on.
func confirmListing(
	ctx context.Context, out *output.Writer, api catalogReader,
	listing *client.Listing, input *workflow.DeployInput, yes bool,
) error {
	prompter := prompt.New(out)
	if yes || out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	out.Muted("Deploy %s", input.Name)
	out.Muted("  listing:     %s", listing.DisplayName)
	out.Muted("  environment: %s", environmentLabel(input.Environment))

	for _, line := range costLines(ctx, api, listing) {
		out.Muted("  %s", line)
	}

	return askToDeploy(prompter)
}

// costLines say what runs and what it costs. A cost that cannot be read does
// not stop a deploy, but is not left out in silence.
func costLines(ctx context.Context, api catalogReader, listing *client.Listing) []string {
	cost, err := api.GetListingCost(ctx, listing.ID)
	if err != nil {
		return []string{"cost:        could not be read"}
	}

	var runs []string

	for index := range cost.Nodes {
		if !cost.Nodes[index].External {
			runs = append(runs, cost.Nodes[index].Node)
		}
	}

	price := "about " + cost.EstimatedMonthlyRate + " " + strings.ToUpper(cost.Currency) + " a month for compute (" +
		cost.HourlyRate + " an hour) for each replica"

	switch {
	case !cost.Complete:
		price = "at least " + strings.TrimPrefix(price, "about ") + "; part of it has no price yet"
	case cost.RateStatus == client.RatePlaceholder:
		price += "; the price may change"
	}

	return []string{
		"runs:        " + strings.Join(runs, ", "),
		"cost:        " + price,
		"             storage, traffic and model use are billed apart",
	}
}
