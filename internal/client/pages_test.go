package client_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// numbered serves the numbers below total, a page at a time, with the position
// as its cursor. It records the page sizes it was asked for.
func numbered(total int, sizes *[]int) client.PageFetcher[int] {
	return func(_ context.Context, limit int, cursor string) (*client.Page[int], error) {
		*sizes = append(*sizes, limit)

		start := 0
		if cursor != "" {
			start, _ = strconv.Atoi(cursor)
		}

		page := &client.Page[int]{}
		for number := start; number < min(start+limit, total); number++ {
			page.Data = append(page.Data, number)
		}

		if end := start + limit; end < total {
			page.Meta = client.PageMeta{HasMore: true, NextCursor: strconv.Itoa(end)}
		}

		return page, nil
	}
}

func TestCollect(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		limit      int
		cursor     string
		want       int
		wantSizes  []int
		wantCursor string
	}{
		{name: "everything", want: 250, wantSizes: []int{100, 100, 100}},
		{name: "one page", limit: 30, want: 30, wantSizes: []int{30}, wantCursor: "30"},
		{name: "a limit over a page", limit: 130, want: 130, wantSizes: []int{100, 30}, wantCursor: "130"},
		{name: "from a cursor", limit: 100, cursor: "200", want: 50, wantSizes: []int{100}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var sizes []int

			page, err := client.Collect(t.Context(), tt.limit, tt.cursor, numbered(250, &sizes))
			if err != nil {
				t.Fatalf("Collect() error = %v", err)
			}

			if len(page.Data) != tt.want || page.Meta.NextCursor != tt.wantCursor {
				t.Errorf("items = %d, next = %q, want %d and %q", len(page.Data), page.Meta.NextCursor, tt.want, tt.wantCursor)
			}

			if !slices.Equal(sizes, tt.wantSizes) {
				t.Errorf("page sizes = %v, want %v", sizes, tt.wantSizes)
			}
		})
	}
}

func TestCollectStopsOnARepeatedCursor(t *testing.T) {
	t.Parallel()

	calls := 0

	_, err := client.Collect(t.Context(), 0, "", func(context.Context, int, string) (*client.Page[int], error) {
		calls++

		return &client.Page[int]{Data: []int{1}, Meta: client.PageMeta{HasMore: true, NextCursor: "same"}}, nil
	})
	if err == nil || calls != 2 {
		t.Fatalf("err = %v after %d calls, want an error after 2", err, calls)
	}
}

func TestCollectSurfacesAFailedPage(t *testing.T) {
	t.Parallel()

	boom := repoerrors.Errorf("boom")

	if _, err := client.Collect(t.Context(), 0, "", func(context.Context, int, string) (*client.Page[int], error) {
		return nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

// TestListsReadEveryPage pins the lists a name is looked up in: an answer from
// the first page alone would say that an organization does not exist.
func TestListsReadEveryPage(t *testing.T) {
	t.Parallel()

	api := mockClient("key", func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("cursor") == "" {
			return testutil.JSONResponse(http.StatusOK, `{"data":[{"id":"one"}],"meta":{"hasMore":true,"nextCursor":"more"}}`), nil
		}

		return testutil.JSONResponse(http.StatusOK, `{"data":[{"id":"two"}],"meta":{"hasMore":false}}`), nil
	})

	orgs, err := api.ListOrganizations(t.Context())
	if err != nil || len(orgs) != 2 {
		t.Errorf("organizations = %+v, %v, want both pages", orgs, err)
	}

	environments, err := api.ListEnvironments(t.Context(), "org-1", client.EnvironmentStatusAll)
	if err != nil || len(environments) != 2 {
		t.Errorf("environments = %+v, %v, want both pages", environments, err)
	}

	credentials, err := api.ListRegistryCredentials(t.Context(), "org-1")
	if err != nil || len(credentials) != 2 {
		t.Errorf("registry credentials = %+v, %v, want both pages", credentials, err)
	}

	logs, err := api.ListLogEntries(t.Context(), "dep-1", client.LogStreamRuntime, 500)
	if err != nil || len(logs.Data) != 2 {
		t.Errorf("log entries = %+v, %v, want both pages", logs, err)
	}
}
