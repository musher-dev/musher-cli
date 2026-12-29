package sqlitestore

import (
	"context"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

type deskAtMusher struct{ *platform.DeskCopy }

func (d deskAtMusher) Place(context.Context) (worksync.Place, error) {
	place := worksync.Place{Handle: d.Handle}
	place.API, place.Organization, place.Desk = desktest.URL, d.OrganizationID, d.DeskID

	return place, nil
}

// TestOldListIsSent sends a list that musher 0.8.9 wrote. The platform holds what
// it gets to its contract, with every field an older version may have left out.
func TestOldListIsSent(t *testing.T) {
	t.Parallel()

	service := deskwork.New(openStore(t, version2(t)), deskwork.Mint{})
	musher := desktest.New(t)

	desk, err := platform.New(musher.Client(desktest.Agent), platform.Scope{}).DeskCopy(t.Context(), desktest.Handle)
	if err != nil {
		t.Fatal(err)
	}

	sync := worksync.New(service, deskAtMusher{desk}, worksync.Options{
		MayAsk: true, Consent: func(string) error { return nil }, Say: func(string) {},
	})

	outcome, err := sync.Once(t.Context())
	if err != nil || outcome.Refused != 0 {
		t.Fatalf("Once() = %+v, %v", outcome, err)
	}

	if got := musher.Open(); !slices.Equal(got, []string{"Two", "One"}) {
		t.Errorf("Musher has %q open", got)
	}

	if got := musher.Lines(); !slices.Equal(got, []string{"add", "add", "shape", "block", "move"}) {
		t.Errorf("Musher has the lines %q", got)
	}
}
