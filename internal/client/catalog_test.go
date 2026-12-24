package client_test

import (
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

func TestReadAListing(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK, `{
		"id": "listing-1", "slug": "n8n", "displayName": "n8n", "itemType": "BLUEPRINT",
		"blueprintId": "bp-1", "blueprintVersion": 3
	}`)

	listing, err := api.GetListingBySlug(t.Context(), "n8n")
	if err != nil {
		t.Fatalf("GetListingBySlug() error = %v", err)
	}

	if seen.path != "/v1/catalog/listings:bySlug" || seen.query != "slug=n8n" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if listing.BlueprintID != "bp-1" || listing.BlueprintVersion != 3 {
		t.Errorf("listing = %+v", listing)
	}
}

func TestReadAComponentListing(t *testing.T) {
	t.Parallel()

	api, _ := recordingMock(t, http.StatusOK,
		`{"id": "listing-2", "itemType": "COMPONENT", "blueprintId": null, "blueprintVersion": null}`)

	listing, err := api.GetListingBySlug(t.Context(), "postgres")
	if err != nil {
		t.Fatalf("GetListingBySlug() error = %v", err)
	}

	if listing.BlueprintID != "" || listing.BlueprintVersion != 0 {
		t.Errorf("listing = %+v, want no blueprint", listing)
	}
}

func TestReadWhatAListingCostsAndAsksFor(t *testing.T) {
	t.Parallel()

	costs, seen := recordingMock(t, http.StatusOK, `{
		"hourlyRate": "0.072000", "estimatedMonthlyRate": "52.56", "currency": "usd",
		"rateStatus": "FINAL", "complete": true,
		"nodes": [{"node": "app", "computeProfile": "general.standard.small", "external": false}]
	}`)

	cost, err := costs.GetListingCost(t.Context(), "listing-1")
	if err != nil {
		t.Fatalf("GetListingCost() error = %v", err)
	}

	if seen.path != "/v1/catalog/listings/listing-1/cost-estimate" || cost.Nodes[0].Node != "app" {
		t.Errorf("path = %s, cost = %+v", seen.path, cost)
	}

	forms, seen := recordingMock(t, http.StatusOK, `{"fields": [
		{"name": "adminEmail", "label": "Admin email", "description": null, "kind": "SUBMITTED",
		 "sensitive": false, "required": true, "schema": {"type": "string"}}
	]}`)

	form, err := forms.GetDeployForm(t.Context(), "bp-1", 3)
	if err != nil {
		t.Fatalf("GetDeployForm() error = %v", err)
	}

	if seen.path != "/v1/blueprints/bp-1/versions/3/deploy-form" || !form.Fields[0].Required {
		t.Errorf("path = %s, form = %+v", seen.path, form)
	}
}

func TestDeployListing(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated, `{"metadata": {"id": "dep-1", "name": "n8n"}}`)

	deployment, err := api.DeployListing(t.Context(), "org-1", client.DeployListingInput{
		ListingID: "listing-1", Name: "n8n", Parameters: map[string]any{"adminEmail": "a@example.com"},
	})
	if err != nil {
		t.Fatalf("DeployListing() error = %v", err)
	}

	if seen.method != http.MethodPost || seen.path != "/v1/organizations/org-1/deployments:cloneFromListing" {
		t.Errorf("request = %s %s", seen.method, seen.path)
	}

	if want := `{"listingId":"listing-1","name":"n8n","parameters":{"adminEmail":"a@example.com"}}`; seen.body != want {
		t.Errorf("body = %s", seen.body)
	}

	if deployment.Metadata.ID != "dep-1" {
		t.Errorf("deployment = %+v", deployment)
	}
}
