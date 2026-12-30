package worksync

import (
	"context"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// mostNamed is how many items a message names before it counts the rest.
const mostNamed = 10

// consent says what a claim does and asks whether to go on. Once is enough, however
// often the claim has to be tried.
func (s *Syncer) consent(ctx context.Context, known *deskwork.Copy, replaced *client.DeskWriter) error {
	if s.hasConsent {
		return nil
	}

	told, err := s.whatHappens(ctx, known, replaced)
	if err != nil {
		return err
	}

	if err := s.options.Consent(told); err != nil {
		return final(err)
	}

	s.hasConsent = true

	return nil
}

// whatHappens is what a claim does, for whoever decides on it.
func (s *Syncer) whatHappens(ctx context.Context, known *deskwork.Copy, replaced *client.DeskWriter) (string, error) {
	var told []string

	if replaced != nil {
		told = append(told, "Musher takes nothing more from "+platform.WriterText(replaced)+
			". What that list had not sent never gets there")
	}

	if known.Writer == 0 {
		sent, err := s.firstSent(ctx)
		if err != nil {
			return "", err
		}

		told = append(told, sent...)
	} else {
		told = append(told, "Musher gets every change of this machine that it was not sent")
	}

	told = append(told, "From then on nobody can change the worklist on Musher directly, not even with 'musher desk work take' or 'end'")

	if known.Writer == 0 {
		told = append(told, "When Musher has agreed, and not before, the file of the worklists on this machine gets a new version. "+
			"An older musher refuses it from then on, and that cannot be undone. "+
			"So every musher on this machine that uses the worklists has to be this version or a later one")
	}

	return strings.Join(told, ".\n") + ".", nil
}

// firstSent says what a first claim sends of the work that is here already.
func (s *Syncer) firstSent(ctx context.Context) ([]string, error) {
	list, err := s.list.List(ctx, s.place.Handle, 0)
	if err != nil {
		return nil, localFailure(err)
	}

	closing, err := s.openOnlyThere(ctx, list)
	if err != nil {
		return nil, err
	}

	closed := list.Count(deskwork.PhaseClosed)
	open := len(list.Items) - closed

	told := []string{"Musher gets every change of this machine from now on. Everybody who may read the desk sees them"}
	if open > 0 {
		told[0] = "Musher gets the " + wording.Counted(open, "open item", "open items") + " of this machine with their history, " +
			"and every change from now on. Everybody who may read the desk sees them"
	}

	if len(closing) > 0 {
		told = append(told, "These were closed here and are still open on Musher. It gets them too, and closes them, "+
			"unless somebody else has them in progress there: "+refsText(closing))
	}

	if kept := closed - len(closing); kept > 0 {
		told = append(told, "Not sent: "+wording.Counted(kept, "item", "items")+" closed here before now")
	}

	return told, nil
}

// openOnlyThere names the items that were closed here before the first claim, and
// that Musher still has open. deskwork finds them the same way when it settles.
func (s *Syncer) openOnlyThere(ctx context.Context, list *deskwork.Listing) ([]string, error) {
	if list.Count(deskwork.PhaseClosed) == 0 {
		return nil, nil
	}

	theirs, err := s.musher.OpenWork(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	isOpenThere := map[string]bool{}

	for i := range theirs {
		isOpenThere[theirs[i].ID] = true

		if source := theirs[i].Source; source != nil {
			isOpenThere[source.System+"\x00"+source.ExternalID] = true
		}
	}

	var refs []string

	for i := range list.Items {
		item := &list.Items[i]
		if item.IsOpen() {
			continue
		}

		if isOpenThere[item.ID] || item.Source != nil && isOpenThere[item.Source.System+"\x00"+item.Source.ExternalID] {
			refs = append(refs, item.Ref)
		}
	}

	return refs, nil
}

func numberText(number int) string { return "writer " + strconv.Itoa(number) }

func refsText(refs []string) string {
	named := make([]string, min(len(refs), mostNamed))
	for i := range named {
		named[i] = wording.OneLine(refs[i])
	}

	text := strings.Join(named, ", ")
	if more := len(refs) - len(named); more > 0 {
		text += " and " + strconv.Itoa(more) + " more"
	}

	return text
}
