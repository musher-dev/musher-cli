package deskwork_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

// Musher takes these, so the list does too.
func TestCharactersThatStay(t *testing.T) {
	t.Parallel()

	service := newService(t)
	item := apply(t, service, coordinator("d2"), &deskwork.Add{
		Title:   "Family \U0001F469\u200d\U0001F467 and \u200fעברית\u200e",
		Summary: "One line\r\nand\tanother\n",
		Links:   []deskwork.Link{{Link: "https://docs.example/é?q=\u200d"}},
	}).Item

	if item.Summary != "One line\r\nand\tanother\n" {
		t.Errorf("the summary is %q", item.Summary)
	}
}

// A list from before the rule may hold characters Musher refuses, some in checks
// nobody can edit any more.
func TestOlderTextIsCleanedWhenItIsSent(t *testing.T) {
	t.Parallel()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	test := &copyTest{T: t, now: midday, service: deskwork.New(store, deskwork.Mint{})}
	test.claim()

	plain := test.do(&deskwork.Add{Title: "Plain"})
	held := test.do(&deskwork.Add{Title: "Held", Checks: []deskwork.NewCheck{{ID: "c-1", Sentence: "It runs"}}})

	err = store.Write(t.Context(), copied, func(writer deskwork.Writer) error {
		held.Title = "Fix the \x1b[31mred\x1b[0m door"
		held.Notes = "a\rb\x00c\td"
		held.Links = []deskwork.Link{{Link: "https://docs.example/a\x00b"}}
		held.Checks[0] = deskwork.Check{ID: "c-1", Sentence: "It runs", State: deskwork.CheckMet, Evidence: "\x07"}
		held.Generation++

		if saveErr := writer.Save(t.Context(), held); saveErr != nil {
			return saveErr //nolint:wrapcheck // the test reports it
		}

		return writer.Record(t.Context(), &deskwork.Operation{
			ID: "0195f2a0-0000-7000-8000-0000000000aa", Ref: held.Ref, Action: "meet-check",
			Arguments: json.RawMessage(`{"checkId":"c-1","evidence":"\u0007"}`), Actor: keeper.Actor, At: midday, Generation: held.Generation,
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	outgoing := test.unsent()

	for i := range outgoing.Items {
		sent := &outgoing.Items[i]

		if sent.Item.Ref == plain.Ref {
			if sent.Cleaned != nil {
				t.Errorf("the plain item says %q was cleaned", sent.Cleaned)
			}

			continue
		}

		if got, want := strings.Join(sent.Cleaned, " "), "checks history links notes title"; got != want {
			t.Errorf("cleaned %q, want %q", got, want)
		}

		if got, want := sent.Item.Title, "Fix the \ufffd[31mred\ufffd[0m door"; got != want {
			t.Errorf("the title is %q, want %q", got, want)
		}

		if got, want := sent.Item.Notes, "a\nb\ufffdc\td"; got != want {
			t.Errorf("the notes are %q, want %q", got, want)
		}

		if got, want := sent.Item.Links[0].Link, "https://docs.example/a%00b"; got != want {
			t.Errorf("the link is %q, want %q", got, want)
		}

		if got := sent.Item.Checks[0].Evidence; got != "\ufffd" {
			t.Errorf("the evidence is %q", got)
		}
	}

	sent, err := json.Marshal(outgoing.Lines)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Contains(sent, []byte(`\u0007`)) {
		t.Errorf("the log still has a control character: %s", sent)
	}

	// What the agent wrote stays here.
	if kept := test.get(held.Ref).Item.Title; !slices.ContainsFunc([]rune(kept), unicode.IsControl) {
		t.Errorf("the list here was changed: %q", kept)
	}
}
