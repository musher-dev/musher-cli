package platform

import (
	"context"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// CatalogAPI reads the catalog: the apps anybody can deploy, and the components
// anybody can build with.
type CatalogAPI interface {
	ListListings(ctx context.Context, filter client.ListingFilter, limit int, cursor string) (*client.Page[client.Listing], error)
	GetListing(ctx context.Context, listingID string) (*client.Listing, error)
	GetListingBySlug(ctx context.Context, slug string) (*client.Listing, error)
	GetListingCost(ctx context.Context, listingID string) (*client.ListingCost, error)
	GetDeployForm(ctx context.Context, blueprintID string, revision int) (*client.DeployForm, error)
}

// ListListingsInput selects listings of the catalog.
type ListListingsInput struct {
	PageInput

	// Search looks in the names and summaries.
	Search string
	// Category is one of [client.ListingCategories].
	Category string
	// Components lists the parts to build with, and not the apps.
	Components bool
}

// ListListings lists the catalog.
func (s *Service) ListListings(ctx context.Context, input ListListingsInput) (*client.Page[client.Listing], error) {
	filter := client.ListingFilter{Search: input.Search, Category: input.Category, ItemType: client.ListingBlueprint}
	if input.Components {
		filter.ItemType = client.ListingComponent
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Listing], error) {
			return s.api.ListListings(ctx, filter, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the catalog", err)
	}

	return page, nil
}

// GetListing finds a listing by its slug or ID.
func (s *Service) GetListing(ctx context.Context, wanted string) (*client.Listing, error) {
	read := s.api.GetListingBySlug
	if IsID(wanted) {
		read = s.api.GetListing
	}

	listing, err := read(ctx, strings.ToLower(wanted))

	switch {
	case err == nil:
		return listing, nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: "The catalog has no listing " + wanted,
			Hint:    "Look for it with 'musher listing list --search " + wanted + "'",
			Code:    clierrors.ExitNotFound,
		}
	default:
		return nil, Failure("Could not read the listing "+wanted, err)
	}
}

// ListingDetails is a listing with what deploying it takes.
type ListingDetails struct {
	*client.Listing

	// Cost is nil when there is no estimate: a component has none, and an app's can
	// be out of reach.
	Cost *client.ListingCost `json:"cost"`
	// Values are what deploying it asks for. A component has none.
	Values []client.DeployField `json:"values"`
}

// DescribeListing reads a listing, what it costs and what it asks for.
func (s *Service) DescribeListing(ctx context.Context, wanted string) (*ListingDetails, error) {
	listing, err := s.GetListing(ctx, wanted)
	if err != nil {
		return nil, err
	}

	details := &ListingDetails{Listing: listing, Values: []client.DeployField{}}
	if !isApp(listing) {
		return details, nil
	}

	form, err := s.BlueprintForm(ctx, listing.BlueprintID, listing.BlueprintVersion, listing.DisplayName)
	if err != nil {
		return nil, err
	}

	details.Values = append(details.Values, form.Fields...)
	details.Cost = s.ListingCost(ctx, listing)

	return details, nil
}

// ListingCost estimates what an app of the catalog costs, or returns nil: not
// knowing it stops nobody from reading about the app or deploying it.
func (s *Service) ListingCost(ctx context.Context, listing *client.Listing) *client.ListingCost {
	cost, err := s.api.GetListingCost(ctx, listing.ID)
	if err != nil {
		return nil
	}

	return cost
}

// DeployableListing finds a listing that is an app.
func (s *Service) DeployableListing(ctx context.Context, wanted string) (*client.Listing, error) {
	listing, err := s.GetListing(ctx, wanted)
	if err != nil {
		return nil, err
	}

	if !isApp(listing) {
		return nil, misuse(listing.DisplayName+" is a component, not an app, so it does not deploy by itself",
			"Copy it with 'musher component create "+listing.Slug+" --listing "+listing.Slug+"' to use it in a blueprint of your own")
	}

	return listing, nil
}

func isApp(listing *client.Listing) bool {
	return listing.ItemType == client.ListingBlueprint && listing.BlueprintID != ""
}

// misuse is the failure of a request that can never work as it is.
func misuse(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitUsage}
}
