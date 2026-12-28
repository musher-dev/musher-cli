package client_test

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

const workItemJSON = `{
	"id": "work-1", "ref": "w-7k3f", "deskId": "desk-1", "title": "Keep filters", "phase": "IN_PROGRESS",
	"generation": 2, "place": 1, "summary": null, "standing": null, "notes": null, "source": null,
	"links": [{"link": "https://example.com/12", "label": null}],
	"checks": [{"id": "c-1", "sentence": "Filters stay", "state": "OPEN", "evidence": null, "evidenceLink": null, "reason": null}],
	"blocks": [], "holder": {"kind": "AGENT", "id": "agent-1"}, "delegate": null, "outcome": null, "result": null,
	"addedAs": "WORKER", "addedAt": "2026-12-28T09:59:00Z", "startedAt": "2026-12-28T10:00:00Z", "closedAt": null
}`

const worklistPath = "/v1/organizations/org-1/desks/desk-1/worklist"

func TestListWorkItems(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK, `{"data": [`+workItemJSON+`], "meta": {"hasMore": false}}`)

	page, err := api.ListWorkItems(t.Context(), "org-1", "desk-1", client.WorkInProgress, 20, "")
	if err != nil {
		t.Fatalf("ListWorkItems() error = %v", err)
	}

	if seen.path != worklistPath || seen.query != "limit=20&phase=IN_PROGRESS" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 {
		t.Fatalf("page = %+v", page)
	}

	item := page.Data[0]
	if item.StartedAt.IsZero() || !item.ClosedAt.IsZero() || item.Holder.ID != "agent-1" || item.Checks[0].State != client.CheckOpen {
		t.Errorf("item = %+v", item)
	}
}

func TestWorkItemRequests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, method, path, body string
		call                     func(*client.Client) (*client.WorkItem, error)
	}{
		{
			name: "get", method: http.MethodGet, path: worklistPath + "/w-7k3f",
			call: func(api *client.Client) (*client.WorkItem, error) {
				return api.GetWorkItem(t.Context(), "org-1", "desk-1", "w-7k3f")
			},
		},
		{
			name: "take", method: http.MethodPost, path: worklistPath + "/w-7k3f:take", body: `{}`,
			call: func(api *client.Client) (*client.WorkItem, error) {
				return api.TakeWorkItem(t.Context(), "org-1", "desk-1", "w-7k3f")
			},
		},
		{
			name: "links", method: http.MethodPatch, path: worklistPath + "/w-7k3f",
			body: `{"links":[{"link":"https://example.com/14"}]}`,
			call: func(api *client.Client) (*client.WorkItem, error) {
				return api.SetWorkItemLinks(t.Context(), "org-1", "desk-1", "w-7k3f",
					[]client.WorkItemLink{{Link: "https://example.com/14"}})
			},
		},
		{
			name: "close", method: http.MethodPost, path: worklistPath + "/w-7k3f:close",
			body: `{"outcome":"COMPLETED","result":"Shipped"}`,
			call: func(api *client.Client) (*client.WorkItem, error) {
				return api.CloseWorkItem(t.Context(), "org-1", "desk-1", "w-7k3f",
					client.CloseWorkItemInput{Outcome: client.OutcomeCompleted, Result: "Shipped"})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api, seen := recordingMock(t, http.StatusOK, workItemJSON)

			item, err := test.call(api)
			if err != nil || item.Ref != "w-7k3f" {
				t.Fatalf("item = %+v, err = %v", item, err)
			}

			if seen.method != test.method || seen.path != test.path || seen.body != test.body {
				t.Errorf("request = %s %s %s", seen.method, seen.path, seen.body)
			}
		})
	}
}

func TestAddWorkItemSendsTheKeyItIsGiven(t *testing.T) {
	t.Parallel()

	var keys, bodies []string

	api := apiMock(t, func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		keys, bodies = append(keys, req.Header.Get("Idempotency-Key")), append(bodies, string(raw))

		if len(keys) == 1 {
			return testutil.JSONResponse(http.StatusBadGateway, `{}`), nil
		}

		return testutil.JSONResponse(http.StatusCreated, workItemJSON), nil
	})

	client.SetRetryHooks(api, backoff.Policy{Tries: 2}, func(context.Context, time.Duration) error { return nil })

	input := client.AddWorkItemInput{Title: "Keep filters", Links: []client.WorkItemLink{{Link: "https://example.com/12"}}}
	if _, err := api.AddWorkItem(t.Context(), "org-1", "desk-1", "key-1", input); err != nil {
		t.Fatalf("AddWorkItem() error = %v", err)
	}

	if len(keys) != 2 || keys[0] != "key-1" || keys[1] != "key-1" {
		t.Errorf("keys = %v, want the given one on every attempt", keys)
	}

	want := `{"title":"Keep filters","links":[{"link":"https://example.com/12"}]}`
	if bodies[1] != want {
		t.Errorf("body = %s", bodies[1])
	}
}
