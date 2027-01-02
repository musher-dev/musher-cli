package client_test

import (
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

// TestSetDeskUp checks what goes over the wire. A change says which revision it was made from,
// and has every field, since Musher replaces what it is sent.
func TestSetDeskUp(t *testing.T) {
	t.Parallel()

	const desk = "/v1/organizations/org-1/desks/desk-1"

	for name, test := range map[string]struct {
		call               func(*client.Client) (*client.Desk, error)
		method, path, body string
	}{
		"open": {
			func(api *client.Client) (*client.Desk, error) {
				return api.OpenDesk(t.Context(), "org-1", &client.OpenDeskInput{Handle: "support", Name: "Support", Purpose: "Answer", SponsorID: "user-1"})
			},
			http.MethodPost, "/v1/organizations/org-1/desks",
			`{"handle":"support","name":"Support","purpose":"Answer","sponsorId":"user-1","reportsTo":""}`,
		},
		"details": {
			func(api *client.Client) (*client.Desk, error) {
				return api.ChangeDeskDetails(t.Context(), "org-1", "desk-1", 7, &client.DeskDetails{Name: "Support", Purpose: "Answer", SponsorID: "user-1"})
			},
			http.MethodPut, desk + "/details",
			`{"name":"Support","purpose":"Answer","sponsorId":"user-1","reportsTo":"","expectedRevision":7}`,
		},
		"charter": {
			func(api *client.Client) (*client.Desk, error) {
				return api.ChangeDeskCharter(t.Context(), "org-1", "desk-1", 7, &client.DeskCharter{Mission: "Be quick", SuccessCriteria: []string{"Quick"}})
			},
			http.MethodPut, desk + "/charter",
			`{"mission":"Be quick","successCriteria":["Quick"],"owns":"","doesNotOwn":"","priorities":"","never":"","stopsAndAsks":"","expectedRevision":7}`,
		},
		"channels": {
			func(api *client.Client) (*client.Desk, error) {
				return api.ChangeDeskChannels(t.Context(), "org-1", "desk-1", 7, []client.DeskChannel{})
			},
			http.MethodPut, desk + "/channels",
			`{"channels":[],"expectedRevision":7}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api, seen := recordingMock(t, http.StatusOK, `{"id": "desk-1", "revision": 8}`)

			changed, err := test.call(api)
			if err != nil || changed.Revision != 8 {
				t.Fatalf("desk = %+v, %v", changed, err)
			}

			if seen.method != test.method || seen.path != test.path || seen.body != test.body {
				t.Errorf("sent %s %s %s\nwant %s %s %s", seen.method, seen.path, seen.body, test.method, test.path, test.body)
			}
		})
	}
}
