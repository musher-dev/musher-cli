package client_test

import (
	"context"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

// TestDiscoverRequests: each call of the catalog and the library sends the method,
// the path and the body the platform documents.
func TestDiscoverRequests(t *testing.T) {
	t.Parallel()

	blueprints, components := client.BlueprintLibrary, client.ComponentLibrary

	wantRequests(t, []requestCase{
		{"GET /v1/catalog/listings?category=DATABASES&cursor=c&item_type=BLUEPRINT&limit=5", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListListings(ctx, client.ListingFilter{ItemType: client.ListingBlueprint, Category: "DATABASES"}, 5, "c"))
		}},
		{"GET /v1/catalog/listings:search?limit=5&q=post+gres", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListListings(ctx, client.ListingFilter{Search: "post gres"}, 5, ""))
		}},
		{"GET /v1/catalog/listings/l", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetListing(ctx, "l"))
		}},
		{"GET /v1/organizations/o/blueprints?limit=5&search=shop", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListLibrary(ctx, blueprints, "o", client.LibraryFilter{Search: "shop"}, 5, ""))
		}},
		{"GET /v1/organizations/o/components?slug=web", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListLibrary(ctx, components, "o", client.LibraryFilter{Slug: "web"}, 0, ""))
		}},
		{"GET /v1/components/x", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetLibraryItem(ctx, components, "x"))
		}},
		{"PATCH /v1/blueprints/x", `{"slug": "store"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.RenameLibraryItem(ctx, blueprints, "x", "store"))
		}},
		{"DELETE /v1/blueprints/x", "", func(ctx context.Context, c *client.Client) error {
			return c.DeleteLibraryItem(ctx, blueprints, "x")
		}},
		{"POST /v1/organizations/o/components:cloneFromListing", `{"listingId": "l", "slug": "web"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.CloneComponent(ctx, "o", "l", "web"))
		}},
		{"POST /v1/organizations/o/blueprints:cloneFromListing", `{"listingId": "l", "slug": "shop"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.CloneBlueprint(ctx, "o", "l", "shop"))
		}},
		{"GET /v1/blueprints/x/versions?cursor=c&limit=5", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListLibraryVersions(ctx, blueprints, "x", 5, "c"))
		}},
		{"POST /v1/components/x/versions/3:withdraw", `{"reason": "Broken"}`, func(ctx context.Context, c *client.Client) error {
			return c.WithdrawLibraryVersion(ctx, components, "x", 3, "Broken")
		}},
		{"GET /v1/blueprints/x/versions/3/usage", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetBlueprintUsage(ctx, "x", 3))
		}},
		{"GET /v1/components/x/versions/3/usage", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetComponentUsage(ctx, "x", 3))
		}},
	})
}
