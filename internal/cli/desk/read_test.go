package desk

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
)

// keepsWorklist gives this test a machine that keeps the desk's worklist, with work
// in progress, work that is closed and work that was not sent.
func keepsWorklist(t *testing.T) (musher *desktest.Platform, first, closed *deskwork.Item) {
	t.Helper()

	musher = desktest.New(t)
	list := withWorklist(t)

	do := func(actions ...deskwork.Action) *deskwork.Item {
		result, err := list.Apply(t.Context(), desktest.Handle,
			deskwork.Caller{Name: desktest.Handle, Role: deskwork.RoleCoordinator}, actions...)
		if err != nil {
			t.Fatal(err)
		}

		return result.Item
	}

	first = do(&deskwork.Add{Title: "First", Links: []deskwork.Link{{Label: "Where the work lives", Link: "https://example.com/1"}}})
	do(&deskwork.Take{Ref: first.Ref})
	closed = do(&deskwork.Add{Title: "Closed"})
	do(&deskwork.Add{Title: desktest.Invalid})

	if _, _, err := runAgainst(t, musher.Client(desktest.Agent), "desk", "work", "sync", "--desk", "support", "--once", "--yes"); err != nil {
		t.Fatal(err)
	}

	do(&deskwork.Take{Ref: closed.Ref})
	do(&deskwork.Close{Ref: closed.Ref, Outcome: deskwork.OutcomeCompleted, Result: "Shipped"})

	return musher, first, closed
}

func TestListReadsThisMachine(t *testing.T) {
	musher, first, closed := keepsWorklist(t)

	// Musher cannot be reached, and is not asked.
	musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 503} })
	api := musher.Client(desktest.Agent)

	stdout, stderr, err := runAgainst(t, api, "desk", "work", "list", "--desk", "Support")
	if err != nil || strings.Count(stdout, "\n") != 3 || strings.Contains(stdout, desktest.Invalid) {
		t.Errorf("stdout = %q, %v", stdout, err)
	}

	clitest.WantAll(t, stderr, "Read from this machine. Last synced", "2 changes not sent", "Musher did not apply the last change of w-", "invalid")

	stdout, _, err = runAgainst(t, api, "desk", "work", "list", "--desk", desktest.Desk, "--limit", "1", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var page struct {
		Data []map[string]any
		Meta struct {
			HasMore    bool
			NextCursor string
		}
		Worklist   map[string]any
		NotApplied []map[string]any
	}
	if err = json.Unmarshal([]byte(stdout), &page); err != nil {
		t.Fatal(err)
	}

	// What scripts read of a record from Musher.
	record := page.Data[0]
	if record["id"] != first.ID || record["ref"] != first.Ref || record["deskId"] != desktest.Desk || record["title"] != "First" ||
		record["workLink"] != "https://example.com/1" || record["phase"] != client.WorkInProgress || record["takenAt"] == nil ||
		record["resultLinks"] == nil || record["checks"] == nil {
		t.Errorf("the record is %v", record)
	}

	if page.Worklist["source"] != "THIS_MACHINE" || page.Worklist["unsentChanges"] != 2.0 || page.Worklist["lastSyncedAt"] == nil ||
		len(page.NotApplied) != 1 || page.NotApplied[0]["reason"] != "INVALID" || !page.Meta.HasMore {
		t.Errorf("the page is %s", stdout)
	}

	stdout, _, err = runAgainst(t, api, "desk", "work", "list", "--desk", "support", "--cursor", page.Meta.NextCursor, "--json")
	if err != nil || !strings.Contains(stdout, closed.ID) || strings.Contains(stdout, first.ID) || strings.Contains(stdout, `"hasMore":true`) {
		t.Errorf("the second page is %s, %v", stdout, err)
	}

	_, _, err = runAgainst(t, api, "desk", "work", "list", "--desk", "support", "--cursor", "c9")
	clitest.WantExit(t, err, clierrors.ExitUsage, "--cursor c9")
}

func TestGetReadsThisMachine(t *testing.T) {
	musher, first, _ := keepsWorklist(t)
	musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 503} })
	api := musher.Client(desktest.Agent)

	for _, name := range []string{first.ID, first.Ref} {
		stdout, stderr, err := runAgainst(t, api, "desk", "work", "get", name, "--desk", "support")
		if err != nil || !strings.Contains(stdout, first.Ref+", in progress\nFirst") || !strings.Contains(stderr, "Read from this machine") {
			t.Errorf("got %q, %q, %v", stdout, stderr, err)
		}
	}

	stdout, _, err := runAgainst(t, api, "desk", "work", "get", first.Ref, "--desk", "support", "--json")
	if err != nil || !strings.Contains(stdout, `"heldBy":"support"`) || !strings.Contains(stdout, `"source":"THIS_MACHINE"`) {
		t.Errorf("got %q, %v", stdout, err)
	}

	_, _, err = runAgainst(t, api, "desk", "work", "get", "w-none", "--desk", "support")
	clitest.WantExit(t, err, clierrors.ExitNotFound, "No work with the id w-none")
}

// TestListReadsMusher where this machine does not keep the desk's worklist.
func TestListReadsMusher(t *testing.T) {
	musher := desktest.New(t)
	api := musher.Client(desktest.Agent)
	list := []string{"desk", "work", "list", "--desk", "support"}

	withWorklist(t)

	_, stderr, err := runAgainst(t, api, list...)
	if err != nil || !strings.Contains(stderr, "Read from Musher\n") {
		t.Errorf("without a list here: %q, %v", stderr, err)
	}

	// A list that Musher was never told of may be of another desk.
	withWorklist(t, "Mine")

	_, stderr, err = runAgainst(t, api, list...)
	if err != nil || !strings.Contains(stderr, "This machine has a worklist of support too, which is not sent to Musher") {
		t.Errorf("with a list that was never sent: %q, %v", stderr, err)
	}

	musher.ClaimAs(desktest.Other)

	_, stderr, err = runAgainst(t, api, list...)
	if err != nil || !strings.Contains(stderr, "which has a copy. The worklist is kept by agent "+desktest.Other) {
		t.Errorf("with a writer elsewhere: %q, %v", stderr, err)
	}

	stdout, _, err := runAgainst(t, api, append(list, "--json")...)
	if err != nil || !strings.Contains(stdout, `"worklist":{"source":"MUSHER"}`) || !strings.Contains(stdout, `"data":[]`) {
		t.Errorf("got %q, %v", stdout, err)
	}
}

// TestNameAndOrganizationAreAskedOfMusher: a handle alone does not say which desk.
func TestNameAndOrganizationAreAskedOfMusher(t *testing.T) {
	musher, first, _ := keepsWorklist(t)
	api := musher.Client(desktest.Agent)

	musher.RenameDesk("Customer Care")

	stdout, stderr, err := runAgainst(t, api, "desk", "work", "list", "--desk", "Customer Care")
	if err != nil || !strings.Contains(stdout, first.ID) || !strings.Contains(stderr, "Read from this machine") {
		t.Errorf("by name: %q, %q, %v", stdout, stderr, err)
	}

	// With an organization that is named, Musher says whether the desk is this one. It
	// is taken for it while Musher cannot be reached.
	t.Setenv("MUSHER_ORG", "acme")

	for _, status := range []int{0, 503} {
		musher.IsDown = status != 0

		asked := musher.Count(desktest.List)

		stdout, stderr, err = runAgainst(t, api, "desk", "work", "list", "--desk", "support")
		if err != nil || !strings.Contains(stdout, first.ID) || !strings.Contains(stderr, "Read from this machine") {
			t.Errorf("in an organization, status %d: %q, %q, %v", status, stdout, stderr, err)
		}

		if musher.Count(desktest.List) != asked {
			t.Error("it read Musher's list")
		}
	}
}
