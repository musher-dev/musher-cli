package platform

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// DeskAPI reads desks, staffs them and records the work done there.
type DeskAPI interface {
	ListDesks(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.DeskSummary], error)
	GetDesk(ctx context.Context, orgID, deskID string) (*client.Desk, error)
	StaffDesk(ctx context.Context, orgID, deskID, doneThrough string) (*client.Staffing, error)
	ListOwnStaffings(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.Staffing], error)
	EndStaffing(ctx context.Context, orgID, deskID, staffingID string) (*client.Staffing, error)
	ReadHeldDesk(ctx context.Context, orgID, deskID string) (*client.HeldDesk, error)
	ListWorkItems(ctx context.Context, orgID, deskID, phase string, limit int, cursor string) (*client.Page[client.WorkItem], error)
	GetWorkItem(ctx context.Context, orgID, deskID, ref string) (*client.WorkItem, error)
	AddWorkItem(ctx context.Context, orgID, deskID, key string, input client.AddWorkItemInput) (*client.WorkItem, error)
	TakeWorkItem(ctx context.Context, orgID, deskID, ref string) (*client.WorkItem, error)
	SetWorkItemLinks(ctx context.Context, orgID, deskID, ref string, links []client.WorkItemLink) (*client.WorkItem, error)
	ListWorkRecords(ctx context.Context, orgID, deskID, phase string, limit int, cursor string) (*client.Page[client.WorkRecord], error)
	TakeWorkRecord(ctx context.Context, orgID, deskID string, input client.TakeWorkRecordInput) (*client.WorkRecord, error)
	EndWorkRecord(ctx context.Context, orgID, deskID, recordID string, input *client.EndWorkRecordInput) (*client.WorkRecord, error)
	CloseWorkItem(ctx context.Context, orgID, deskID, ref string, input client.CloseWorkItemInput) (*client.WorkItem, error)
}

// DeskStaffing is the caller's staffing of a desk.
type DeskStaffing struct {
	*client.Staffing

	// Desk is the desk as it was asked for.
	Desk string `json:"-"`
	// Already says that the caller staffed it before, so nothing changed.
	Already bool `json:"-"`
}

// ListDesks lists the organization's desks.
func (s *Service) ListDesks(ctx context.Context, input PageInput) (*client.Page[client.DeskSummary], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.DeskSummary], error) {
			return s.api.ListDesks(ctx, organization.ID, limit, cursor)
		})

	switch {
	case err == nil:
		return page, nil
	case IsNotFound(err):
		return nil, noDesks(nil)
	default:
		return nil, Failure("Could not list desks", err)
	}
}

// deskPlace is a desk to act on.
type deskPlace struct {
	orgID, id string
	// wanted is the desk as the caller named it.
	wanted string
}

// desk finds a desk by ID, handle or name. An ID is used as it is.
func (s *Service) desk(ctx context.Context, wanted string) (deskPlace, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return deskPlace{}, err
	}

	wanted = strings.TrimSpace(wanted)
	place := deskPlace{orgID: organization.ID, id: wanted, wanted: wanted}

	if _, parseErr := uuid.Parse(wanted); parseErr == nil {
		return place, nil
	}

	desks, err := s.ListDesks(ctx, PageInput{})
	if err != nil {
		return deskPlace{}, err
	}

	found, err := lookup("desk", wanted, desks.Data, func(item *client.DeskSummary) named {
		return named{id: item.ID, names: []string{item.Handle, item.Name}}
	})
	if err != nil {
		return deskPlace{}, err
	}

	if found == nil {
		return deskPlace{}, noSuchDesk(wanted)
	}

	place.id = found.ID

	return place, nil
}

// noDesks is what a 404 of every desk route means: desks are switched off for the
// organization.
func noDesks(cause error) error {
	return &clierrors.CLIError{
		Message: "This organization has no desks to show",
		Hint: "Desks may not be turned on for it, or are off for a moment while Musher is updated. Choose another organization with --org, " +
			buildinfo.ByEdition("or with 'musher config set context.organization <handle>'", "or with MUSHER_ORG"),
		Code:  clierrors.ExitNotFound,
		Cause: cause,
	}
}

func noSuchDesk(wanted string) error {
	return &clierrors.CLIError{
		Message: "No desk with the handle, name or id " + wanted,
		Hint:    "See what exists with 'musher desk list'",
		Code:    clierrors.ExitNotFound,
	}
}

func noStaffing(wanted string, cause error) error {
	return &clierrors.CLIError{
		Message: "You do not staff the desk " + wanted,
		Hint:    "Staff it with 'musher desk staff " + wanted + "'",
		Code:    clierrors.ExitNotFound,
		Cause:   cause,
	}
}

// deskFailure is what an error of a route under a desk means. A 404 is the desk's.
func deskFailure(message, wanted string, err error) error {
	if IsNotFound(err) {
		return noSuchDesk(wanted)
	}

	return Failure(message, err)
}

// GetDesk reads a desk: its charter, its channels and what its staff must reach.
func (s *Service) GetDesk(ctx context.Context, wanted string) (*client.Desk, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	desk, err := s.api.GetDesk(ctx, place.orgID, place.id)
	if err != nil {
		return nil, deskFailure("Could not read the desk", wanted, err)
	}

	return desk, nil
}

// StaffDesk staffs a desk as the caller. Staffing one the caller staffs already
// changes nothing, and answers with the staffing that stands.
func (s *Service) StaffDesk(ctx context.Context, wanted, doneThrough string) (*DeskStaffing, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	staffing, err := s.api.StaffDesk(ctx, place.orgID, place.id, strings.TrimSpace(doneThrough))
	if err == nil {
		return &DeskStaffing{Staffing: staffing, Desk: place.wanted}, nil
	}

	switch client.ProblemOf(err).Slug() {
	case client.SlugResourceConflict:
		// The API answers 409 to someone who staffs the desk already, which is
		// what they asked for.
		standing, standingErr := s.ownStaffing(ctx, place)
		if standingErr != nil {
			return nil, standingErr
		}

		return &DeskStaffing{Staffing: standing, Desk: place.wanted, Already: true}, nil
	case client.SlugDeskNotReady:
		return nil, s.deskNotReady(ctx, place, err)
	default:
		return nil, deskFailure("Could not staff the desk", place.wanted, err)
	}
}

// deskNotReady says what a desk lacks before anyone can staff it, and where to
// give it. Confirming what staff can reach is a person's to do, in the Console.
func (s *Service) deskNotReady(ctx context.Context, place deskPlace, cause error) error {
	failure := &clierrors.CLIError{
		Message: "The desk " + place.wanted + " is not ready to staff",
		Hint:    "Finish setting it up in the Console, under Desks",
		Code:    clierrors.ExitConflict,
		Cause:   cause,
	}

	desk, err := s.api.GetDesk(ctx, place.orgID, place.id)
	if err != nil || len(desk.Readiness.Missing) == 0 {
		return failure
	}

	failure.Message += ": " + strings.Join(DeskGaps(desk.Readiness.Missing), ", and ")
	failure.Cause = nil

	if desk.ConsoleURL != "" {
		failure.Hint = "Finish setting it up at " + desk.ConsoleURL
	}

	return failure
}

// DeskLacksMission is what the platform calls a charter without its first part.
const DeskLacksMission = "MISSION"

// DeskGaps says in plain words what a desk lacks. One this CLI does not know is
// said as the platform names it.
func DeskGaps(missing []string) []string {
	gaps := make([]string, len(missing))

	for index, gap := range missing {
		switch gap {
		case DeskLacksMission:
			gaps[index] = "it does not say why the work matters"
		case "ACCESS_REQUIREMENTS":
			gaps[index] = "a person has yet to confirm what its staff must be able to reach"
		default:
			gaps[index] = "it lacks " + strings.ToLower(strings.ReplaceAll(gap, "_", " "))
		}
	}

	return gaps
}

// ownStaffing is the caller's active staffing of the desk.
func (s *Service) ownStaffing(ctx context.Context, place deskPlace) (*client.Staffing, error) {
	mine := client.Pages(ctx, 0, "",
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Staffing], error) {
			return s.api.ListOwnStaffings(ctx, place.orgID, limit, cursor)
		})

	for page, err := range mine {
		if err != nil {
			return nil, Failure("Could not read which desks you staff", err)
		}

		for index := range page.Data {
			if page.Data[index].DeskID == place.id {
				return &page.Data[index], nil
			}
		}
	}

	return nil, noStaffing(place.wanted, nil)
}

// AgentsDesks reads the desks that the agent signed in here staffs, each written out for
// it. There are none for a person's credential, whose desks are not an agent's, nor where
// desks are turned off.
func (s *Service) AgentsDesks(ctx context.Context) ([]client.HeldDesk, error) {
	const unread = "Could not read which desk the agent staffs on Musher"

	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	mine := client.Pages(ctx, 0, "",
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Staffing], error) {
			return s.api.ListOwnStaffings(ctx, organization.ID, limit, cursor)
		})

	var desks []client.HeldDesk

	for page, err := range mine {
		if IsNotFound(err) {
			return nil, nil
		}

		if err != nil {
			return nil, Failure(unread, err)
		}

		for index := range page.Data {
			if page.Data[index].AgentID == "" {
				continue
			}

			// One that is not found was read a moment ago, so this is trouble and not the
			// absence of a desk.
			desk, err := s.api.ReadHeldDesk(ctx, organization.ID, page.Data[index].DeskID)
			if err != nil {
				return nil, Failure(unread, err)
			}

			desks = append(desks, *desk)
		}
	}

	return desks, nil
}

// LeaveDesk ends the caller's staffing of a desk.
func (s *Service) LeaveDesk(ctx context.Context, wanted string) (*DeskStaffing, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	staffing, err := s.ownStaffing(ctx, place)
	if err != nil {
		return nil, err
	}

	ended, err := s.api.EndStaffing(ctx, place.orgID, place.id, staffing.ID)
	if err != nil {
		return nil, Failure("Could not leave the desk", err)
	}

	return &DeskStaffing{Staffing: ended, Desk: place.wanted}, nil
}
