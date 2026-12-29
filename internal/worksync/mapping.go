package worksync

import (
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// people names those whom Musher knows by an ID only.
type people struct {
	// self is who this list's writer is on Musher.
	self client.DeskHolder
	// name is what the agent's own session goes by unless it says otherwise.
	name string
}

// holder is who has an item. Another holder never goes by the name in their own
// list: it can be this agent's too, which would then think that it has the item.
func (p *people) holder(item *client.CopiedWorkItem) *deskwork.Party {
	switch {
	case item.Holder == nil:
		return nil
	case *item.Holder != p.self:
		return &deskwork.Party{Name: platform.HolderText(item.Holder)}
	case item.HeldAs != "":
		return &deskwork.Party{Name: item.HeldAs}
	default:
		return &deskwork.Party{Name: p.name}
	}
}

func (p *people) adder(item *client.CopiedWorkItem) deskwork.Actor {
	actor := deskwork.Actor{Name: item.AddedByName, Role: deskwork.Role(item.AddedAs)}

	switch {
	case actor.Name != "":
	case item.AddedBy == p.self:
		actor.Name = p.name
	default:
		actor.Name = platform.HolderText(&item.AddedBy)
	}

	return actor
}

// item is an item of Musher's as the list here has one.
func (p *people) item(from *client.CopiedWorkItem) deskwork.Item {
	item := deskwork.Item{
		ID: from.ID, Ref: from.Ref, Title: from.Title, Summary: from.Summary, Phase: deskwork.Phase(from.Phase),
		Outcome: deskwork.Outcome(from.Outcome), Result: from.Result, Standing: from.Standing, Notes: from.Notes,
		Holder: p.holder(from), AddedBy: p.adder(from), AddedAt: from.AddedAt.UTC(), UpdatedAt: from.UpdatedAt.UTC(),
		ShapedAt: moment(from.ShapedAt), StartedAt: moment(from.StartedAt), ClosedAt: moment(from.ClosedAt),
		Generation: from.Generation,
	}

	if from.Delegate != "" {
		item.Delegate = &deskwork.Party{Name: from.Delegate}
	}

	if source := from.Source; source != nil {
		item.Source = &deskwork.Source{
			System: source.System, ExternalID: source.ExternalID, Title: source.Title, Link: source.Link,
			Priority: deskwork.Priority(source.Priority), State: deskwork.SourceState(source.State), ReadAt: source.ReadAt.UTC(),
		}
	}

	for _, link := range from.Links {
		item.Links = append(item.Links, deskwork.Link{Label: link.Label, Link: link.Link})
	}

	for i := range from.Checks {
		check := &from.Checks[i]
		item.Checks = append(item.Checks, deskwork.Check{
			ID: check.ID, Sentence: check.Sentence, State: deskwork.CheckState(check.State),
			Evidence: check.Evidence, EvidenceLink: check.EvidenceLink, Reason: check.Reason,
		})
	}

	for i := range from.Blocks {
		block := &from.Blocks[i]
		item.Blocks = append(item.Blocks, deskwork.Block{
			ID: block.ID, Reason: deskwork.BlockReason(block.Reason), Note: block.Note, Link: block.Link,
			Item: block.Item, Since: block.Since.UTC(),
		})
	}

	return item
}

func moment(at client.APITime) *time.Time {
	if at.IsZero() {
		return nil
	}

	utc := at.UTC()

	return &utc
}

// items are those of Musher's that the list here can hold. What it cannot hold is
// skipped and named, so that one item stops no other.
func (p *people) items(from []client.CopiedWorkItem) (items []deskwork.Item, skipped []string) {
	for i := range from {
		item := p.item(&from[i])

		if err := deskwork.CheckTheirs(&item); err != nil {
			skipped = append(skipped, err.Error())

			continue
		}

		items = append(items, item)
	}

	return items, skipped
}

func markOf(line *client.SentLine) *deskwork.Mark {
	if line == nil {
		return nil
	}

	return &deskwork.Mark{Sequence: line.Sequence, OperationID: line.OperationID}
}

func sentLine(mark *deskwork.Mark) *client.SentLine {
	if mark == nil {
		return nil
	}

	return &client.SentLine{Sequence: mark.Sequence, OperationID: mark.OperationID}
}

// answer is what Musher said to a send, as the list here writes it down.
func (p *people) answer(from *client.WorklistSync) (answer *deskwork.Answer, skipped []string) {
	answer = &deskwork.Answer{Writer: from.Number, Applied: markOf(from.Applied), Cursor: from.ChangesCursor}

	for i := range from.Results {
		result := &from.Results[i]
		settled := deskwork.ItemAnswer{
			ItemID: result.ItemID, ID: result.ID, Ref: result.Ref, Refused: deskwork.Reason(result.Refused), Detail: result.Detail,
		}

		if result.Generation != nil {
			settled.Generation = *result.Generation
		}

		if result.Current != nil {
			current, unread := p.items([]client.CopiedWorkItem{*result.Current})
			skipped = slices.Concat(skipped, unread)

			if len(current) == 1 {
				settled.Current = &current[0]
			}
		}

		answer.Results = append(answer.Results, settled)
	}

	changes, unread := p.items(from.Changes)
	answer.Changes = changes

	return answer, slices.Concat(skipped, unread)
}

func wireLine(line *deskwork.Line) client.SentWorkLine {
	return client.SentWorkLine{
		Sequence: line.Sequence, ID: line.ID, ItemID: line.ItemID, Ref: line.Ref, Generation: line.Generation,
		Action: line.Action, Arguments: line.Arguments,
		Actor: client.WorkActor{Name: line.Actor.Name, Role: string(line.Actor.Role)}, At: client.APITime{Time: line.At},
	}
}

// wireItem is an item as the specification writes one, which is how Musher reads
// it. The store keeps it in that shape already.
func wireItem(item *deskwork.OutgoingItem) client.SentWorkItem {
	return client.SentWorkItem{Item: &item.Item, Reopens: item.Reopens}
}
