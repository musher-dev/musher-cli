package script_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

// TestWorklistIsReadWhileItIsServed has the real server change a worklist while
// this process reads what is to be sent and settles it, as a sync would.
func TestWorklistIsReadWhileItIsServed(t *testing.T) {
	t.Parallel()
	forEachEdition(t, worklistIsReadWhileServed)
}

func worklistIsReadWhileServed(t *testing.T, _, binary string) {
	t.Helper()

	const calls = 60

	server := mcpServer(t, binary)
	client := startMCP(t, server)
	hello := strings.Split(strings.TrimSpace(mcpRequests), "\n")

	client.ask(t, hello[0])

	// The first item is there before the claim, so the file is too.
	if answer := client.ask(t, hello[1:]...); !strings.Contains(answer, "BACKLOG") {
		t.Fatal(answer)
	}

	store, found, err := sqlitestore.OpenExisting(t.Context(), worklistFile(server))
	if err != nil || !found {
		t.Fatalf("OpenExisting() = %v, %v", found, err)
	}
	defer store.Close()

	service := deskwork.New(store, deskwork.Mint{})

	known, err := service.Connect(t.Context(), "support", deskwork.Address{API: "https://api.example", Organization: "o", Desk: "d"})
	if err != nil {
		t.Fatal(err)
	}

	if err = service.Settle(t.Context(), "support", &deskwork.Answer{ListID: known.ListID, Writer: 1}); err != nil {
		t.Fatal(err)
	}

	list, err := service.List(t.Context(), "support", 1)
	if err != nil {
		t.Fatal(err)
	}

	first, done := list.Items[0].Ref, make(chan struct{})

	go func() {
		defer close(done)

		for i := range calls {
			call := `{"name":"add_work","arguments":{"title":"More"}}`
			if i%2 == 0 {
				call = `{"name":"update_work","arguments":{"ref":"` + first + `","standing":"` + strconv.Itoa(i) + `"}}`
			}

			request := `{"jsonrpc":"2.0","id":` + strconv.Itoa(i+10) + `,"method":"tools/call","params":` + call + `}`
			if answer := client.ask(t, request); strings.Contains(answer, "isError") {
				t.Errorf("call %d = %s", i, answer)
			}
		}
	}()

	sent := map[string]bool{}

	for ended := false; !ended; {
		select {
		case <-done:
			ended = true // and read once more
		default:
		}

		sendOnce(t, service, sent)
	}

	if len(sent) != calls+1 {
		t.Errorf("%d lines were sent for %d changes", len(sent), calls+1)
	}

	if stderr := client.end(t); stderr != "" {
		t.Errorf("stderr = %q", stderr)
	}
}

// sendOnce reads what is to be sent, holds it to be one moment of the list, and
// settles it as applied.
func sendOnce(t *testing.T, service *deskwork.Service, sent map[string]bool) {
	t.Helper()

	outgoing, err := service.Unsent(t.Context(), "support")
	if err != nil {
		t.Fatal(err)
	}

	if len(outgoing.Lines) == 0 {
		return
	}

	generations, answer := map[string]int{}, &deskwork.Answer{Writer: 1}

	for i := range outgoing.Lines {
		line := &outgoing.Lines[i]
		if sent[line.ID] {
			t.Errorf("line %d is sent again", line.Sequence)
		}

		sent[line.ID], generations[line.ItemID] = true, line.Generation
		answer.Applied = &deskwork.Mark{Sequence: line.Sequence, OperationID: line.ID}
	}

	for i := range outgoing.Items {
		item := &outgoing.Items[i].Item
		if item.Generation != generations[item.ID] {
			t.Errorf("%s has generation %d, and its last line says %d", item.Ref, item.Generation, generations[item.ID])
		}

		answer.Results = append(answer.Results, deskwork.ItemAnswer{
			ItemID: item.ID, ID: item.ID, Ref: item.Ref, Generation: item.Generation,
		})
	}

	if err := service.Settle(t.Context(), "support", answer); err != nil {
		t.Fatal(err)
	}
}
