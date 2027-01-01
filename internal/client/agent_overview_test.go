package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHostedAgentsAreReadToTheLastPage holds the list to its own paging: it sends a cursor
// and no hasMore.
func TestHostedAgentsAreReadToTheLastPage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("cursor") == "" {
			io.WriteString(w, `{"hostedAgents": [{"id": "one"}], "meta": {"nextCursor": "more", "allowedActions": []}}`)

			return
		}

		io.WriteString(w, `{"hostedAgents": [{"id": "two"}], "meta": {"nextCursor": null, "allowedActions": []}}`)
	}))
	defer server.Close()

	api := New(server.URL, "key")

	page, err := Collect(t.Context(), 0, "", func(ctx context.Context, limit int, cursor string) (*Page[HostedAgent], error) {
		return api.ListHostedAgents(ctx, "org-1", limit, cursor)
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(page.Data) != 2 || page.Data[1].ID != "two" {
		t.Errorf("agents = %+v, want both pages", page.Data)
	}
}
