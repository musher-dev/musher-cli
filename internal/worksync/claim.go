package worksync

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// start makes sure that this list keeps the desk's worklist on Musher. It claims it
// only where nobody does, or where this list does already. For anything else the
// options have to name the writer that is replaced.
func (s *Syncer) start(ctx context.Context, outcome *Outcome) error {
	place, err := s.musher.Place(ctx)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	s.place = place

	state, err := s.list.CopyState(ctx, place.Handle)
	if err != nil {
		return localFailure(err)
	}

	writer, err := s.musher.Writer(ctx)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	known := state.Copy
	if known == nil {
		if known, err = s.list.Connection(ctx, place.Handle, place.Address); err != nil {
			return localFailure(err)
		}
	}

	if known == nil {
		known = &deskwork.Copy{}
	}

	switch {
	case writer == nil:
		err = s.claimFree(ctx, known, outcome)
	case known.Writer != 0 && known.Writer == writer.Number:
		s.people = people{self: writer.Holder, name: place.Handle}

		// Connect refuses a list of the same handle that is another desk's.
		_, err = s.list.Connect(ctx, place.Handle, place.Address)
		err = localFailure(err)
	default:
		err = s.claimKept(ctx, known, writer, outcome)
	}

	s.isWriter = err == nil

	return err
}

// claimFree claims a worklist that nobody keeps.
func (s *Syncer) claimFree(ctx context.Context, known *deskwork.Copy, outcome *Outcome) error {
	// It was this list's before. Musher says why it ended, and claiming it again by
	// itself could undo what somebody meant.
	if known.Writer != 0 && !s.options.MayAsk && !s.hasConsent {
		_, err := s.musher.Sync(ctx, &client.SyncWorklistInput{Number: known.Writer, ListID: known.ListID, After: sentLine(known.Applied)})
		if err == nil {
			return clierrors.New(clierrors.ExitConflict, "Musher gave two answers about who keeps the worklist")
		}

		return s.sendFailure(ctx, err)
	}

	if err := s.consent(ctx, known, nil); err != nil {
		return err
	}

	return s.claim(ctx, 0, outcome)
}

// claimKept claims a worklist that has a writer. That can be this list, when it was
// stopped before it could write down the answer to its claim.
func (s *Syncer) claimKept(ctx context.Context, known *deskwork.Copy, writer *client.DeskWriter, outcome *Outcome) error {
	if known.ListID != "" {
		if err := s.claim(ctx, 0, outcome); platform.WriterOf(err) == nil {
			return err
		}
	}

	if s.options.TakeOver != writer.Number {
		code := clierrors.ExitConflict
		if known.Writer != 0 {
			code = clierrors.ExitSuperseded // it was this list's before
		}

		return hasWriter(s.place.Handle, writer, code, nil)
	}

	if err := s.consent(ctx, known, writer); err != nil {
		return err
	}

	err := s.claim(ctx, writer.Number, outcome)
	if now := platform.WriterOf(err); now != nil {
		return hasWriter(s.place.Handle, now, clierrors.ExitConflict, err)
	}

	return err
}

// claim asks for a number, and takes in what is on Musher before anything is sent.
// All of it is one change of the list, so that a claim that was not written down to
// the end is made again, by the ID that Connect noted before. That change also makes
// the file one that an older musher refuses. Nothing before it does, because Musher
// can still refuse.
func (s *Syncer) claim(ctx context.Context, takeOverFrom int, outcome *Outcome) error {
	known, err := s.list.Connect(ctx, s.place.Handle, s.place.Address)
	if err != nil {
		return localFailure(err)
	}

	claim, changes, err := s.askForNumber(ctx, known, takeOverFrom)
	if err != nil {
		return err
	}

	writer, err := s.musher.Writer(ctx)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	if writer == nil || writer.Number != claim.Number {
		return clierrors.New(clierrors.ExitConflict, "Somebody changed who keeps the worklist while it was being claimed").
			WithHint("Run the same command again to see who does")
	}

	s.people = people{self: writer.Holder, name: s.place.Handle}

	if claim.Number == known.Writer {
		return nil
	}

	theirs, err := s.theirs(ctx)
	if err != nil {
		return err
	}

	items, skipped := s.people.items(append(changes, theirs...))
	answer := &deskwork.Answer{
		ListID: known.ListID, Writer: claim.Number, Applied: markOf(claim.After), Cursor: claim.ChangesCursor, Changes: items,
	}

	if known.Writer != 0 {
		late, more, lateErr := s.late(ctx, claim)
		if lateErr != nil {
			return lateErr
		}

		answer.Results, skipped = late, append(skipped, more...)
	}

	before, err := s.list.CopyState(ctx, s.place.Handle)
	if err != nil {
		return localFailure(err)
	}

	if err := s.write(ctx, answer, skipped); err != nil {
		return err
	}

	outcome.TakenIn += len(items)

	s.sayClaimed(claim)

	return s.sayMarked(ctx, before)
}

// sayMarked names the items whose change a claim did not keep, because the item was
// closed on Musher in the meantime.
func (s *Syncer) sayMarked(ctx context.Context, before *deskwork.CopyState) error {
	after, err := s.list.CopyState(ctx, s.place.Handle)
	if err != nil {
		return localFailure(err)
	}

	known := map[string]int64{}

	for i := range before.Items {
		if mark := before.Items[i].NotApplied; mark != nil {
			known[before.Items[i].ID] = mark.Sequence
		}
	}

	for i := range after.Items {
		item := &after.Items[i]
		if item.NotApplied != nil && item.NotApplied.Sequence != known[item.ID] {
			s.options.Say(item.Ref + " was not applied: " + whyRefused(item.NotApplied.Reason, item.NotApplied.Detail))
		}
	}

	return nil
}

// late has what became of the last send under the number before, when its answer
// never came.
func (s *Syncer) late(ctx context.Context, claim *client.WorklistClaim) (results []deskwork.ItemAnswer, skipped []string, err error) {
	outgoing, err := s.list.Unsent(ctx, s.place.Handle)
	if err != nil {
		return nil, nil, localFailure(err)
	}

	missed, err := s.missed(ctx, outgoing, claim.After, claim.Number)
	if err != nil || missed == nil {
		return nil, nil, err
	}

	answer, skipped := s.people.answer(missed)

	return answer.Results, skipped, nil
}

// askForNumber claims, and reads every change that comes with it.
func (s *Syncer) askForNumber(
	ctx context.Context, known *deskwork.Copy, takeOverFrom int,
) (claim *client.WorklistClaim, changes []client.CopiedWorkItem, err error) {
	input := client.ClaimWorklistInput{ListID: known.ListID, TakeOverFrom: takeOverFrom, ChangesCursor: known.Cursor}

	for {
		claim, err = s.musher.Claim(ctx, input)
		if err != nil {
			// Whoever may not claim it now may not in a minute either.
			if codeOf(err) == clierrors.ExitPermission {
				err = final(err)
			}

			return nil, nil, err
		}

		changes = append(changes, claim.Changes...)

		if !claim.HasMoreChanges || claim.ChangesCursor == input.ChangesCursor {
			return claim, changes, nil
		}

		input.TakeOverFrom, input.ChangesCursor = 0, claim.ChangesCursor
	}
}

// theirs lists what is open on Musher, and what this list knows to be there and is
// not open any more: whoever kept the worklist in between may have closed it.
func (s *Syncer) theirs(ctx context.Context) ([]client.CopiedWorkItem, error) {
	theirs, err := s.musher.OpenWork(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	isListed := map[string]bool{}
	for i := range theirs {
		isListed[theirs[i].ID] = true
	}

	state, err := s.list.CopyState(ctx, s.place.Handle)
	if err != nil {
		return nil, localFailure(err)
	}

	for i := range state.Items {
		known := &state.Items[i]
		if known.Generation == 0 || known.ClosedAfter != nil || isListed[known.IDThere()] {
			continue
		}

		item, err := s.musher.Work(ctx, known.RefThere())
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what failed
		}

		if item != nil && item.ID == known.IDThere() {
			theirs = append(theirs, *item)
		}
	}

	return theirs, nil
}

func (s *Syncer) sayClaimed(claim *client.WorklistClaim) {
	s.options.Say("This machine keeps the worklist of " + s.place.Handle + " now, as " + numberText(claim.Number))

	if len(claim.HeldByOthers) > 0 {
		s.options.Say("Somebody else has these in progress on Musher, and they stay theirs: " + refsText(claim.HeldByOthers))
	}
}
