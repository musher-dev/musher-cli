package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
)

// addWork puts items on this test's own worklists.
func addWork(t *testing.T, items map[string]*deskwork.Add) {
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

	defer store.Close()

	for desk, item := range items {
		caller := deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}
		if _, err := deskwork.New(store, deskwork.Mint{}).Apply(t.Context(), desk, caller, item); err != nil {
			t.Fatal(err)
		}
	}
}

func runWork(t *testing.T, asJSON bool, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	return runLine(t, asJSON, append([]string{"work"}, args...)...)
}

func runLine(t *testing.T, asJSON bool, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := testWriter(false, asJSON)
	root := newRootCmdWithOutput(out)

	if asJSON {
		args = append(args, "--json")
	}

	root.SetArgs(args)
	err = root.Execute()

	return stdoutBuf.String(), stderrBuf.String(), err
}

func TestWorkList(t *testing.T) {
	addWork(t, map[string]*deskwork.Add{"support": {Title: "Answer it"}, "sales": {Title: "Sell it"}})

	stdout, _, err := runWork(t, false, "list")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "support:", "Answer it", "sales:", "Sell it", "Backlog")

	stdout, _, err = runWork(t, true, "list", "--desk", "sales")
	if err != nil {
		t.Fatal(err)
	}

	var page client.Page[deskwork.Worklist]
	if err = json.Unmarshal([]byte(stdout), &page); err != nil || len(page.Data) != 1 || page.Data[0].Items[0].Title != "Sell it" {
		t.Errorf("--json = %s (%v)", stdout, err)
	}

	_, _, err = runWork(t, false, "list", "--desk", "nobody")
	wantExit(t, err, clierrors.ExitNotFound, "nobody")

	_, _, err = runWork(t, false, "list", "--watch")
	wantExit(t, err, clierrors.ExitUsage, "terminal")
}

func TestWorkGet(t *testing.T) {
	addWork(t, map[string]*deskwork.Add{
		"support": {Title: "Answer it", Ref: "w-7k3f"}, "sales": {Title: "Sell it", Ref: "w-7k3f"},
	})

	_, _, err := runWork(t, false, "get", "w-7k3f")
	wantExit(t, err, clierrors.ExitConflict, "More than one desk")

	stdout, _, err := runWork(t, false, "get", "w-7k3f", "--desk", "sales")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "Sell it", "sales", "History")

	_, _, err = runWork(t, false, "get", "w-0000")
	wantExit(t, err, clierrors.ExitNotFound, "w-0000")
}

// TestDeskWorkLocalLacksNothing: `musher work` goes once `musher desk work` with --local
// is released, and nobody may miss a thing then.
func TestDeskWorkLocalLacksNothing(t *testing.T) {
	workOfEveryKind(t)

	local := func(asJSON bool, args []string) (stdout, stderr string, err error) {
		return runLine(t, asJSON, slices.Concat([]string{"desk", "work"}, args, []string{"--local"})...)
	}

	// What a person reads is the same, to the letter.
	for _, args := range [][]string{
		{"list"},
		{"list", "--all"},
		{"list", "--desk", "support"},
		{"list", "--desk", "sales", "--all"},
		{"list", "--desk", "nobody"},
		{"get", "w-7k3f", "--desk", "support"},
		{"get", "w-9m2q"},
		{"get", "w-4x8r"},
		{"get", "w-7k3f"},
		{"get", "w-0000"},
	} {
		was, wasSaid, wasErr := runWork(t, false, args...)
		now, nowSaid, nowErr := local(false, args)

		if now != was || !strings.HasPrefix(nowSaid, wasSaid) || failureText(nowErr) != failureText(wasErr) {
			t.Errorf("%v: %q, %q, %v\nwant %q, %q, %v", args, now, nowSaid, nowErr, was, wasSaid, wasErr)
		}
	}

	// A script finds every value, though some have other names.
	was, _, err := runWork(t, true, "list", "--all")
	if err != nil {
		t.Fatal(err)
	}

	now, _, err := local(true, []string{"list", "--all"})
	if err != nil {
		t.Fatal(err)
	}

	var lists client.Page[struct {
		Desk  string
		Limit any
		Items []map[string]any
	}]

	var records struct {
		Data      []map[string]any
		Worklists []map[string]any
	}

	decodeAll(t, map[string]any{was: &lists, now: &records})

	for i, list := range lists.Data {
		if desk := records.Worklists[i]; desk["desk"] != list.Desk || desk["limit"] != list.Limit {
			t.Errorf("the desk is %v, want %s and %v", desk, list.Desk, list.Limit)
		}

		for _, item := range list.Items {
			record := records.Data[0]
			records.Data = records.Data[1:]

			if lost := lostValues(item, record); record["desk"] != list.Desk || len(lost) > 0 {
				t.Errorf("%s of %s lacks %q: %v", item["ref"], list.Desk, lost, record)
			}

			get := []string{"get", item["ref"].(string), "--desk", list.Desk}

			was, _, err := runWork(t, true, get...)
			if err != nil {
				t.Fatal(err)
			}

			now, _, err := local(true, get)
			if err != nil {
				t.Fatal(err)
			}

			var whole, piece map[string]any

			decodeAll(t, map[string]any{was: &whole, now: &piece})

			if lost := lostValues(whole, piece); len(lost) > 0 {
				t.Errorf("get %s of %s lacks %q: %s", item["ref"], list.Desk, lost, now)
			}
		}
	}

	if len(records.Data) > 0 {
		t.Errorf("--local has more: %v", records.Data)
	}
}

func decodeAll(t *testing.T, texts map[string]any) {
	t.Helper()

	for text, into := range texts {
		if err := json.Unmarshal([]byte(text), into); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
}

// failureText is all of a failure but its hint, which names another command.
func failureText(err error) string {
	var failure *clierrors.CLIError
	if !clierrors.As(err, &failure) {
		return fmt.Sprint(err)
	}

	return fmt.Sprint(failure.Code, failure.Message, failure.Details)
}

// lostValues are the values somewhere in one object that are nowhere in another. A list
// says two things its own way: that work is CLOSED, and that it ended blocked.
func lostValues(from, in map[string]any) []string {
	has := valuesOf(in)

	if in["endedAt"] != nil {
		has = append(has, string(deskwork.PhaseClosed))
	}

	if in["unfinishedReason"] == "BLOCKED" {
		has = append(has, fmt.Sprint("Ended blocked. ", in["summary"]))
	}

	return slices.DeleteFunc(valuesOf(from), func(value string) bool { return slices.Contains(has, value) })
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

// workOfEveryKind puts work on two desks that fills every field. It is some days old, so
// that no age changes while the test runs.
func workOfEveryKind(t *testing.T) {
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

	defer store.Close()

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
}
