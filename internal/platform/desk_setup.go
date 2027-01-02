package platform

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// DeskSetupAPI makes desks and says what they are for.
type DeskSetupAPI interface {
	OpenDesk(ctx context.Context, orgID string, input *client.OpenDeskInput) (*client.Desk, error)
	ChangeDeskDetails(ctx context.Context, orgID, deskID string, revision int, details *client.DeskDetails) (*client.Desk, error)
	ChangeDeskCharter(ctx context.Context, orgID, deskID string, revision int, charter *client.DeskCharter) (*client.Desk, error)
	ChangeDeskChannels(ctx context.Context, orgID, deskID string, revision int, channels []client.DeskChannel) (*client.Desk, error)
	ListMembers(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.Member], error)
}

// DeskChange is what to change of a desk: its details, its charter or its channels. Musher
// changes one of the three at a time. What is nil stays as it is.
type DeskChange struct {
	Name, Purpose, ReportsTo *string
	// Sponsor is a member's email or user id.
	Sponsor *string

	// Charter changes the parts of a charter that it is given.
	Charter  func(*client.DeskCharter)
	Channels *[]client.DeskChannel
}

// CreateDesk makes a desk. Without a sponsor, a member's email or user id, it is the caller.
func (s *Service) CreateDesk(ctx context.Context, handle, sponsor string, details client.DeskDetails) (*client.Desk, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	switch {
	case sponsor != "":
		if details.SponsorID, err = s.member(ctx, sponsor); err != nil {
			return nil, err
		}
	case organization.Membership != nil:
		details.SponsorID = organization.Membership.UserID
	default:
		// An agent that acts as itself is no member, and neither is an API key. Musher refuses
		// only the agent.
		return nil, clierrors.UsageFailure("A member of "+organization.Label()+" has to create the desk, or an API key that a member made",
			"An agent that acts as itself cannot, so ask a member to run this. With an API key, name who answers for the desk with --sponsor and their email")
	}

	desk, err := s.api.OpenDesk(ctx, organization.ID, &client.OpenDeskInput{
		Handle: handle, Name: details.Name, Purpose: details.Purpose, SponsorID: details.SponsorID, ReportsTo: details.ReportsTo,
	})

	switch {
	case err == nil:
		return desk, nil
	case IsNotFound(err):
		return nil, noDesks(err)
	case statusOf(err) == statusConflict && client.ProblemOf(err).Slug() == "resource-conflict":
		return nil, clierrors.Wrap(clierrors.ExitConflict, "Another desk has the handle "+handle+" already, or a closed one had it", err).
			WithHint("Choose another handle. See what exists with 'musher desk list'")
	default:
		return nil, Failure("Could not create the desk", err)
	}
}

// UpdateDesk changes a desk. It reads the desk first, and sends what stays as it was read. A
// desk that somebody else changes between the two is left alone.
func (s *Service) UpdateDesk(ctx context.Context, wanted string, change *DeskChange) (*client.Desk, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	var sponsorID string
	if change.Sponsor != nil {
		if sponsorID, err = s.member(ctx, *change.Sponsor); err != nil {
			return nil, err
		}
	}

	desk, err := s.api.GetDesk(ctx, place.orgID, place.id)
	if err != nil {
		return nil, deskFailure("Could not read the desk", wanted, err)
	}

	switch {
	case change.Charter != nil:
		charter := desk.Charter
		change.Charter(&charter)

		desk, err = s.api.ChangeDeskCharter(ctx, place.orgID, place.id, desk.Revision, &charter)
	case change.Channels != nil:
		desk, err = s.api.ChangeDeskChannels(ctx, place.orgID, place.id, desk.Revision, *change.Channels)
	default:
		details := client.DeskDetails{Name: desk.Name, Purpose: desk.Purpose, SponsorID: desk.SponsorID, ReportsTo: desk.ReportsTo}

		for field, value := range map[*string]*string{&details.Name: change.Name, &details.Purpose: change.Purpose, &details.ReportsTo: change.ReportsTo} {
			if value != nil {
				*field = *value
			}
		}

		if sponsorID != "" {
			details.SponsorID = sponsorID
		}

		desk, err = s.api.ChangeDeskDetails(ctx, place.orgID, place.id, desk.Revision, &details)
	}

	if err != nil {
		return nil, deskChangeFailure(wanted, err)
	}

	return desk, nil
}

func deskChangeFailure(wanted string, err error) error {
	if statusOf(err) == statusConflict {
		switch client.ProblemOf(err).Slug() {
		case "revision-conflict":
			return clierrors.Wrap(clierrors.ExitConflict, "Somebody else changed the desk "+wanted+" just now, so nothing was changed", err).
				WithHint("Look at it with 'musher desk get " + wanted + "', and run this command again")
		case "immutable-state":
			return clierrors.Wrap(clierrors.ExitConflict, "The desk "+wanted+" is closed, and a closed desk takes no changes", err)
		}
	}

	return deskFailure("Could not change the desk", wanted, err)
}

// member is the user id of the member with an email. A user id is used as it is.
func (s *Service) member(ctx context.Context, wanted string) (string, error) {
	wanted = strings.TrimSpace(wanted)
	if _, err := uuid.Parse(wanted); err == nil {
		return wanted, nil
	}

	organization, err := s.Organization(ctx)
	if err != nil {
		return "", err
	}

	members, err := client.Collect(ctx, 0, "", func(ctx context.Context, limit int, cursor string) (*client.Page[client.Member], error) {
		return s.api.ListMembers(ctx, organization.ID, limit, cursor)
	})
	if err != nil {
		return "", Failure("Could not look up the sponsor", err)
	}

	for index := range members.Data {
		if strings.EqualFold(members.Data[index].Email, wanted) {
			return members.Data[index].UserID, nil
		}
	}

	return "", clierrors.New(clierrors.ExitNotFound, "No member of "+organization.Label()+" has the email "+wanted).
		WithHint("The sponsor is a member of the organization, named by their email or user id")
}
