package desk

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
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
		13: {"list"},                          // both desks
		12: {"list", "--phase", "unfinished"}, // more than without a phase
		5:  {"list", "--phase", "unfinished", "--limit", "5"},
		0:  {"list", "--phase", "done"},
	} {
		if got := len(readLocal(t, args...)["data"].([]any)); got != want {
			t.Errorf("%v: %d records, want %d", args, got, want)
		}
	}

	// What was left out of two desks is not all at the end, so no cursor leads there.
	if meta = readLocal(t, "list")["meta"].(map[string]any); meta["hasMore"] != true || meta["nextCursor"] != nil {
		t.Errorf("of both desks: %v", meta)
	}

	stdout, stderr, err := runLocal(t, "list", "--local")
	if err != nil || !strings.HasPrefix(stdout, "sales: ") || !strings.Contains(stdout, "\n\nsupport: 1 in progress") ||
		!strings.Contains(stderr, "Only the 10 latest closed items") || strings.Contains(stderr, "--cursor") {
		t.Errorf("a person reads %q, %q, %v", stdout, stderr, err)
	}

	// The first line counts all of the list, whatever is shown.
	stdout, stderr, err = runLocal(t, "list", "--local", "--desk", "support", "--phase", "unfinished", "--limit", "2")
	if err != nil || !strings.HasPrefix(stdout, "support: 1 in progress") || strings.Contains(stdout, "Busy") ||
		strings.Count(stdout, "Ended ") != 2 || !strings.Contains(stderr, "first 2 records of work") || !strings.Contains(stderr, "--cursor 0") {
		t.Errorf("of the ended a person reads %q, %q, %v", stdout, stderr, err)
	}

	item := readLocal(t, "get", busy.Ref, "--desk", "support")
	if item["heldBy"] != "d2" || item["desk"] != "support" || item["addedByName"] != "d2" || len(item["history"].([]any)) != 2 {
		t.Errorf("the item is %v", item)
	}

	_, _, err = runLocal(t, "get", busy.Ref, "--local")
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

	for _, args := range [][]string{{"get", first.ID}, {"list"}} {
		stdout, stderr, err := runLocal(t, append(args, "--local")...)
		if err != nil || !strings.Contains(stdout, "First") || !strings.Contains(stderr, "2 changes not sent") {
			t.Errorf("%v: got %q, %q, %v", args, stdout, stderr, err)
		}
	}
}

// TestLocalLacksNothing holds --local to the worklists themselves. They have no other
// command, so what it left out nobody could see.
func TestLocalLacksNothing(t *testing.T) {
	service := workOfEveryKind(t)

	read := func(closed int, desks ...string) []deskwork.Listing {
		lists := make([]deskwork.Listing, len(desks))

		for i, desk := range desks {
			list, err := service.List(t.Context(), desk, closed)
			if err != nil {
				t.Fatal(err)
			}

			lists[i] = *list
		}

		return lists
	}

	for args, lists := range map[string][]deskwork.Listing{
		"list":                    read(recentlyClosed, "sales", "support"),
		"list --all":              read(0, "sales", "support"),
		"list --desk support":     read(recentlyClosed, "support"),
		"list --desk sales --all": read(0, "sales"),
	} {
		stdout, _, err := runLocal(t, append(strings.Fields(args), "--local")...)
		if want := worklistsText(lists, nil, time.Now()); err != nil || stdout != want {
			t.Errorf("%s: %q, %v\nwant %q", args, stdout, err, want)
		}
	}

	// A script finds every value, though some have other names.
	answer := readLocal(t, "list", "--all")
	records := answer["data"].([]any)

	for i, list := range read(0, "sales", "support") {
		if desk := answer["worklists"].([]any)[i].(map[string]any); desk["desk"] != list.Desk || desk["open"] == nil {
			t.Errorf("the desk is %v, want %s", desk, list.Desk)
		}

		for j := range list.Items {
			record := records[0].(map[string]any)
			records = records[1:]

			if lost := lostValues(t, &list.Items[j], record); record["desk"] != list.Desk || len(lost) > 0 {
				t.Errorf("%s of %s lacks %q: %v", list.Items[j].Ref, list.Desk, lost, record)
			}

			wantWhole(t, service, list.Desk, list.Items[j].Ref)
		}
	}

	if len(records) > 0 {
		t.Errorf("--local has more: %v", records)
	}

	_, _, err := runLocal(t, "get", "w-7k3f", "--local")
	clitest.WantExit(t, err, clierrors.ExitConflict, "More than one desk")

	if failure := new(clierrors.CLIError); !clierrors.As(err, &failure) ||
		!slices.Equal(failure.Details, []string{"sales: Sell it", "support: Fix the export"}) {
		t.Errorf("the desks are %q", failure.Details)
	}

	for want, args := range map[string][]string{"nobody": {"list", "--desk", "nobody"}, "w-zzzz": {"get", "w-zzzz"}} {
		_, _, err := runLocal(t, append(args, "--local")...)
		clitest.WantExit(t, err, clierrors.ExitNotFound, want)
	}
}

// wantWhole checks that `get --local` shows all of an item, to a person and to a script.
func wantWhole(t *testing.T, service *deskwork.Service, desk, ref string) {
	t.Helper()

	record, err := service.Get(t.Context(), desk, ref)
	if err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runLocal(t, "get", ref, "--desk", desk, "--local")
	if want := recordText(record, time.Now()); err != nil || stdout != want {
		t.Errorf("get %s of %s: %q, %v\nwant %q", ref, desk, stdout, err, want)
	}

	answer := readLocal(t, "get", ref, "--desk", desk)
	if lost := lostValues(t, record, answer); len(lost) > 0 {
		t.Errorf("get %s of %s lacks %q: %v", ref, desk, lost, answer)
	}
}

// lostValues are the values somewhere in the JSON of one thing that are nowhere in an
// answer. A list says two things its own way: that work is CLOSED, and that it ended blocked.
func lostValues(t *testing.T, from any, in map[string]any) []string {
	t.Helper()

	text, err := json.Marshal(from)
	if err != nil {
		t.Fatal(err)
	}

	var whole map[string]any
	if err := json.Unmarshal(text, &whole); err != nil {
		t.Fatal(err)
	}

	has := valuesOf(in)

	if in["endedAt"] != nil {
		has = append(has, string(deskwork.PhaseClosed))
	}

	if in["unfinishedReason"] == "BLOCKED" {
		has = append(has, fmt.Sprint("Ended blocked. ", in["summary"]))
	}

	return slices.DeleteFunc(valuesOf(whole), func(value string) bool { return slices.Contains(has, value) })
}

func valuesOf(from any) (values []string) {
	switch from := from.(type) {
	case map[string]any:
		for _, value := range from {
			values = append(values, valuesOf(value)...)
		}
	case []any:
		for _, value := range from {
			values = append(values, valuesOf(value)...)
		}
	default:
		values = append(values, fmt.Sprint(from))
	}

	return values
}

// workOfEveryKind gives this test a machine of its own, with work on two desks that fills
// every field. It is some days old, so that no age changes while the test runs.
func workOfEveryKind(t *testing.T) *deskwork.Service {
	t.Helper()
	t.Setenv("MUSHER_DATA_HOME", t.TempDir())

	path, err := paths.WorklistFile()
	if err != nil {
		t.Fatal(err)
	}

	store, err := sqlitestore.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	clock := time.Now().Add(-50 * time.Hour)
	service := deskwork.New(store, deskwork.Mint{Now: func() time.Time {
		clock = clock.Add(time.Second)

		return clock
	}})

	do := func(desk string, actions ...deskwork.Action) {
		if _, err := service.Apply(t.Context(), desk, deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}, actions...); err != nil {
			t.Fatal(err)
		}
	}

	standing := "Found the cause."

	do("support",
		&deskwork.SetLimit{Limit: 3},
		&deskwork.Add{
			Ref: "w-7k3f", Title: "Fix the export", Summary: "Exports hold\nevery row", Notes: "Only large ones",
			Source: &deskwork.Source{
				System: "github", ExternalID: "acme/shop#42", Title: "Rows are missing", Link: "https://github.example/42",
				Priority: deskwork.PriorityHigh, State: deskwork.SourceOpen,
			},
			Links: []deskwork.Link{{Label: "The log", Link: "https://logs.example/1"}, {Link: "https://docs.example"}},
			Checks: []deskwork.NewCheck{
				{ID: "c1", Sentence: "No row is lost"}, {ID: "c2", Sentence: "It is fast"}, {ID: "c3", Sentence: "The docs say so"},
			},
		},
		&deskwork.Shape{Ref: "w-7k3f"},
		&deskwork.Take{Ref: "w-7k3f", Delegate: &deskwork.Party{Name: "d2-w1"}},
		&deskwork.Describe{Ref: "w-7k3f", Standing: &standing},
		&deskwork.MeetCheck{Ref: "w-7k3f", CheckID: "c1", Evidence: "Counted them", EvidenceLink: "https://ci.example/7"},
		&deskwork.DropCheck{Ref: "w-7k3f", CheckID: "c2", Reason: "Asked for elsewhere"},
		&deskwork.Add{Ref: "w-9m2q", Title: "Answer the billing question"},
		&deskwork.AddBlock{Ref: "w-9m2q", Reason: deskwork.BlockInput, Note: "Which region?", Link: "https://chat.example/1"},
		&deskwork.AddBlock{Ref: "w-9m2q", Reason: deskwork.BlockDependency, Note: "After the export", Item: "w-7k3f"},
		&deskwork.Add{Ref: "w-4x8r", Title: "Rename the report"},
		&deskwork.Close{Ref: "w-4x8r", Outcome: deskwork.OutcomeHandedOff, Result: "Sales does it"},
	)
	do("sales", &deskwork.Add{Ref: "w-7k3f", Title: "Sell it"})

	// More of them than a list shows.
	for i := range recentlyClosed + 2 {
		title := "Ended " + strconv.Itoa(i)
		do("sales", &deskwork.Add{Ref: "w-000" + strconv.Itoa(i), Title: title},
			&deskwork.Close{Ref: "w-000" + strconv.Itoa(i), Outcome: deskwork.OutcomeNotPlanned, Result: "Ended blocked. " + title})
	}

	return service
}
