package mcpserver_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

// TestAnswersWithoutAMarkStayAsTheyWere compares whole answers with those that
// were recorded before a worklist could be synced. Never write them again.
func TestAnswersWithoutAMarkStayAsTheyWere(t *testing.T) {
	t.Parallel()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	made := 0
	now := func() time.Time { return time.Date(2026, 3, 2, 9, made, 0, 0, time.UTC) }
	service := deskwork.New(store, deskwork.Mint{
		Now: now,
		ID: func() (string, error) {
			made++

			return fmt.Sprintf("0195f2a0-0000-7000-8000-%012d", made), nil
		},
		Code: func(length int) string {
			made++

			return fmt.Sprintf("%0*d", length, made)
		},
	})

	d2 := deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}
	client := connectAt(t, service, d2, now)

	first := ref(t, ask(t, client, "add_work", map[string]any{
		"title": "One", "summary": "Why", "checks": []string{"It works."},
		"source": map[string]any{"system": "github", "externalId": "acme/shop#1", "title": "Theirs"},
	}))
	second := ref(t, ask(t, client, "add_work", map[string]any{"title": "Two"}))
	ask(t, client, "update_work", map[string]any{
		"ref": first, "ready": true, "addBlocks": []map[string]any{{"reason": "DEPENDENCY", "note": "Two first", "item": second}},
	})
	ask(t, client, "take_work", map[string]any{"ref": first})
	ask(t, client, "close_work", map[string]any{"ref": second, "outcome": "COMPLETED", "result": "Done."})

	var answers []string

	for _, each := range []struct {
		tool      string
		arguments map[string]any
	}{
		{"list_work", nil},
		{"list_work", map[string]any{"closed": 5}},
		{"get_work", map[string]any{"ref": first, "history": true}},
		{"get_work", map[string]any{"ref": second}},
	} {
		text, failed := call(t, client, each.tool, each.arguments)
		if failed {
			t.Fatal(text)
		}

		answers = append(answers, text)
	}

	want, err := os.ReadFile(filepath.Join("testdata", "answers.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(answers, "\n") + "\n"; got != string(want) {
		t.Errorf("the answers are\n%s\nand were\n%s", got, want)
	}
}
