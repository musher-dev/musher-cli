package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// fakeCatalog is a scripted catalogReader.
type fakeCatalog struct {
	listing *client.Listing
	cost    *client.ListingCost
	err     error
}

func (f *fakeCatalog) GetListingBySlug(context.Context, string) (*client.Listing, error) {
	return f.listing, f.err
}

func (f *fakeCatalog) GetListingCost(context.Context, string) (*client.ListingCost, error) {
	return f.cost, f.err
}

func (*fakeCatalog) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return &client.DeployForm{}, nil
}

// fakeAsker answers every question, and keeps what it was asked.
type fakeAsker struct {
	answer string
	asked  []string
}

func (*fakeAsker) CanPrompt() bool { return true }

func (f *fakeAsker) Input(message, _ string) (string, error) {
	f.asked = append(f.asked, "input "+message)

	return f.answer, nil
}

func (f *fakeAsker) Password(message string) (string, error) {
	f.asked = append(f.asked, "password "+message)

	return f.answer, nil
}

func wantExit(t *testing.T, err error, code int, message string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("err = %v, want a CLIError", err)
	}

	if cliErr.Code != code || !strings.Contains(cliErr.Message, message) {
		t.Errorf("err = %d %q, want %d and %q", cliErr.Code, cliErr.Message, code, message)
	}
}

func field(name, kind string, required bool, valueType any) client.DeployField {
	return client.DeployField{
		Name: name, Label: strings.ToUpper(name), Kind: kind, Required: required, Schema: map[string]any{"type": valueType},
	}
}

func TestReadListing(t *testing.T) {
	t.Parallel()

	missing := &client.HTTPStatusError{Operation: "test", Status: statusNotFound}

	_, err := readListing(t.Context(), &fakeCatalog{err: missing}, "nowhere")
	wantExit(t, err, clierrors.ExitGeneral, "no listing nowhere")

	_, err = readListing(t.Context(), &fakeCatalog{
		listing: &client.Listing{DisplayName: "Postgres", ItemType: "COMPONENT"},
	}, "postgres")
	wantExit(t, err, clierrors.ExitUsage, "Postgres is a component")

	app := &client.Listing{ID: "listing-1", ItemType: client.ListingBlueprint, BlueprintID: "bp-1"}

	got, err := readListing(t.Context(), &fakeCatalog{listing: app}, "n8n")
	if err != nil || got != app {
		t.Errorf("readListing() = %v, %v", got, err)
	}
}

func TestParseParams(t *testing.T) {
	t.Parallel()

	given, err := parseParams([]string{"adminEmail=a@example.com", "query=a=b"})
	if err != nil || given["adminEmail"] != "a@example.com" || given["query"] != "a=b" {
		t.Errorf("parseParams() = %v, %v", given, err)
	}

	_, err = parseParams([]string{"hunter2"})
	wantExit(t, err, clierrors.ExitUsage, "Invalid --param")

	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("err = %v repeats what was typed, which can be a secret", err)
	}
}

func TestListingParametersHaveTheTypesTheFormWants(t *testing.T) {
	t.Parallel()

	form := &client.DeployForm{Fields: []client.DeployField{
		field("title", client.FieldSubmitted, true, "string"),
		field("workers", client.FieldSubmitted, true, "integer"),
		field("open", client.FieldSubmitted, false, "boolean"),
		field("note", client.FieldSubmitted, false, []any{"string", "null"}),
		field("model", "CONNECTION", false, nil),
	}}

	got, err := listingParameters(form, map[string]string{
		"title": "5", "workers": "3", "open": "true", "note": "7", "unlisted": "x",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if names := unlisted(form, map[string]string{"zeta": "1", "title": "t", "alpha": "2"}); strings.Join(names, " ") != "alpha zeta" {
		t.Errorf("unlisted() = %v", names)
	}

	sent, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}

	if want := `{"note":"7","open":true,"title":"5","unlisted":"x","workers":3}`; string(sent) != want {
		t.Errorf("sent = %s, want %s", sent, want)
	}

	for name, given := range map[string]map[string]string{
		"not of the type":     {"title": "t", "workers": "many"},
		"not of the type\x00": {"title": "t", "workers": "3 4"},
		"is a connection":     {"title": "t", "workers": "3", "model": "mine"},
	} {
		_, err := listingParameters(form, given, nil)
		wantExit(t, err, clierrors.ExitUsage, strings.TrimSuffix(name, "\x00"))
	}
}

func TestListingParametersAsksForWhatIsRequired(t *testing.T) {
	t.Parallel()

	secret := field("apiKey", client.FieldSubmitted, true, "string")
	secret.Sensitive = true

	form := &client.DeployForm{Fields: []client.DeployField{
		field("title", client.FieldSubmitted, true, "string"),
		secret,
		field("extra", client.FieldSubmitted, false, "string"),
	}}

	_, err := listingParameters(form, nil, nil)
	wantExit(t, err, clierrors.ExitUsage, "needs a value for title, apiKey")

	_, err = listingParameters(form, nil, &fakeAsker{})
	wantExit(t, err, clierrors.ExitUsage, "needs a value for title, apiKey")

	asker := &fakeAsker{answer: "typed"}

	got, err := listingParameters(form, map[string]string{"title": "given"}, asker)
	if err != nil {
		t.Fatal(err)
	}

	if got["title"] != "given" || got["apiKey"] != "typed" || len(got) != 2 {
		t.Errorf("parameters = %v", got)
	}

	if len(asker.asked) != 1 || asker.asked[0] != "password APIKEY" {
		t.Errorf("asked = %v, want only the secret, concealed", asker.asked)
	}
}

func TestCostLines(t *testing.T) {
	t.Parallel()

	cost := &client.ListingCost{
		HourlyRate: "0.072000", EstimatedMonthlyRate: "52.56", Currency: "usd", Complete: true, RateStatus: "FINAL",
		Nodes: []client.NodeCost{{Node: "app"}, {Node: "store", External: true}, {Node: "worker"}},
	}
	listing := &client.Listing{ID: "listing-1"}

	lines := strings.Join(costLines(t.Context(), &fakeCatalog{cost: cost}, listing), "\n")
	if !strings.Contains(lines, "app, worker") || !strings.Contains(lines, "about 52.56 USD a month") {
		t.Errorf("lines = %s", lines)
	}

	cost.Complete = false

	lines = strings.Join(costLines(t.Context(), &fakeCatalog{cost: cost}, listing), "\n")
	if !strings.Contains(lines, "at least 52.56 USD") {
		t.Errorf("lines = %s", lines)
	}

	lines = strings.Join(costLines(t.Context(), &fakeCatalog{err: clierrors.Errorf("down")}, listing), "\n")
	if !strings.Contains(lines, "could not be read") {
		t.Errorf("lines = %s", lines)
	}
}

func TestExecuteDeployOfAListing(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(false, false)
	input := &workflow.DeployInput{Name: "api", Listing: &workflow.ListingInput{ID: "listing-1", Name: "n8n"}}

	if err := executeDeploy(t.Context(), out, settledAPI(), input, watchOptions()); err != nil {
		t.Fatal(err)
	}

	if stdout.String() != "https://api.acme.dev\n" {
		t.Errorf("stdout = %q", stdout.String())
	}

	api := settledAPI()
	api.existing = &client.Deployment{Metadata: client.DeploymentMetadata{ID: "dep-0", Name: "api"}}

	err := executeDeploy(t.Context(), out, api, input, watchOptions())
	wantExit(t, err, clierrors.ExitConflict, `A deployment named "api" exists already`)
}

func TestDeployListingRefusesABadCommandLine(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	for _, args := range [][]string{
		{"deploy", "--listing", "n8n", "--image", "ghcr.io/acme/api:v1"},
		{"deploy", "--listing", "n8n", "--env", "KEY=VALUE"},
		{"deploy", "--listing", "n8n", "--param", "novalue"},
		{"deploy", "--param", "a=b"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}
