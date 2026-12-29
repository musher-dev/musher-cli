package desk

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/musher-dev/musher-cli/internal/deskwork"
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
		"list": WorklistsText([]deskwork.Listing{{Desk: list.Desk, Limit: list.Limit, Items: list.Items}, {Desk: "empty"}}, nil, workNow),
		"get": RecordText(&deskwork.Record{Desk: "support", Item: &list.Items[1], History: []deskwork.Operation{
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

// TestCountsAreOfTheWholeList: what a list leaves out is still in its first line.
func TestCountsAreOfTheWholeList(t *testing.T) {
	t.Parallel()

	list := sampleWork()
	lists := []deskwork.Listing{{Desk: list.Desk, Limit: list.Limit, Items: list.Items}}
	counts := "support: 1 in progress of at most 2, 2 ready, 1 in the backlog, 1 blocked\n"

	some := WorklistsText(lists, func(item *deskwork.Item) bool { return item.Phase == deskwork.PhaseBacklog }, workNow)
	if !strings.HasPrefix(some, counts) || !strings.Contains(some, "w-2b6c") || strings.Contains(some, "w-7k3f") || strings.Contains(some, "Ready") {
		t.Errorf("of the backlog alone: %q", some)
	}

	if none := WorklistsText(lists, func(*deskwork.Item) bool { return false }, workNow); none != counts+"\n"+noWork+"\n" {
		t.Errorf("of nothing: %q", none)
	}
}

// TestNoTextSteersTheTerminal has every text of an item try to. The store refuses most of
// it now, but a file can hold what an older musher let in.
func TestNoTextSteersTheTerminal(t *testing.T) {
	t.Parallel()

	const evil = "\x1b[2J\u009b1A\u202e\u2066\r\x07evil"

	at := workNow.Add(-time.Hour)

	for _, phase := range []deskwork.Phase{deskwork.PhaseInProgress, deskwork.PhaseClosed} {
		item := &deskwork.Item{
			Ref: "w-7k3f", Title: evil, Summary: evil, Standing: evil, Notes: evil, Result: evil, Phase: phase, Outcome: evil,
			Holder: &deskwork.Party{Name: evil}, Delegate: &deskwork.Party{Name: evil}, AddedBy: deskwork.Actor{Name: evil},
			Links:  []deskwork.Link{{Label: evil, Link: evil}, {Link: evil}},
			Checks: []deskwork.Check{{Sentence: evil, State: deskwork.CheckMet, Evidence: evil, EvidenceLink: evil, Reason: evil}},
			Blocks: []deskwork.Block{{Reason: deskwork.BlockInput, Note: evil, Link: evil, Item: evil}, {Reason: evil}},
			Source: &deskwork.Source{System: evil, ExternalID: evil, Title: evil, Link: evil, Priority: evil, State: evil, ReadAt: at},
		}
		record := &deskwork.Record{Desk: "support", Item: item, History: []deskwork.Operation{{Action: evil, Actor: deskwork.Actor{Name: evil}, At: at}}}

		for name, text := range map[string]string{
			"list": WorklistsText([]deskwork.Listing{{Desk: "support", Items: []deskwork.Item{*item}}}, nil, workNow),
			"get":  RecordText(record, workNow),
			"mark": (&notApplied{Reason: evil, Detail: evil}).text(),
		} {
			if !strings.Contains(text, "evil") {
				t.Errorf("%s, %s: the text is not there: %q", name, phase, text)
			}

			if at := strings.IndexFunc(text, func(char rune) bool {
				return char != '\n' && unicode.IsControl(char) || unicode.Is(unicode.Bidi_Control, char)
			}); at >= 0 {
				t.Errorf("%s, %s: a control character reached the terminal: %q", name, phase, text[at:])
			}
		}
	}
}
