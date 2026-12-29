package desk

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// runLocal runs a command under `desk work` with no API at all: a call of one panics.
func runLocal(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	return runAgainst(t, nil, append([]string{"desk", "work"}, args...)...)
}

func readLocal(t *testing.T, args ...string) map[string]any {
	t.Helper()

	stdout, stderr, err := runLocal(t, append(args, "--local", "--json")...)
	if err != nil || stderr != "" {
		t.Fatalf("%v: %q, %v", args, stderr, err)
	}

	var answer map[string]any
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}

	return answer
}

func TestLocalReadsAnUnclaimedList(t *testing.T) {
	list := withWorklist(t, "First")
	caller := deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}

	apply := func(desk string, actions ...deskwork.Action) *deskwork.Item {
		result, err := list.Apply(t.Context(), desk, caller, actions...)
		if err != nil {
			t.Fatal(err)
		}

		return result.Item
	}

	busy := apply("support", &deskwork.Add{Title: "Busy", Summary: "Rows add up"})
	apply("support", &deskwork.Take{Ref: busy.Ref})

	for i := range recentlyClosed + 2 {
		ended := apply("support", &deskwork.Add{Title: "Ended " + strconv.Itoa(i)})
		apply("support", &deskwork.Close{Ref: ended.Ref, Outcome: deskwork.OutcomeNotPlanned, Result: "No"})
	}

	apply("sales", &deskwork.Add{Title: "Sell it", Ref: busy.Ref})

	// What nobody took is there, and of the closed work the latest.
	answer := readLocal(t, "list", "--desk", "support")
	data := answer["data"].([]any)
	meta := answer["meta"].(map[string]any)

	if len(data) != 2+recentlyClosed || meta["hasMore"] != true {
		t.Errorf("%d records, %v", len(data), meta)
	}

	record := data[1].(map[string]any)
	if record["ref"] != busy.Ref || record["phase"] != "IN_PROGRESS" || record["heldBy"] != "d2" || record["desk"] != "support" ||
		record["itemSummary"] != "Rows add up" || record["blocks"] == nil || record["checks"] == nil {
		t.Errorf("the record is %v", record)
	}

	if worklist := answer["worklist"].(map[string]any); len(worklist) != 1 || worklist["source"] != "THIS_MACHINE" {
		t.Errorf("worklist = %v", worklist)
	}

	desk := answer["worklists"].([]any)[0].(map[string]any)
	if desk["desk"] != "support" || desk["open"] != 2.0 || desk["closed"] != 12.0 {
		t.Errorf("worklists = %v", desk)
	}

	for want, args := range map[int][]string{
		2:  {"list", "--desk", "support", "--cursor", meta["nextCursor"].(string)},
		14: {"list", "--desk", "support", "--all"},
		1:  {"list", "--desk", "support", "--phase", "in-progress"},
		3:  {"list", "--limit", "3"},
		13: {"list"}, // both desks
	} {
		if got := len(readLocal(t, args...)["data"].([]any)); got != want {
			t.Errorf("%v: %d records, want %d", args, got, want)
		}
	}

	item := readLocal(t, "get", busy.Ref, "--desk", "support")
	if item["heldBy"] != "d2" || item["desk"] != "support" || item["addedByName"] != "d2" || len(item["history"].([]any)) != 2 {
		t.Errorf("the item is %v", item)
	}

	_, _, err := runLocal(t, "get", busy.Ref, "--local")
	clitest.WantExit(t, err, clierrors.ExitConflict, "More than one desk")
}

func TestLocalSaysWhatIsNotThere(t *testing.T) {
	withWorklist(t)

	if answer := readLocal(t, "list"); len(answer["data"].([]any)) != 0 {
		t.Errorf("with nothing: %v", answer)
	}

	for want, args := range map[string][]string{
		"The desk support has no worklist": {"list", "--local", "--desk", "support"},
		"No work item w-7k3f":              {"get", "w-7k3f", "--local"},
	} {
		_, _, err := runLocal(t, args...)
		clitest.WantExit(t, err, clierrors.ExitNotFound, want)
	}

	_, _, err := runLocal(t, "list", "--local", "--desk", "")
	clitest.WantExit(t, err, clierrors.ExitUsage, "--desk is needed")
}

func TestLocalReadsAClaimedList(t *testing.T) {
	_, first, _ := keepsWorklist(t)

	answer := readLocal(t, "list", "--desk", "support")
	if worklist := answer["worklist"].(map[string]any); worklist["unsentChanges"] != 2.0 || worklist["lastSyncedAt"] == nil {
		t.Errorf("worklist = %v", worklist)
	}

	if missed := answer["notApplied"].([]any); len(missed) != 1 {
		t.Errorf("notApplied = %v", missed)
	}

	stdout, stderr, err := runLocal(t, "get", first.ID, "--local")
	if err != nil || !strings.Contains(stdout, "First") || !strings.Contains(stderr, "2 changes not sent") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}
}
