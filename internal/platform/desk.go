package platform

import (
	"context"
	"strings"

	"github.com/google/uuid"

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
	ListWork(ctx context.Context, orgID, deskID, phase string, limit int, cursor string) (*client.Page[client.WorkRecord], error)
	TakeWork(ctx context.Context, orgID, deskID string, input client.TakeWorkInput) (*client.WorkRecord, error)
	EndWork(ctx context.Context, orgID, deskID, workID string, input *client.EndWorkInput) (*client.WorkRecord, error)
	GetWork(ctx context.Context, orgID, deskID, workID string) (*client.WorkRecord, error)
	AddWorkCheck(ctx context.Context, orgID, deskID, workID, sentence string) (*client.WorkRecord, error)
	MeetWorkCheck(ctx context.Context, orgID, deskID, workID, checkID string, input client.MeetWorkCheckInput) (*client.WorkRecord, error)
	DropWorkCheck(ctx context.Context, orgID, deskID, workID, checkID, reason string) (*client.WorkRecord, error)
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
		return nil, &clierrors.CLIError{
			Message: "This organization has no desks to show",
			Hint:    "Desks may not be turned on for it yet. Choose another with --org, or with 'musher config set context.organization <handle>'",
			Code:    clierrors.ExitNotFound,
		}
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

// DeskGaps says in plain words what a desk lacks. One this CLI does not know is
// said as the platform names it.
func DeskGaps(missing []string) []string {
	gaps := make([]string, len(missing))

	for index, gap := range missing {
		switch gap {
		case "MISSION":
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

// ListWorkInput selects the work at a desk.
type ListWorkInput struct {
	PageInput

	Desk string
	// Phase is one of the client.Work states. Empty is any.
	Phase string
}

// ListWork lists the work at a desk, in progress first.
func (s *Service) ListWork(ctx context.Context, input ListWorkInput) (*client.Page[client.WorkRecord], error) {
	place, err := s.desk(ctx, input.Desk)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.WorkRecord], error) {
			return s.api.ListWork(ctx, place.orgID, place.id, input.Phase, limit, cursor)
		})
	if err != nil {
		return nil, deskFailure("Could not list the desk's work", place.wanted, err)
	}

	return page, nil
}

// TakeWork records that the caller took a piece of work at a desk they staff.
func (s *Service) TakeWork(
	ctx context.Context, wanted string, input client.TakeWorkInput,
) (*client.WorkRecord, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	record, err := s.api.TakeWork(ctx, place.orgID, place.id, input)

	switch {
	case err == nil:
		return record, nil
	case IsNotFound(err):
		return nil, noStaffing(place.wanted, err)
	default:
		return nil, Failure("Could not take the work", err)
	}
}

// EndWork records how a piece of work the caller took ended.
func (s *Service) EndWork(
	ctx context.Context, wanted, workID string, input *client.EndWorkInput,
) (*client.WorkRecord, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	record, err := s.api.EndWork(ctx, place.orgID, place.id, workID, input)

	switch {
	case err == nil:
		return record, nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: "You took no work with the id " + workID + " at " + place.wanted,
			Hint:    "See the desk's work with 'musher desk work list --desk " + place.wanted + "'",
			Code:    clierrors.ExitNotFound,
			Cause:   err,
		}
	case input.EndsAs == client.WorkDone && client.ProblemOf(err).Slug() == client.SlugResourceConflict:
		return nil, s.notDone(ctx, place, workID, err)
	default:
		return nil, Failure("Could not end the work", err)
	}
}

// notDone says why the platform refused to end work as done: a check is open,
// there is none, or someone else holds it.
func (s *Service) notDone(ctx context.Context, place deskPlace, workID string, cause error) error {
	record, err := s.api.GetWork(ctx, place.orgID, place.id, workID)
	if err != nil {
		return Failure("Could not end the work", cause)
	}

	failure := &clierrors.CLIError{Code: clierrors.ExitConflict, Cause: cause}
	where := " --desk " + place.wanted + " --work " + workID

	if len(record.Checks) == 0 {
		failure.Message = "The work has no check that says when it is done"
		failure.Hint = "Add one with 'musher desk work-check add" + where + " --sentence <what must be true>'"

		return failure
	}

	var open []string

	for index := range record.Checks {
		if check := &record.Checks[index]; check.Status == client.CheckOpen {
			open = append(open, check.Sentence+" ("+check.ID+")")
		}
	}

	if len(open) == 0 {
		return Failure("Could not end the work", cause)
	}

	failure.Message = "The work still has open checks: " + strings.Join(open, "; ")
	failure.Hint = "Say how each is met with 'musher desk work-check meet <check-id>" + where + " --how <how you checked>'"

	return failure
}

// GetWork reads a piece of a desk's work, with its checks.
func (s *Service) GetWork(ctx context.Context, wanted, workID string) (*client.WorkRecord, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	record, err := s.api.GetWork(ctx, place.orgID, place.id, workID)
	if err != nil {
		return nil, workFailure("Could not read the work", place.wanted, workID, err)
	}

	return record, nil
}

// WorkCheckTarget is a check, or the work a new one is for.
type WorkCheckTarget struct {
	Desk, Work, Check string
}

// AddWorkCheck adds a check to work at a desk the caller staffs.
func (s *Service) AddWorkCheck(ctx context.Context, target WorkCheckTarget, sentence string) (*client.WorkCheck, error) {
	place, err := s.desk(ctx, target.Desk)
	if err != nil {
		return nil, err
	}

	record, err := s.api.AddWorkCheck(ctx, place.orgID, place.id, target.Work, sentence)
	if err != nil {
		if s.keepsNoChecks(ctx, place, target.Work, err) {
			return nil, noChecksYet(err)
		}

		return nil, workFailure("Could not add the check", place.wanted, target.Work, err)
	}

	if len(record.Checks) == 0 {
		return nil, clierrors.New(clierrors.ExitGeneral, "The platform did not answer with the new check")
	}

	return &record.Checks[len(record.Checks)-1], nil
}

// MeetWorkCheck says that a check is met, and how that was seen.
func (s *Service) MeetWorkCheck(
	ctx context.Context, target WorkCheckTarget, input client.MeetWorkCheckInput,
) (*client.WorkCheck, error) {
	place, err := s.desk(ctx, target.Desk)
	if err != nil {
		return nil, err
	}

	record, err := s.api.MeetWorkCheck(ctx, place.orgID, place.id, target.Work, target.Check, input)
	if err != nil {
		return nil, checkFailure("Could not meet the check", place.wanted, target, err)
	}

	return changedCheck(record, target.Check)
}

// DropWorkCheck says why a check no longer applies.
func (s *Service) DropWorkCheck(ctx context.Context, target WorkCheckTarget, reason string) (*client.WorkCheck, error) {
	place, err := s.desk(ctx, target.Desk)
	if err != nil {
		return nil, err
	}

	record, err := s.api.DropWorkCheck(ctx, place.orgID, place.id, target.Work, target.Check, reason)
	if err != nil {
		return nil, checkFailure("Could not drop the check", place.wanted, target, err)
	}

	return changedCheck(record, target.Check)
}

// keepsNoChecks says whether a 404 is because the platform is from before checks:
// it reads the work, and names no checks on it.
func (s *Service) keepsNoChecks(ctx context.Context, place deskPlace, workID string, err error) bool {
	if !IsNotFound(err) {
		return false
	}

	record, readErr := s.api.GetWork(ctx, place.orgID, place.id, workID)

	return readErr == nil && record.Checks == nil
}

func noChecksYet(cause error) error {
	return &clierrors.CLIError{
		Message: "This platform does not keep checks on work yet",
		Hint:    "End the work without them: 'musher desk work end <work-id> --desk <desk> --done'",
		Code:    clierrors.ExitNotFound,
		Cause:   cause,
	}
}

func changedCheck(record *client.WorkRecord, checkID string) (*client.WorkCheck, error) {
	for index := range record.Checks {
		if strings.EqualFold(record.Checks[index].ID, checkID) {
			return &record.Checks[index], nil
		}
	}

	return nil, clierrors.New(clierrors.ExitGeneral, "The platform did not answer with the check "+checkID)
}

// workFailure is what an error about one piece of work means. A 404 is the
// work's, or the desk's when the caller does not staff it.
func workFailure(message, wanted, workID string, err error) error {
	if !IsNotFound(err) {
		return Failure(message, err)
	}

	return &clierrors.CLIError{
		Message: "No work with the id " + workID + " at " + wanted + ", or you do not staff that desk",
		Hint:    "See the desk's work with 'musher desk work list --desk " + wanted + "'",
		Code:    clierrors.ExitNotFound,
		Cause:   err,
	}
}

func checkFailure(message, wanted string, target WorkCheckTarget, err error) error {
	if !IsNotFound(err) {
		return Failure(message, err)
	}

	return &clierrors.CLIError{
		Message: "No check with the id " + target.Check + " on that work, or you do not staff " + wanted,
		Hint:    "See its checks with 'musher desk work get " + target.Work + " --desk " + wanted + "'",
		Code:    clierrors.ExitNotFound,
		Cause:   err,
	}
}
