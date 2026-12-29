package platform

import (
	"context"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// DeskWriterAPI is for whoever keeps a desk's worklist itself, and sends it.
type DeskWriterAPI interface {
	ListCopiedWork(ctx context.Context, orgID, deskID string, limit int, cursor string) (*client.CopiedWorklist, error)
	GetCopiedWork(ctx context.Context, orgID, deskID, ref string) (*client.CopiedWorkItem, error)
	ClaimWorklist(ctx context.Context, orgID, deskID string, input client.ClaimWorklistInput) (*client.WorklistClaim, error)
	SyncWorklist(ctx context.Context, orgID, deskID string, input *client.SyncWorklistInput) (*client.WorklistSync, error)
}

// DeskCopy is the copy Musher keeps of one desk's worklist.
type DeskCopy struct {
	OrganizationID, DeskID string
	// Handle is the desk's, by which a machine names its own list.
	Handle string

	api API
}

// DeskCopy finds the copy of a desk's worklist.
func (s *Service) DeskCopy(ctx context.Context, wanted string) (*DeskCopy, error) {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil, err
	}

	desk, err := s.api.GetDesk(ctx, place.orgID, place.id)
	if err != nil {
		return nil, deskFailure("Could not read the desk", place.wanted, err)
	}

	return &DeskCopy{OrganizationID: place.orgID, DeskID: desk.ID, Handle: desk.Handle, api: s.api}, nil
}

// Writer is who keeps the worklist, or nil while it is written on Musher.
func (c *DeskCopy) Writer(ctx context.Context) (*client.DeskWriter, error) {
	page, err := c.api.ListCopiedWork(ctx, c.OrganizationID, c.DeskID, 1, "")
	if err != nil {
		return nil, Failure("Could not read the desk's worklist on Musher", err)
	}

	return page.Writer, nil
}

// OpenWork lists every open item of the copy, in order.
func (c *DeskCopy) OpenWork(ctx context.Context) ([]client.CopiedWorkItem, error) {
	var open []client.CopiedWorkItem

	pages := client.Pages(ctx, 0, "",
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.CopiedWorkItem], error) {
			list, err := c.api.ListCopiedWork(ctx, c.OrganizationID, c.DeskID, limit, cursor)
			if err != nil {
				return nil, err //nolint:wrapcheck // the loop below says what failed
			}

			return &list.Page, nil
		})

	for page, err := range pages {
		if err != nil {
			return nil, Failure("Could not read the desk's worklist on Musher", err)
		}

		for i := range page.Data {
			// The closed ones come last.
			if page.Data[i].Phase == client.WorkClosed {
				return open, nil
			}

			open = append(open, page.Data[i])
		}
	}

	return open, nil
}

// Work is one item of the copy, or nil when it has none with the ref.
func (c *DeskCopy) Work(ctx context.Context, ref string) (*client.CopiedWorkItem, error) {
	item, err := c.api.GetCopiedWork(ctx, c.OrganizationID, c.DeskID, ref)

	switch {
	case err == nil:
		return item, nil
	case IsNotFound(err):
		return nil, nil //nolint:nilnil // there is no such item
	default:
		return nil, Failure("Could not read the work "+ref+" on Musher", err)
	}
}

// Claim makes the caller's list the writer.
func (c *DeskCopy) Claim(ctx context.Context, input client.ClaimWorklistInput) (*client.WorklistClaim, error) {
	claim, err := c.api.ClaimWorklist(ctx, c.OrganizationID, c.DeskID, input)
	if err == nil {
		return claim, nil
	}

	failure := Failure("Musher did not let this machine claim the worklist of "+c.Handle, err)

	var cliErr *clierrors.CLIError
	if !clierrors.As(failure, &cliErr) {
		return nil, failure
	}

	switch cliErr.Code {
	case clierrors.ExitNotFound:
		cliErr.Hint = "Staff the desk with 'musher desk staff " + c.Handle +
			"'. If you do already, claiming a worklist is not turned on for this organization yet"
	case clierrors.ExitPermission:
		cliErr.Hint = "Ask somebody who may staff the desk to release its worklist, or to end the other staffing"
	default:
	}

	return nil, cliErr
}

// Sync sends the next part of the caller's list.
func (c *DeskCopy) Sync(ctx context.Context, input *client.SyncWorklistInput) (*client.WorklistSync, error) {
	answer, err := c.api.SyncWorklist(ctx, c.OrganizationID, c.DeskID, input)
	if err != nil {
		return nil, Failure("Musher did not take the work of "+c.Handle, err)
	}

	return answer, nil
}

// WriterOf is the writer that an error names, or nil when that is not why it
// failed.
func WriterOf(err error) *client.DeskWriter {
	problem := client.ProblemOf(err)
	if problem.Slug() != client.SlugDeskHasWriter {
		return nil
	}

	writer := &client.DeskWriter{}
	problem.ExtensionInto("writer", writer)

	return writer
}

// WriterText says who a writer is.
func WriterText(writer *client.DeskWriter) string {
	text := HolderText(&writer.Holder) + ", writer " + strconv.Itoa(writer.Number)

	if writer.LastSyncedAt.IsZero() {
		return text + ", which has not synced yet"
	}

	return text + ", last synced " + wording.FormatTimestamp(writer.LastSyncedAt.Time)
}

// HolderText names a member or an agent, of whom Musher gives only the ID.
func HolderText(holder *client.DeskHolder) string {
	return wording.OneLine(wording.PlainWord(holder.Kind) + " " + holder.ID)
}

// writerFailure is what a direct change meets at a desk whose worklist is kept
// elsewhere.
func writerFailure(message string, writer *client.DeskWriter, err error) error {
	return &clierrors.CLIError{
		Message: message + ": the worklist is kept by " + WriterText(writer) + ", and Musher takes no direct change of it",
		Hint: "Whoever keeps it changes it with the tools of 'musher mcp serve' on that machine, " +
			"and 'musher desk work sync' sends the change",
		Code:      clierrors.ExitConflict,
		ErrorCode: "ERR-API-DESK-HAS-WRITER",
		Cause:     err,
	}
}
