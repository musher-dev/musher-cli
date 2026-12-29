// Package worksync keeps Musher's copy of a desk's worklist up to date.
//
// The list on this machine is the worklist, and internal/deskwork has its rules. This
// package claims the desk, cuts what was not sent into requests, and has the list
// write down each answer before the next request. So a process that is stopped at any
// point, or two at once, only send something again that Musher knows already.
package worksync

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// Place is the desk on Musher whose copy is kept.
type Place struct {
	deskwork.Address

	// Handle names the desk, and the list here.
	Handle string
}

// Musher has the copy. platform.DeskCopy is one.
type Musher interface {
	Place(ctx context.Context) (Place, error)
	// Writer is nil while nobody keeps the worklist elsewhere.
	Writer(ctx context.Context) (*client.DeskWriter, error)
	OpenWork(ctx context.Context) ([]client.CopiedWorkItem, error)
	// Work is nil when there is no such item.
	Work(ctx context.Context, ref string) (*client.CopiedWorkItem, error)
	Claim(ctx context.Context, input client.ClaimWorklistInput) (*client.WorklistClaim, error)
	Sync(ctx context.Context, input *client.SyncWorklistInput) (*client.WorklistSync, error)
}

// Options says what a sync may do, and whom it tells.
type Options struct {
	// TakeOver is the number of the writer that may be replaced, or 0.
	TakeOver int
	// Consent asks whether to claim, once it was told what that does. An error
	// means no.
	Consent func(told string) error
	// MayAsk is false when nobody can answer Consent and no flag did.
	MayAsk bool
	// Say tells what happened, one line at a time.
	Say func(line string)
}

// Syncer syncs one desk's worklist.
type Syncer struct {
	list    *deskwork.Service
	musher  Musher
	options Options

	place  Place
	people people
	// isWriter says that Musher knows this list as the desk's writer. It is asked
	// once, when a process starts.
	isWriter, hasConsent bool
	saidOrder            bool
}

// New makes a Syncer. Nothing is read or sent before Once or Run.
func New(list *deskwork.Service, musher Musher, options Options) *Syncer {
	return &Syncer{list: list, musher: musher, options: options}
}

// Outcome is what one round came to.
type Outcome struct {
	// Lines were sent, about Items. Refused of these were not applied.
	Lines, Items, Refused int
	// TakenIn are the items that Musher had changed itself.
	TakenIn int
}

func (o *Outcome) String() string {
	text := "Nothing new to send"
	if o.Lines > 0 {
		text = "Sent " + wording.Counted(o.Lines, "change", "changes") + " of " + wording.Counted(o.Items, "item", "items")
	}

	if o.Refused > 0 {
		text += ", and " + wording.Counted(o.Refused, "item was", "items were") + " not applied"
	}

	if o.TakenIn > 0 {
		text += ". Took in " + wording.Counted(o.TakenIn, "item", "items") + " that Musher changed"
	}

	return text
}

// Once claims the desk if it has to, and sends everything Musher lacks.
func (s *Syncer) Once(ctx context.Context) (*Outcome, error) {
	outcome := &Outcome{}

	if !s.isWriter {
		if err := s.start(ctx, outcome); err != nil {
			return nil, err
		}
	}

	if err := s.send(ctx, outcome); err != nil {
		return nil, err
	}

	return outcome, nil
}
