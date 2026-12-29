package worksync

import (
	"context"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// mostSteps is how often one round looks for its place in the log again. Once is
// enough after an answer that was lost, and two processes at once need more.
const mostSteps = 5

// send sends everything Musher lacks, in parts, and at least one request: Musher
// says in the answer what it changed itself.
func (s *Syncer) send(ctx context.Context, outcome *Outcome) error {
	owesOrder := false

	for steps := 0; ; {
		outgoing, next, err := s.nextPart(ctx, owesOrder)
		if err != nil {
			return err
		}

		answer, err := s.musher.Sync(ctx, &next.input)

		if after, isBehind := outOfStep(err); isBehind && steps < mostSteps {
			steps++

			if stepErr := s.catchUp(ctx, outgoing, after); stepErr != nil {
				return stepErr
			}

			continue
		}

		if err != nil {
			return s.sendFailure(ctx, err)
		}

		if settleErr := s.settle(ctx, answer); settleErr != nil {
			return settleErr
		}

		outcome.add(next, answer)

		if sayErr := s.sayRefused(ctx, answer.Results); sayErr != nil {
			return sayErr
		}

		owesOrder = !next.isLast
		isRead := !answer.HasMoreChanges || answer.ChangesCursor == next.input.ChangesCursor

		if next.isLast && isRead {
			return nil
		}
	}
}

// nextPart cuts what is left to send now. A send that changes nothing has the order
// only when an earlier part still owes it.
func (s *Syncer) nextPart(ctx context.Context, owesOrder bool) (*deskwork.Outgoing, *part, error) {
	outgoing, err := s.list.Unsent(ctx, s.place.Handle)
	if err != nil {
		return nil, nil, localFailure(err)
	}

	next, err := cut(outgoing)
	if err != nil {
		return nil, nil, localFailure(err)
	}

	if len(next.input.Lines) == 0 && !owesOrder {
		next.input.Order = nil
	}

	s.sayBefore(outgoing, next)

	return outgoing, next, nil
}

func (o *Outcome) add(sent *part, answer *client.WorklistSync) {
	o.Lines += len(sent.input.Lines)
	o.Items += len(sent.input.WorkItems)
	o.TakenIn += len(answer.Changes)

	for i := range answer.Results {
		if answer.Results[i].Refused != "" {
			o.Refused++
		}
	}
}

// settle writes an answer down. It is not stopped halfway: the answer is here, and
// writing it takes no time.
func (s *Syncer) settle(ctx context.Context, from *client.WorklistSync) error {
	answer, skipped := s.people.answer(from)

	return s.write(ctx, answer, skipped)
}

func (s *Syncer) write(ctx context.Context, answer *deskwork.Answer, skipped []string) error {
	for _, why := range skipped {
		s.options.Say("Skipped an item of Musher's that this list cannot hold: " + wording.OneLine(why))
	}

	return localFailure(s.list.Settle(context.WithoutCancel(ctx), s.place.Handle, answer))
}

// catchUp goes on from the line that Musher applied last, when that is not the one
// this list knew of: an answer was lost, or another process sent something.
func (s *Syncer) catchUp(ctx context.Context, outgoing *deskwork.Outgoing, after *client.SentLine) error {
	known := &outgoing.Copy

	missed, err := s.missed(ctx, outgoing, after, known.Writer)
	if err != nil {
		return err
	}

	if missed != nil {
		if settleErr := s.settle(ctx, missed); settleErr != nil {
			return settleErr
		}

		return s.sayRefused(ctx, missed.Results)
	}

	return s.write(ctx, &deskwork.Answer{Writer: known.Writer, Applied: markOf(after), Cursor: known.Cursor}, nil)
}

// missed asks again for the answer to the send that ended with a line. Musher gives
// it to whoever sends that line as the last one, and applies nothing. Without it the
// list would never learn which items were refused, or under which names Musher has
// them. It is nil when the line is not one that is left to send.
func (s *Syncer) missed(
	ctx context.Context, outgoing *deskwork.Outgoing, last *client.SentLine, number int,
) (*client.WorklistSync, error) {
	if last == nil {
		return nil, nil //nolint:nilnil // nothing was applied, so nothing was missed
	}

	known := &outgoing.Copy

	for i := range outgoing.Lines {
		if line := &outgoing.Lines[i]; line.Sequence != last.Sequence || line.ID != last.OperationID {
			continue
		}

		answer, err := s.musher.Sync(ctx, &client.SyncWorklistInput{
			Number: number, ListID: known.ListID, After: sentLine(known.Applied),
			Lines: []client.SentWorkLine{wireLine(&outgoing.Lines[i])}, Limit: outgoing.Limit, ChangesCursor: known.Cursor,
		})
		if err != nil {
			return nil, s.sendFailure(ctx, err)
		}

		return answer, nil
	}

	return nil, nil //nolint:nilnil // it is in this list and not to be sent, or not in it at all
}

func (s *Syncer) sayBefore(outgoing *deskwork.Outgoing, next *part) {
	for _, item := range next.cleaned {
		s.options.Say(item.Item.Ref + " has control characters, which Musher refuses, in its " +
			strings.Join(item.Cleaned, ", ") + ". The copy there gets a mark in their place, and the list here keeps them")
	}

	if open := len(outgoing.Order); open > client.MaxSentOrder && !s.saidOrder {
		s.saidOrder = true
		s.options.Say(strconv.Itoa(open) + " items are open, and Musher takes the order of at most " +
			strconv.Itoa(client.MaxSentOrder) + ". Its copy has them in another order until there are fewer")
	}
}

// sayRefused names the items that were not applied, as they are called here.
func (s *Syncer) sayRefused(ctx context.Context, results []client.SentItemResult) error {
	var refs map[string]string

	for i := range results {
		result := &results[i]
		if result.Refused == "" {
			continue
		}

		if refs == nil {
			state, err := s.list.CopyState(ctx, s.place.Handle)
			if err != nil {
				return localFailure(err)
			}

			refs = map[string]string{}

			for j := range state.Items {
				refs[state.Items[j].IDThere()] = state.Items[j].Ref
			}
		}

		s.options.Say(refs[result.ItemID] + " was not applied: " + whyRefused(deskwork.Reason(result.Refused), result.Detail))
	}

	return nil
}

func whyRefused(reason deskwork.Reason, detail string) string {
	switch reason {
	case deskwork.ReasonClosed:
		return "it is closed on Musher, so it is closed here now. Reopen it to go on with it"
	case deskwork.ReasonSourceTaken:
		return "Musher has closed work from the same source, so it is closed here now. Reopen it to go on with it"
	case deskwork.ReasonHeldByAnother:
		return "somebody else has it in progress on Musher. It stays as it is here, and goes with its next change"
	case deskwork.ReasonChangedThere:
		return "Musher had changed it, and this list was not told yet. It stays as it is here, and goes with its next change"
	default:
		text := "Musher said " + wording.OneLine(string(reason))
		if detail != "" {
			text += " (" + wording.OneLine(detail) + ")"
		}

		return text + ". It stays as it is here, and goes with its next change"
	}
}
