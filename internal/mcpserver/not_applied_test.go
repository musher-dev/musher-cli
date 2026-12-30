package mcpserver_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
)

func TestChangeThatMusherDidNotApplyIsShown(t *testing.T) {
	t.Parallel()

	service := newService(t)
	d2 := deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}
	client := connect(t, service, d2)

	answer := &deskwork.Answer{Writer: 1}
	at := time.Now().UTC()

	for i, reason := range []deskwork.Reason{
		deskwork.ReasonClosed, deskwork.ReasonHeldByAnother, deskwork.ReasonChangedThere, "INVALID",
	} {
		result, err := service.Apply(t.Context(), desk, d2, &deskwork.Add{Ref: "w-000" + strconv.Itoa(i), Title: "One"})
		if err != nil {
			t.Fatal(err)
		}

		theirs := *result.Item
		theirs.Title = "Musher's"

		if reason == deskwork.ReasonClosed {
			theirs.Phase, theirs.Outcome, theirs.ClosedAt = deskwork.PhaseClosed, deskwork.OutcomeNotPlanned, &at
		}

		answer.Results = append(answer.Results, deskwork.ItemAnswer{
			ItemID: theirs.ID, Refused: reason, Detail: "title: too long", Current: &theirs,
		})
	}

	address := deskwork.Address{API: "https://api.example", Organization: "o", Desk: "d"}

	known, err := service.Connect(t.Context(), desk, address)
	if err != nil {
		t.Fatal(err)
	}

	answer.ListID = known.ListID

	if err := service.Settle(t.Context(), desk, answer); err != nil {
		t.Fatal(err)
	}

	// The closed one is named too, though closed work was not asked for.
	listed, failed := call(t, client, "list_work", nil)
	if failed || strings.Count(listed, `"why"`) != 4 {
		t.Errorf("list_work = %s", listed)
	}

	for ref, want := range map[string]string{
		"w-0000": "Reopen it", "w-0001": "Somebody else", "w-0002": "Musher had changed it", "w-0003": "Musher did not apply",
	} {
		text, failed := call(t, client, "get_work", map[string]any{"ref": ref})
		if failed || !strings.Contains(text, want) || !strings.Contains(text, `"musher":{`) || !strings.Contains(text, "title: too long") {
			t.Errorf("get_work %s = %s", ref, text)
		}

		if !strings.Contains(listed, want) {
			t.Errorf("list_work does not say %q", want)
		}
	}
}
