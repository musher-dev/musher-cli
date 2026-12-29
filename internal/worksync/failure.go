package worksync

import (
	"context"
	"errors"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// finalError is trouble that trying again cannot end. A person has to decide.
type finalError struct{ cause error }

func (e *finalError) Error() string { return e.cause.Error() }
func (e *finalError) Unwrap() error { return e.cause }

func final(cause error) error { return &finalError{cause: cause} }

// isFinal reports whether a sync has to stop for an error.
func isFinal(err error) bool {
	var stopping *finalError

	return errors.As(err, &stopping)
}

// localFailure is trouble with the list on this machine. A refusal of the list's own
// stays the same however often it is asked.
func localFailure(err error) error {
	var refusal *deskwork.RefusalError

	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		return final(&clierrors.CLIError{Message: refusal.Message, Hint: refusal.Next, Code: clierrors.ExitConflict})
	default:
		return clierrors.Wrap(clierrors.ExitGeneral, "Cannot use the worklist on this machine", err)
	}
}

// outOfStep reads from an error the line Musher applied last, which may be none.
func outOfStep(err error) (after *client.SentLine, isBehind bool) {
	problem := client.ProblemOf(err)
	if problem.Slug() != client.SlugWorklistOutOfStep {
		return nil, false
	}

	line := &client.SentLine{}
	if !problem.ExtensionInto("after", line) {
		return nil, true
	}

	return line, true
}

// sendFailure says why this list is no longer the desk's, if that is what happened.
func (s *Syncer) sendFailure(ctx context.Context, err error) error {
	problem := client.ProblemOf(err)
	if problem.Slug() != client.SlugDeskWriterEnded {
		return err
	}

	return final(s.ended(ctx, problem.ExtensionString("endedBecause"), err))
}

// ended says why the writer this list was has ended. The exit code tells whoever
// starts this command that starting it again is no use.
func (s *Syncer) ended(ctx context.Context, because string, cause error) error {
	desk := s.place.Handle
	again := ". Then claim the worklist again with 'musher desk work sync --desk " + desk + " --yes'"
	failure := &clierrors.CLIError{Code: clierrors.ExitSuperseded, Cause: cause}

	switch because {
	case client.WriterTakenOver:
		failure.Message = "Another list has taken over the worklist of " + desk
		failure.Hint = "Take it back only if this list is the right one"

		if writer, err := s.musher.Writer(ctx); err == nil && writer != nil {
			failure.Message += ": it is kept by " + platform.WriterText(writer)
			failure.Hint += ", with '" + takeOverCommand(desk, writer) + "'"
		}
	case client.WriterStaffingEnded:
		failure.Message = "Your staffing of " + desk + " has ended, so Musher takes no more of this list"
		failure.Hint = "Staff the desk with 'musher desk staff " + desk + "'" + again
	case client.WriterDeskClosed:
		failure.Message = "The desk " + desk + " was closed, so Musher takes no more of this list"
		failure.Hint = "See what it holds with 'musher desk work list --desk " + desk + "'"
	case client.WriterReleased:
		failure.Message = "The worklist of " + desk + " was released, so it is changed on Musher directly now"
		failure.Hint = "Ask whoever released it" + again
	default:
		failure.Message = "This list no longer keeps the worklist of " + desk + ": " + wording.OneLine(because)
		failure.Hint = "Find out why" + again
	}

	failure.Message += ". " + s.keptHere(ctx)

	return failure
}

// keptHere says that no work was lost.
func (s *Syncer) keptHere(ctx context.Context) string {
	state, err := s.list.CopyState(context.WithoutCancel(ctx), s.place.Handle)
	if err != nil || state.Unsent == 0 {
		return "The list on this machine stays as it is"
	}

	return "The list on this machine stays as it is, with " +
		wording.Counted(state.Unsent, "change", "changes") + " that Musher was not sent"
}

func takeOverCommand(desk string, writer *client.DeskWriter) string {
	return "musher desk work sync --desk " + desk + " --take-over " + strconv.Itoa(writer.Number)
}

// hasWriter refuses to claim what somebody else keeps.
func hasWriter(desk string, writer *client.DeskWriter, code int, cause error) error {
	return final(&clierrors.CLIError{
		Message: "The worklist of " + desk + " is kept by " + platform.WriterText(writer),
		Hint: "If that list is gone or out of use, take over from it with '" + takeOverCommand(desk, writer) +
			"'. Musher then takes nothing more from it",
		Code:      code,
		ErrorCode: "ERR-API-DESK-HAS-WRITER",
		Cause:     cause,
	})
}
