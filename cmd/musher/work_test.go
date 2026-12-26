package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

var updateGolden = flag.Bool("update-golden", false, "write the golden files of the work views")

var workNow = time.Date(2026, 3, 2, 15, 0, 0, 0, time.UTC)

// sampleWork is a desk with something in every section, and a title from a
// stranger that tries to steer the terminal.
func sampleWork() *deskwork.Worklist {
	ago := func(hours int) time.Time { return workNow.Add(-time.Duration(hours) * time.Hour) }
	when := func(hours int) *time.Time { at := ago(hours); return &at }
	item := func(ref, title string, phase deskwork.Phase) deskwork.Item {
		return deskwork.Item{
			Ref: ref, Title: title, Phase: phase, Generation: 1, AddedAt: ago(50), UpdatedAt: ago(3),
			AddedBy: deskwork.Actor{Name: "d2", Role: deskwork.RoleCoordinator},
		}
	}

	busy := item("w-7k3f", "Fix the export that drops rows", deskwork.PhaseInProgress)
	busy.Summary = "Exports hold every row,\nso reports add up."
	busy.Standing = "Found the cause. Next: a test."
	busy.Holder, busy.Delegate = &deskwork.Party{Name: "d2"}, &deskwork.Party{Name: "d2-w1"}
	busy.ShapedAt, busy.StartedAt = when(40), when(20)
	busy.Checks = []deskwork.Check{
		{ID: "c1", Sentence: "No row is lost.", State: deskwork.CheckMet, Evidence: "Counted them."},
		{ID: "c2", Sentence: "It is fast.", State: deskwork.CheckDropped, Reason: "Asked for elsewhere."},
		{ID: "c3", Sentence: "The docs say so.", State: deskwork.CheckOpen},
	}
	busy.Source = &deskwork.Source{
		Title:  "Export is missing rows",
		System: "github", ExternalID: "acme/shop#42", Link: "https://github.example/42",
		State: deskwork.SourceOpen, Priority: deskwork.PriorityHigh, ReadAt: ago(1),
	}
	busy.Links = []deskwork.Link{{Label: "The log", Link: "https://logs.example/1"}, {Link: "https://docs.example"}}
	busy.Notes = "Only large exports.\n\n- over 10 000 rows"

	asks := item("w-9m2q", "Answer the billing question", deskwork.PhaseReady)
	asks.Blocks = []deskwork.Block{{
		ID: "b1", Reason: deskwork.BlockInput, Note: "Which region?", Link: "https://chat.example/1", Since: ago(2),
	}}

	strange := item("w-2b6c", "\x1b[2J\u202eevil\nsecond 価格表を更新する "+strings.Repeat("long ", 20), deskwork.PhaseBacklog)

	ended := item("w-4x8r", "Rename the old report", deskwork.PhaseClosed)
	ended.Outcome, ended.ClosedAt = deskwork.OutcomeHandedOff, when(3)

	return &deskwork.Worklist{Desk: "support", Limit: 2, Items: []deskwork.Item{
		asks, busy, item("w-8n1p", "Update the price list", deskwork.PhaseReady), strange, ended,
	}}
}

func TestWorkViews(t *testing.T) {
	t.Parallel()

	list := sampleWork()

	for name, got := range map[string]string{
		"list": worklistsText([]deskwork.Listing{{Desk: list.Desk, Limit: list.Limit, Items: list.Items}, {Desk: "empty"}}, workNow),
		"get": recordText(&deskwork.Record{Desk: "support", Item: &list.Items[1], History: []deskwork.Operation{
			{Action: "add", Actor: deskwork.Actor{Name: "github"}, At: workNow.Add(-50 * time.Hour)},
			{Action: "take", Actor: deskwork.Actor{Name: "d2"}, At: workNow.Add(-20 * time.Hour)},
		}}, workNow),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join("testdata", "work", name+".golden")

			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s\nRun the test with -update-golden if the new text is right", got, want)
			}

			if strings.ContainsAny(got, "\x1b\u202e") {
				t.Errorf("a control character reached the terminal: %q", got)
			}
		})
	}
}

func TestFitScreen(t *testing.T) {
	t.Parallel()

	list := sampleWork()
	list.Items[0].Blocks[0].Note = strings.Repeat("価格 ", 60)
	text := worklistsText([]deskwork.Listing{{Desk: list.Desk, Items: list.Items}}, workNow)

	for _, size := range [][2]int{{200, 50}, {80, 24}, {80, 8}, {40, 6}, {10, 2}, {1, 1}} {
		width, height := size[0], size[1]
		lines := strings.Split(fitScreen(text, width, height), "\n")

		if len(lines) > height {
			t.Errorf("%dx%d: %d lines", width, height, len(lines))
		}

		for _, line := range lines {
			if ansi.StringWidth(line) > width {
				t.Errorf("%dx%d: %q wraps", width, height, line)
			}
		}

		if height >= 6 && !strings.Contains(strings.Join(lines, "\n"), "Needs input") {
			t.Errorf("%dx%d hides what needs input", width, height)
		}
	}

	if got := fitScreen("1\n2\n3\n", 80, 2); !strings.HasPrefix(got, "1\n... and more") {
		t.Errorf("cut = %q", got)
	}

	if got := fitScreen("1\n2\n", 80, 2); got != "1\n2" {
		t.Errorf("fits = %q", got)
	}
}

func TestScreenFollowsItsSize(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer

	height := 5
	view := &screen{
		out:  output.NewWriter(&stdout, &stderr, &terminal.Info{}),
		size: func() (int, int) { return 80, height },
	}

	drawn := func() string {
		stdout.Reset()
		view.draw("1\n2\n3\n")

		return strings.TrimPrefix(stdout.String(), clearScreen)
	}

	if got := drawn(); got != "1\n2\n3" {
		t.Errorf("first = %q", got)
	}

	if got := drawn(); got != "" {
		t.Errorf("nothing changed, and it drew %q", got)
	}

	height = 1

	if got := drawn(); got != "1" {
		t.Errorf("after the resize = %q", got)
	}
}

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

	out, stdoutBuf, stderrBuf := testWriter(false, asJSON)
	root := newRootCmdWithOutput(out)

	if asJSON {
		args = append(args, "--json")
	}

	root.SetArgs(append([]string{"work"}, args...))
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
