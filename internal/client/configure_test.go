package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

// answered drops what a call answered: these tests are about what it asks.
func answered[T any](_ T, err error) error { return err }

// requestCase is a call and what it asks: the method and the path, and the body or
// empty for none.
type requestCase struct {
	want, body string
	call       func(context.Context, *client.Client) error
}

func wantRequests(t *testing.T, cases []requestCase) {
	t.Helper()

	for _, test := range cases {
		t.Run(test.want, func(t *testing.T) {
			t.Parallel()

			api, wire := newWireServer(t, http.StatusOK, `{}`)

			if err := test.call(t.Context(), api); err != nil {
				t.Fatalf("error = %v", err)
			}

			sent := wire.last(t)
			if got := sent.method + " " + sent.requestURI; got != test.want {
				t.Errorf("request = %q, want %q", got, test.want)
			}

			if test.body == "" {
				if sent.body != "" {
					t.Errorf("body = %q, want none", sent.body)
				}

				return
			}

			assertJSONEqual(t, sent.body, test.body)
		})
	}
}

// TestConfigureRequests: each call of what deployments are configured with sends
// the method, the path and the body the platform documents.
func TestConfigureRequests(t *testing.T) {
	t.Parallel()

	empty := []string{}
	described := "For the cache"

	wantRequests(t, []requestCase{
		{"POST /v1/organizations/o/environments", `{"slug": "staging", "name": "Staging"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.CreateEnvironment(ctx, "o", client.CreateEnvironmentInput{Slug: "staging", Name: "Staging"}))
		}},
		{"GET /v1/environments/e", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetEnvironment(ctx, "e"))
		}},
		{"PATCH /v1/environments/e", `{"name": "Live"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.RenameEnvironment(ctx, "e", "Live"))
		}},
		{"POST /v1/environments/e:markAsDefault", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.MarkEnvironmentAsDefault(ctx, "e"))
		}},
		{"POST /v1/environments/e:archive", `{"reason": "Unused"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.ArchiveEnvironment(ctx, "e", "Unused"))
		}},

		{"GET /v1/organizations/o/variables?cursor=c&limit=5&search=db", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListVariables(ctx, "o", "db", 5, "c"))
		}},
		{"GET /v1/organizations/o/variables/v", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetVariable(ctx, "o", "v"))
		}},
		{
			"POST /v1/organizations/o/variables", `{"path": "db.port", "value": 5432, "isSensitive": true}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.CreateVariable(ctx, "o", &client.CreateVariableInput{Path: "db.port", Value: "5432", IsSensitive: true}))
			},
		},
		{"PATCH /v1/organizations/o/variables/v", `{"value": null, "description": "For the cache"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.UpdateVariable(ctx, "o", "v", &client.UpdateVariableInput{Value: client.JSONNull, Description: &described}))
		}},
		{
			"PATCH /v1/organizations/o/variables/v", `{"environmentAccess": "ALL", "environmentIds": []}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.UpdateVariable(ctx, "o", "v", &client.UpdateVariableInput{
					EnvironmentAccess: client.EnvironmentAccessAll, EnvironmentIDs: &empty,
				}))
			},
		},
		{"PUT /v1/organizations/o/variables/v/overrides/e", `{"value": "x"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.SetVariableOverride(ctx, "o", "v", "e", `"x"`))
		}},
		{"DELETE /v1/organizations/o/variables/v/overrides/e", "", func(ctx context.Context, c *client.Client) error {
			return c.DeleteVariableOverride(ctx, "o", "v", "e")
		}},
		{"DELETE /v1/organizations/o/variables/v", "", func(ctx context.Context, c *client.Client) error {
			return c.DeleteVariable(ctx, "o", "v")
		}},
		{"GET /v1/deployments/d/resolution", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetResolution(ctx, "d"))
		}},

		{"GET /v1/deployments/d/custom-domains?limit=5", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListCustomDomains(ctx, "d", 5, ""))
		}},
		{"GET /v1/custom-domains/x", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetCustomDomain(ctx, "x"))
		}},
		{
			"POST /v1/deployments/d/custom-domains", `{"hostname": "shop.example.com", "verificationMethod": "DNS_CNAME"}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.CreateCustomDomain(ctx, "d", "shop.example.com", client.VerifyByCNAME))
			},
		},
		{"POST /v1/custom-domains/x:verify", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.VerifyCustomDomain(ctx, "x"))
		}},
		{"POST /v1/custom-domains/x:retire", `{"reason": "Moved"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.DeleteCustomDomain(ctx, "x", "Moved"))
		}},

		{"GET /v1/organizations/o/endpoints/p", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetEndpoint(ctx, "o", "p"))
		}},
		{"POST /v1/organizations/o/endpoints/p:setAccessPolicy", `{"allowedViewers": "ORGANIZATION_MEMBERS"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.SetEndpointViewers(ctx, "o", "p", client.ViewersMembers))
		}},
		{"POST /v1/organizations/o/endpoints/p:setPreviewCapture", `{"isCaptureEnabled": false}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.SetEndpointPreview(ctx, "o", "p", false))
		}},

		{"GET /v1/organizations/o/volumes?search=data", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListVolumes(ctx, "o", client.VolumeFilter{Search: "data"}, 0, ""))
		}},
		{"GET /v1/organizations/o/deployments/d/shared-volumes", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.ListSharedVolumes(ctx, "o", client.VolumeFilter{DeploymentID: "d"}, 0, ""))
		}},
		{"GET /v1/volumes/x", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetVolume(ctx, "x"))
		}},
		{"GET /v1/shared-volumes/x", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetSharedVolume(ctx, "x"))
		}},
		{
			"POST /v1/organizations/o/deployments/d/volumes", `{"name": "data", "sizeGib": 10, "mountPath": "/data", "isReadOnly": true}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.CreateVolume(ctx, "o", "d", client.CreateVolumeInput{Name: "data", SizeGiB: 10, MountPath: "/data", IsReadOnly: true}))
			},
		},
		{
			"POST /v1/organizations/o/deployments/d/shared-volumes", `{"name": "data", "sizeGib": 10, "mountPath": "/data"}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.CreateSharedVolume(ctx, "o", "d", client.CreateVolumeInput{Name: "data", SizeGiB: 10, MountPath: "/data"}))
			},
		},
		{"DELETE /v1/volumes/x", "", func(ctx context.Context, c *client.Client) error { return c.DeleteVolume(ctx, "x") }},
		{"DELETE /v1/shared-volumes/x", "", func(ctx context.Context, c *client.Client) error { return c.DeleteSharedVolume(ctx, "x") }},
		{"POST /v1/volumes/x:retry", "", func(ctx context.Context, c *client.Client) error { return c.RetryVolume(ctx, "x") }},
		{"POST /v1/shared-volumes/x:retry", "", func(ctx context.Context, c *client.Client) error { return c.RetrySharedVolume(ctx, "x") }},

		{"GET /v1/organizations/o/registry-credentials/r", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.GetRegistryCredential(ctx, "o", "r"))
		}},
		{
			"POST /v1/organizations/o/registry-credentials",
			`{"displayName": "GitHub", "registryHost": "ghcr.io", "username": "acme", "secret": "token"}`,
			func(ctx context.Context, c *client.Client) error {
				return answered(c.CreateRegistryCredential(ctx, "o", &client.CreateRegistryCredentialInput{
					DisplayName: "GitHub", RegistryHost: "ghcr.io", Username: "acme", Secret: "token",
				}))
			},
		},
		{"PATCH /v1/organizations/o/registry-credentials/r", `{"secret": "token"}`, func(ctx context.Context, c *client.Client) error {
			return answered(c.UpdateRegistryCredential(ctx, "o", "r", client.UpdateRegistryCredentialInput{Secret: "token"}))
		}},
		{"POST /v1/organizations/o/registry-credentials/r:verify", "", func(ctx context.Context, c *client.Client) error {
			return answered(c.VerifyRegistryCredential(ctx, "o", "r"))
		}},
		{"DELETE /v1/organizations/o/registry-credentials/r", "", func(ctx context.Context, c *client.Client) error {
			return c.DeleteRegistryCredential(ctx, "o", "r")
		}},
	})
}

func TestVariableValues(t *testing.T) {
	t.Parallel()

	variable := client.Variable{}
	if err := json.Unmarshal([]byte(`{"organizationValue": {"id": "a", "value": {"port": 5432}, "version": 2},
		"overrides": [{"environmentId": "e", "id": "b", "value": null, "version": 1}]}`), &variable); err != nil {
		t.Fatal(err)
	}

	if variable.OrganizationValue.Value != `{"port": 5432}` || variable.Overrides[0].Value != "" {
		t.Errorf("variable = %+v", variable)
	}

	if text, err := json.Marshal(variable.Overrides[0]); err != nil || string(text) != `{"environmentId":"e","id":"b","value":null,"version":1}` {
		t.Errorf("json = %s, %v", text, err)
	}
}

func TestPinnedVariable(t *testing.T) {
	t.Parallel()

	api, _ := newWireServer(t, http.StatusOK, `{"record": {"variables": {"db.port": {"identity": "a", "version": "2"}}}}`)

	resolution, err := api.GetResolution(t.Context(), "d")
	if err != nil {
		t.Fatal(err)
	}

	if pinned := resolution.PinnedVariable("db.port"); pinned == nil || *pinned != (client.PinnedValue{ID: "a", Version: "2"}) {
		t.Errorf("pinned = %+v", pinned)
	}

	if pinned := resolution.PinnedVariable("db.host"); pinned != nil {
		t.Errorf("pinned = %+v, want nil", pinned)
	}

	if pinned := (&client.DeploymentResolution{}).PinnedVariable("db.port"); pinned != nil {
		t.Errorf("pinned = %+v, want nil", pinned)
	}
}
