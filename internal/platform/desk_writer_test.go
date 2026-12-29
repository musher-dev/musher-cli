package platform_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
)

// TestDirectChangeAtADeskWithAWriter says who keeps the worklist, and not that the
// item changed meanwhile.
func TestDirectChangeAtADeskWithAWriter(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	musher.Put(desktest.Agent, desktest.Object{"id": "0195f2a0-0000-7000-8000-000000000001", "phase": client.WorkInProgress})
	musher.ClaimAs(desktest.Agent)

	service := platform.New(musher.Client(desktest.Agent), platform.Scope{})

	_, err := service.EndWork(t.Context(), desktest.Handle, "w-aaaa",
		&platform.EndWorkInput{EndsAs: platform.WorkUnfinished, UnfinishedReason: platform.UnfinishedHandedBack, Summary: "No time"})
	wantMessage(t, err, clierrors.ExitConflict, "the worklist is kept by agent "+desktest.Agent+", writer 1")
}

func TestClaimRefusalsSayWhatToDo(t *testing.T) {
	t.Parallel()

	for status, test := range map[int]struct {
		code int
		hint string
	}{
		http.StatusNotFound:  {clierrors.ExitNotFound, "musher desk staff support"},
		http.StatusForbidden: {clierrors.ExitPermission, "release its worklist"},
	} {
		musher := desktest.New(t)
		musher.SetFault(func(operation string, _ int) desktest.Fault {
			if operation != desktest.Claim {
				return desktest.Fault{}
			}

			return desktest.Fault{Status: status}
		})

		desk, err := platform.New(musher.Client(desktest.Agent), platform.Scope{}).DeskCopy(t.Context(), desktest.Handle)
		if err != nil {
			t.Fatal(err)
		}

		_, err = desk.Claim(t.Context(), client.ClaimWorklistInput{ListID: desktest.Desk})
		if cliErr := wantCode(t, err, test.code); !strings.Contains(cliErr.Hint, test.hint) {
			t.Errorf("hint = %q, want %q", cliErr.Hint, test.hint)
		}
	}
}
