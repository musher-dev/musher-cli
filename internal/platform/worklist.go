package platform

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// The states of a WorkRecord. One that is not open yet has the phase of its item,
// client.WorkBacklog or client.WorkReady.
const (
	WorkInProgress = client.WorkInProgress
	WorkDone       = "DONE"
	WorkUnfinished = "UNFINISHED"
)

// Why work ended unfinished. The worklist has an outcome for each but blocked,
// which it keeps as NOT_PLANNED with blockedPrefix before the result.
const (
	UnfinishedBlocked    = "BLOCKED"
	UnfinishedHandedBack = "HANDED_BACK"
	UnfinishedDropped    = "DROPPED"
	// UnfinishedDuplicate is only read. No command ends work as one.
	UnfinishedDuplicate = "DUPLICATE"
)

const (
	// blockedPrefix is how platform-api marked the blocked work it copied into
	// worklists, so that old and new read the same.
	blockedPrefix = "Ended blocked."
	// noResult is the result of work that ended as done without a summary. The
	// platform needs one unless a check was met.
	noResult = "Done. No summary was given."
	// workLinkLabel tells the link of where the work lives from those to its
	// results. platform-api gave it to the work it copied too.
	workLinkLabel = "Where the work lives"
	// resultLabel marks a link that `end` added, which is never where the work lives.
	resultLabel = "Result"
	// notedLink starts a line of the notes with a link that platform-api copied and a
	// worklist does not take, because it is not https.
	notedLink = "Link: "

	maxWorkResult = 2000
	maxWorkLinks  = 20

	// keyLife is longer than the platform remembers an Idempotency-Key, which is 24
	// hours.
	keyLife = 48 * time.Hour
)

// WorkRecord is a work item in the words of `musher desk work`, which are older than
// the worklist. Scripts read them.
type WorkRecord struct {
	ID string `json:"id"`
	// Ref is its short name on the worklist.
	Ref    string `json:"ref"`
	DeskID string `json:"deskId"`
	Title  string `json:"title"`
	// WorkLink is where the work lives.
	WorkLink         string `json:"workLink"`
	Phase            string `json:"phase"`
	UnfinishedReason string `json:"unfinishedReason,omitempty"`
	// Outcome is how it ended, as the worklist says it.
	Outcome string `json:"outcome,omitempty"`
	// Summary is what came of it.
	Summary     string                 `json:"summary,omitempty"`
	ResultLinks []string               `json:"resultLinks"`
	Checks      []client.WorkItemCheck `json:"checks"`
	Holder      *client.DeskHolder     `json:"holder,omitempty"`
	TakenAt     client.APITime         `json:"takenAt,omitzero"`
	EndedAt     client.APITime         `json:"endedAt,omitzero"`
}

// WorkRecordOf reads an item as a record.
func WorkRecordOf(item *client.WorkItem) *WorkRecord {
	record := &WorkRecord{
		ID: item.ID, Ref: item.Ref, DeskID: item.DeskID, Title: item.Title,
		Phase: item.Phase, Outcome: item.Outcome, Summary: item.Result, ResultLinks: []string{},
		Checks: item.Checks, Holder: item.Holder, TakenAt: item.StartedAt, EndedAt: item.ClosedAt,
	}

	if record.Checks == nil {
		record.Checks = []client.WorkItemCheck{}
	}

	var lives int

	record.WorkLink, lives = whereItLives(item)

	for index := range item.Links {
		if index != lives {
			record.ResultLinks = append(record.ResultLinks, item.Links[index].Link)
		}
	}

	if item.Phase != client.WorkClosed {
		return record
	}

	record.Phase = WorkUnfinished

	switch item.Outcome {
	case client.OutcomeCompleted:
		record.Phase = WorkDone
	case client.OutcomeHandedOff:
		record.UnfinishedReason = UnfinishedHandedBack
	case client.OutcomeDuplicate:
		record.UnfinishedReason = UnfinishedDuplicate
	default:
		record.UnfinishedReason = UnfinishedDropped

		if said, blocked := strings.CutPrefix(item.Result, blockedPrefix); blocked {
			record.UnfinishedReason, record.Summary = UnfinishedBlocked, strings.TrimSpace(said)
		}
	}

	return record
}

// whereItLives is the link of where the work lives, and its place in the item's links,
// or -1 when it is not one of them.
func whereItLives(item *client.WorkItem) (link string, index int) {
	withLabel := func(label string) int {
		return slices.IndexFunc(item.Links, func(link client.WorkItemLink) bool { return link.Label == label })
	}

	if index = withLabel(workLinkLabel); index >= 0 {
		return item.Links[index].Link, index
	}

	if item.Source != nil && item.Source.Link != "" {
		return item.Source.Link, -1
	}

	// platform-api noted a copied record's work link before the links of its results.
	for line := range strings.Lines(item.Notes) {
		if noted, ok := strings.CutPrefix(line, notedLink); ok {
			return strings.TrimSpace(noted), -1
		}
	}

	index = slices.IndexFunc(item.Links, func(link client.WorkItemLink) bool { return link.Label != resultLabel })
	if index < 0 {
		return "", -1
	}

	return item.Links[index].Link, index
}

// ListWorkInput selects the work at a desk.
type ListWorkInput struct {
	PageInput

	Desk string
	// Phase is a state of a WorkRecord. Empty is any but client.WorkBacklog and
	// client.WorkReady.
	Phase string
}

// selects reports whether the list has the record. Work that nobody took is there only
// when its phase is asked for: a record was always of work somebody took, and scripts
// read when.
func (i *ListWorkInput) selects(record *WorkRecord) bool {
	switch record.Phase {
	case client.WorkBacklog, client.WorkReady:
		return i.Phase == record.Phase
	default:
		return (i.Phase == "" || i.Phase == record.Phase) && !record.TakenAt.IsZero()
	}
}

// ListWork lists the work somebody took at a desk: what is in progress in the
// worklist's order, then what has ended, the last ended first. With the phase, it lists
// what nobody holds.
func (s *Service) ListWork(ctx context.Context, input ListWorkInput) (*client.Page[WorkRecord], error) {
	place, err := s.desk(ctx, input.Desk)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[WorkRecord], error) {
			return s.selectWork(ctx, place, &input, limit, cursor)
		})
	if err == nil {
		return page, nil
	}

	err = s.worklistFailure(ctx, place, "Could not list the desk's work", err)
	if errors.Is(err, errBeforeWorklists) {
		return s.listRecords(ctx, place, input)
	}

	return nil, err
}

// selectWork reads one page of the worklist and keeps the records the input selects,
// at most limit of them. The API filters by a phase of its own only.
func (s *Service) selectWork(
	ctx context.Context, place deskPlace, input *ListWorkInput, limit int, cursor string,
) (*client.Page[WorkRecord], error) {
	phase, size := input.Phase, limit

	switch phase {
	case WorkDone, WorkUnfinished:
		phase, size = client.WorkClosed, client.MaxPageSize
	case "":
		size = client.MaxPageSize
	}

	for {
		items, err := s.api.ListWorkItems(ctx, place.orgID, place.id, phase, size, cursor)
		if err != nil {
			return nil, err //nolint:wrapcheck // ListWork says it, for every page
		}

		records := &client.Page[WorkRecord]{Meta: items.Meta}
		cut := 0

		for index := range items.Data {
			record := WorkRecordOf(&items.Data[index])
			if !input.selects(record) {
				continue
			}

			if len(records.Data) == limit {
				cut = index

				break
			}

			records.Data = append(records.Data, *record)
		}

		if cut == 0 || cut >= size {
			return records, nil
		}

		// The page has more than there is room for, and its cursor would skip them. One
		// that ends before the first of those has the right cursor.
		size = cut
	}
}

// GetWork reads one piece of a desk's work, by its id or its ref.
func (s *Service) GetWork(ctx context.Context, wanted, work string) (*client.WorkItem, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	return s.workItem(ctx, place, work)
}

// workItem finds an item by its ref, which the API takes, or by its id, which is
// looked for on the list.
func (s *Service) workItem(ctx context.Context, place deskPlace, work string) (*client.WorkItem, error) {
	const message = "Could not read the work"

	if !IsID(work) {
		item, err := s.api.GetWorkItem(ctx, place.orgID, place.id, work)
		if err == nil {
			return item, nil
		}

		if !IsNotFound(err) {
			return nil, Failure(message, err)
		}

		// The desk, the worklist or the item is missing. Only the last one leaves a
		// list to read.
		if _, listErr := s.api.ListWorkItems(ctx, place.orgID, place.id, "", 1, ""); listErr != nil {
			return nil, s.worklistFailure(ctx, place, message, listErr)
		}

		return nil, noSuchWork(place, work)
	}

	for page, err := range s.worklist(ctx, place) {
		if err != nil {
			return nil, s.worklistFailure(ctx, place, message, err)
		}

		for index := range page.Data {
			if strings.EqualFold(page.Data[index].ID, work) {
				return &page.Data[index], nil
			}
		}
	}

	return nil, noSuchWork(place, work)
}

// worklist pages through all of a desk's items.
func (s *Service) worklist(ctx context.Context, place deskPlace) func(func(*client.Page[client.WorkItem], error) bool) {
	return client.Pages(ctx, 0, "",
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.WorkItem], error) {
			return s.api.ListWorkItems(ctx, place.orgID, place.id, "", limit, cursor)
		})
}

// TakeWorkInput names a piece of work and where it lives.
type TakeWorkInput struct {
	Title    string
	WorkLink string
}

// names reports whether an item is the work that the input names.
func (i TakeWorkInput) names(item *client.WorkItem) bool {
	if item.Title != i.Title {
		return false
	}

	return (item.Source != nil && item.Source.Link == i.WorkLink) ||
		slices.ContainsFunc(item.Links, func(link client.WorkItemLink) bool { return link.Link == i.WorkLink })
}

// TakeWork takes a piece of work at a desk the caller staffs, and puts it on the
// worklist first when no open item has this title and link.
//
// Run again after an answer that was lost, it finds the item the first run added,
// and takes it or finds it taken. So it needs nothing kept on this machine.
func (s *Service) TakeWork(ctx context.Context, wanted string, input TakeWorkInput) (*WorkRecord, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	input.Title, input.WorkLink = strings.TrimSpace(input.Title), strings.TrimSpace(input.WorkLink)

	open, ended, err := s.sameWork(ctx, place, input)
	if errors.Is(err, errBeforeWorklists) {
		return s.takeRecord(ctx, place, input)
	}

	if err != nil {
		return nil, err
	}

	if len(open) == 0 {
		added, addErr := s.api.AddWorkItem(ctx, place.orgID, place.id, takeKey(place, input, ended), client.AddWorkItemInput{
			Title: input.Title, Links: []client.WorkItemLink{{Link: input.WorkLink, Label: workLinkLabel}},
		})
		if addErr != nil {
			return nil, takeFailure(place, addErr)
		}

		open = []string{added.Ref}
	}

	var last string

	for _, last = range open {
		var item *client.WorkItem

		item, err = s.api.TakeWorkItem(ctx, place.orgID, place.id, last)
		if err == nil {
			return WorkRecordOf(item), nil
		}

		if refusalOf(err) != client.RefusalAlreadyTaken {
			break
		}
	}

	return nil, listedFailure(place, last, err)
}

// sameWork finds the refs of the open items that are the work already, and the id
// of the last one that ended, if the platform may still remember the key it was
// added with.
func (s *Service) sameWork(
	ctx context.Context, place deskPlace, input TakeWorkInput,
) (open []string, ended string, err error) {
	for page, err := range s.worklist(ctx, place) {
		if err != nil {
			return nil, "", s.worklistFailure(ctx, place, "Could not read the desk's work, so nothing was taken", err)
		}

		for index := range page.Data {
			item := &page.Data[index]
			isClosed := item.Phase == client.WorkClosed

			switch {
			case isClosed && time.Since(item.ClosedAt.Time) > keyLife:
				// The rest ended earlier still.
				return open, "", nil
			case !input.names(item):
			case isClosed:
				return open, item.ID, nil
			default:
				open = append(open, item.Ref)
			}
		}
	}

	return open, "", nil
}

// takeKey is the Idempotency-Key of adding a piece of work: the same for the same
// command, until the work it added has ended. After that the same title and link are
// new work.
func takeKey(place deskPlace, input TakeWorkInput, ended string) string {
	named := strings.Join([]string{"musher desk work take", place.orgID, place.id, input.Title, input.WorkLink, ended}, "\x00")

	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(named)).String()
}

// listedFailure is why an item that is on the worklist could not be taken.
func listedFailure(place deskPlace, ref string, err error) error {
	var statusErr *client.HTTPStatusError

	switch {
	case refusalOf(err) == client.RefusalWrongPhase:
		return workConflict("The work "+ref+" with this title and link has already ended",
			"If this is new work, take it with another title")
	case IsNotFound(err), WriterOf(err) != nil, refusalOf(err) == client.RefusalAlreadyTaken, !errors.As(err, &statusErr):
		return takeFailure(place, err)
	}

	failure := Failure("The work is on the worklist as "+ref+", but you could not take it", err)

	var cliErr *clierrors.CLIError
	if errors.As(failure, &cliErr) {
		return cliErr.WithHint(after(cliErr.Hint, "It is safe to run the same command again: it finds this item and adds no other"))
	}

	return failure
}

func takeFailure(place deskPlace, err error) error {
	var statusErr *client.HTTPStatusError

	switch {
	case IsNotFound(err):
		return noStaffing(place.wanted, err)
	case refusalOf(err) == client.RefusalAlreadyTaken:
		return &clierrors.CLIError{
			Message: "Someone else at " + place.wanted + " holds this work",
			Hint:    "See who with 'musher desk work list --desk " + place.wanted + " --json'",
			Code:    clierrors.ExitConflict,
			Cause:   err,
		}
	case errors.As(err, &statusErr):
		return Failure("Could not take the work", err)
	default:
		return &clierrors.CLIError{
			Message: "Could not take the work, or its answer was lost",
			Hint:    "Run the same command again. It does not take the work twice",
			Code:    transportCode(err),
			Cause:   err,
		}
	}
}

// EndWorkInput says how a piece of work ended.
type EndWorkInput struct {
	// EndsAs is WorkDone or WorkUnfinished.
	EndsAs string
	// UnfinishedReason is UnfinishedBlocked, UnfinishedHandedBack or
	// UnfinishedDropped.
	UnfinishedReason string
	Summary          string
	ResultLinks      []string
}

// closing is the input as the worklist takes it.
func (i *EndWorkInput) closing() client.CloseWorkItemInput {
	closing := client.CloseWorkItemInput{Outcome: client.OutcomeNotPlanned, Result: strings.TrimSpace(i.Summary)}

	switch {
	case i.EndsAs == WorkDone:
		closing.Outcome = client.OutcomeCompleted
	case i.UnfinishedReason == UnfinishedHandedBack:
		closing.Outcome = client.OutcomeHandedOff
	case i.UnfinishedReason == UnfinishedBlocked:
		closing.Result = strings.TrimSpace(blockedPrefix + " " + closing.Result)
	}

	return closing
}

// Validate refuses a summary that the worklist has no room for.
func (i *EndWorkInput) Validate() error {
	over := utf8.RuneCountInString(i.closing().Result) - maxWorkResult
	if over <= 0 {
		return nil
	}

	return &clierrors.CLIError{
		Message: "The summary is " + strconv.Itoa(over) + " characters too long",
		Hint:    "Keep it to " + strconv.Itoa(utf8.RuneCountInString(strings.TrimSpace(i.Summary))-over) + " characters",
		Code:    clierrors.ExitUsage,
	}
}

// EndWork says how a piece of work the caller holds ended. Ending it again the same
// way changes nothing.
func (s *Service) EndWork(ctx context.Context, wanted, work string, input *EndWorkInput) (*WorkRecord, error) {
	if err := input.Validate(); err != nil {
		return nil, err
	}

	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	item, err := s.workItem(ctx, place, work)
	if errors.Is(err, errBeforeWorklists) {
		return s.endRecord(ctx, place, work, input)
	}

	if err != nil {
		return nil, err
	}

	closing := input.closing()

	isMet := slices.ContainsFunc(item.Checks, func(check client.WorkItemCheck) bool { return check.State == client.CheckMet })
	if closing.Outcome == client.OutcomeCompleted && closing.Result == "" && !isMet {
		closing.Result = noResult
	}

	links := withLinks(item.Links, input.ResultLinks)

	switch {
	case item.Phase == client.WorkClosed:
		if item.Outcome == closing.Outcome && item.Result == closing.Result && len(links) == len(item.Links) {
			return WorkRecordOf(item), nil
		}

		return nil, workConflict("The work has already ended, and cannot be ended again or changed",
			"See how with 'musher desk work get "+work+" --desk "+place.wanted+"'")
	case item.Phase != client.WorkInProgress:
		return nil, nobodyHolds(place, item)
	case closing.Outcome == client.OutcomeCompleted && len(openChecks(item)) > 0:
		return nil, checksOpen(item, nil)
	case len(links) > maxWorkLinks:
		return nil, &clierrors.CLIError{
			Message: "The work would have " + strconv.Itoa(len(links)) + " links, and it can have " + strconv.Itoa(maxWorkLinks),
			Hint:    "Give fewer with --result, or name the others in --summary",
			Code:    clierrors.ExitUsage,
		}
	}

	if err = s.addResultLinks(ctx, place, item, links); err != nil {
		return nil, endFailure(place, item, work, err)
	}

	closed, err := s.api.CloseWorkItem(ctx, place.orgID, place.id, item.Ref, closing)
	if err != nil {
		return nil, endFailure(place, item, work, err)
	}

	return WorkRecordOf(closed), nil
}

// nobodyHolds refuses to end an item that is not taken, and says how to take it. The
// CLI finds an item to take by its link, which has to be https.
func nobodyHolds(place deskPlace, item *client.WorkItem) error {
	hint := "This CLI cannot take it either, because it has no https link. Whoever looks after the worklist has to give it one"

	link, _ := whereItLives(item)
	if strings.HasPrefix(link, "https://") {
		hint = "Take it first, with the title and link it has: 'musher desk work take --desk " + place.wanted + " --title … --link …'"
	}

	return workConflict("Nobody holds this work, so there is nothing to end", hint)
}

// addResultLinks gives the item its links, if they are more than it has. Everybody
// at a desk may write to an item, so it asks first whether the caller holds this
// one: taking it answers that, and changes nothing for its holder.
func (s *Service) addResultLinks(
	ctx context.Context, place deskPlace, item *client.WorkItem, links []client.WorkItemLink,
) error {
	if len(links) == len(item.Links) {
		return nil
	}

	if _, err := s.api.TakeWorkItem(ctx, place.orgID, place.id, item.Ref); err != nil {
		return err //nolint:wrapcheck // endFailure says what it means
	}

	_, err := s.api.SetWorkItemLinks(ctx, place.orgID, place.id, item.Ref, links)

	return err //nolint:wrapcheck // endFailure says what it means
}

// withLinks adds the links that an item does not have yet.
func withLinks(has []client.WorkItemLink, more []string) []client.WorkItemLink {
	links := slices.Clone(has)

	for _, added := range more {
		added = strings.TrimSpace(added)
		if !slices.ContainsFunc(links, func(link client.WorkItemLink) bool { return link.Link == added }) {
			links = append(links, client.WorkItemLink{Link: added, Label: resultLabel})
		}
	}

	return links
}

// refusalOf says why a worklist refused an action, or "" for any other error.
func refusalOf(err error) string {
	problem := client.ProblemOf(err)
	if problem.Slug() != client.SlugWorkItemRefused {
		return ""
	}

	return problem.ExtensionString(client.ExtRefusal)
}

func endFailure(place deskPlace, item *client.WorkItem, work string, err error) error {
	if IsNotFound(err) {
		return noStaffing(place.wanted, err)
	}

	switch refusalOf(err) {
	case client.RefusalNotHolder, client.RefusalAlreadyTaken:
		return &clierrors.CLIError{
			Message: "You do not hold the work " + work + ", so you cannot end it",
			Hint:    "Only its holder can, signed in as they were when they took it. Check who you are with 'musher auth status'",
			Code:    clierrors.ExitConflict,
			Cause:   err,
		}
	case client.RefusalChecksOpen:
		return checksOpen(item, err)
	default:
		return Failure("Could not end the work", err)
	}
}

func openChecks(item *client.WorkItem) []string {
	var open []string

	for index := range item.Checks {
		if item.Checks[index].State == client.CheckOpen {
			open = append(open, item.Checks[index].Sentence)
		}
	}

	return open
}

func checksOpen(item *client.WorkItem, cause error) error {
	message := "The work is not done: it still has open checks"
	if open := openChecks(item); len(open) > 0 {
		message += ": " + strings.Join(open, "; ")
	}

	return &clierrors.CLIError{
		Message: message,
		Hint:    "Each has to be met or dropped first, which this CLI cannot do yet. End it with --unfinished if it stays as it is",
		Code:    clierrors.ExitConflict,
		Cause:   cause,
	}
}

func workConflict(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitConflict}
}

func noSuchWork(place deskPlace, work string) error {
	return &clierrors.CLIError{
		Message: "No work with the id " + work + " at " + place.wanted,
		Hint:    "See the desk's work with 'musher desk work list --desk " + place.wanted + "'",
		Code:    clierrors.ExitNotFound,
	}
}

// worklistFailure is what an error of reading a worklist means. A 404 has three
// causes, and other routes tell them apart: this platform is older than worklists,
// desks are switched off, or there is no such desk.
func (s *Service) worklistFailure(ctx context.Context, place deskPlace, message string, err error) error {
	if !IsNotFound(err) {
		return Failure(message, err)
	}

	_, recordsErr := s.api.ListWorkRecords(ctx, place.orgID, place.id, "", 1, "")
	if recordsErr == nil {
		return &clierrors.CLIError{
			Message: "This Musher does not have worklists yet",
			Hint:    "It needs platform API 52.0.0 or later. 'musher desk work list', 'take' and 'end' work without it",
			Code:    clierrors.ExitNotFound,
			Cause:   errBeforeWorklists,
		}
	}

	// Any answer but a 404 says nothing of the desk, and may be gone the next time.
	if !IsNotFound(recordsErr) {
		return Failure(message, recordsErr)
	}

	switch _, listErr := s.api.ListDesks(ctx, place.orgID, 1, ""); {
	case IsNotFound(listErr):
		return noDesks(err)
	case listErr != nil:
		return Failure(message, listErr)
	default:
		return noSuchDesk(place.wanted)
	}
}
